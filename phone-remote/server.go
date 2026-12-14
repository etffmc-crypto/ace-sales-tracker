package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	qrcode "github.com/skip2/go-qrcode"
)

//go:embed web
var webFS embed.FS

// ---------- paired devices ----------

type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Hash     string    `json:"hash"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen"`
}

type Store struct {
	mu      sync.Mutex
	path    string
	Devices []Device `json:"devices"`
}

func loadStore(dir string) *Store {
	s := &Store{path: filepath.Join(dir, "devices.json")}
	if b, err := os.ReadFile(s.path); err == nil {
		json.Unmarshal(b, s)
	}
	return s
}

func (s *Store) saveLocked() {
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Printf("save devices: %v", err)
		return
	}
	os.Rename(tmp, s.path)
}

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

func randToken(n int) string {
	b := make([]byte, n)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *Store) add(name string) string {
	tok := randToken(32)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Devices = append(s.Devices, Device{ID: randToken(6), Name: name, Hash: hashToken(tok), Created: time.Now(), LastSeen: time.Now()})
	s.saveLocked()
	return tok
}

func (s *Store) check(tok string) *Device {
	if tok == "" {
		return nil
	}
	h := hashToken(tok)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Devices {
		if subtle.ConstantTimeCompare([]byte(s.Devices[i].Hash), []byte(h)) == 1 {
			if time.Since(s.Devices[i].LastSeen) > time.Minute {
				s.Devices[i].LastSeen = time.Now()
				s.saveLocked()
			}
			d := s.Devices[i]
			return &d
		}
	}
	return nil
}

func (s *Store) remove(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.Devices {
		if s.Devices[i].ID == id {
			s.Devices = append(s.Devices[:i], s.Devices[i+1:]...)
			break
		}
	}
	s.saveLocked()
}

// ---------- host ----------

type pairCode struct {
	code    string
	expires time.Time
	tries   int
}

type Host struct {
	dataDir string
	store   *Store
	reach   reach
	name    string
	full    bool // running with full access (service)
	idle    time.Duration

	mu         sync.Mutex
	code       *pairCode
	active     *client
	lastActive time.Time
	lastPaired time.Time
	stopOnce   sync.Once
}

func runHost(dev, dataFlag string) {
	platInit()
	dir := dataFlag
	if dir == "" {
		dir = dataDir()
	}
	os.MkdirAll(dir, 0o755)
	setupLog(dir)
	name, _ := os.Hostname()
	h := &Host{dataDir: dir, store: loadStore(dir), name: name, full: isFullAccess(), idle: 20 * time.Minute, lastActive: time.Now()}
	if b, err := os.ReadFile(filepath.Join(dir, "config.json")); err == nil {
		var cfg struct {
			IdleMinutes *int `json:"idleMinutes"`
		}
		if json.Unmarshal(b, &cfg) == nil && cfg.IdleMinutes != nil {
			h.idle = time.Duration(*cfg.IdleMinutes) * time.Minute
		}
	}
	log.Printf("%s %s starting on %s (full access: %v)", appName, version, name, h.full)

	pub := http.NewServeMux()
	h.publicRoutes(pub)
	adm := http.NewServeMux()
	h.adminRoutes(adm)

	listen := func(addr string, hd http.Handler, must bool) {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			if must {
				log.Fatalf("cannot listen on %s: %v (is it already running?)", addr, err)
			}
			log.Printf("cannot listen on %s: %v", addr, err)
			return
		}
		go http.Serve(ln, hd)
	}

	if dev != "" {
		listen(dev, pub, true)
		h.reach = reach{URL: "http://" + dev, Secure: false}
	} else {
		listen(fmt.Sprintf("127.0.0.1:%d", publicPort), pub, true)
	}
	listen(fmt.Sprintf("127.0.0.1:%d", adminPort), adm, true)
	if dev == "" {
		h.reach = setupReach()
		for _, a := range h.reach.Listen {
			listen(a, pub, false)
		}
	}
	log.Printf("address: %s  problem: %q", h.reach.URL, h.reach.Problem)

	// stop by itself when nobody has been connected for a while
	for {
		time.Sleep(20 * time.Second)
		h.mu.Lock()
		idle := h.active == nil && h.idle > 0 && time.Since(h.lastActive) > h.idle
		h.mu.Unlock()
		if idle {
			log.Printf("no phone connected for %v, stopping", h.idle)
			h.shutdown()
		}
	}
}

func (h *Host) shutdown() {
	h.stopOnce.Do(func() {
		h.mu.Lock()
		c := h.active
		h.mu.Unlock()
		if c != nil {
			c.sendJSON(map[string]any{"t": "bye", "why": "ended"})
			c.close()
		}
		teardownReach()
		log.Printf("stopped")
		time.Sleep(150 * time.Millisecond)
		os.Exit(0)
	})
}

func noCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-cache")
}

func cors(w http.ResponseWriter, r *http.Request) bool {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
	w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	w.Header().Set("Access-Control-Allow-Private-Network", "true")
	if r.Method == http.MethodOptions {
		w.WriteHeader(204)
		return true
	}
	return false
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	noCache(w)
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func bearer(r *http.Request) string {
	return strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
}

func (h *Host) publicRoutes(mux *http.ServeMux) {
	sub, _ := fs.Sub(webFS, "web")
	files := http.FileServer(http.FS(sub))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/admin") {
			http.NotFound(w, r)
			return
		}
		noCache(w)
		if r.URL.Path == "/sw.js" {
			w.Header().Set("Service-Worker-Allowed", "/")
		}
		files.ServeHTTP(w, r)
	})
	mux.HandleFunc("/manifest.webmanifest", func(w http.ResponseWriter, r *http.Request) {
		start := "/"
		if t := r.URL.Query().Get("t"); t != "" {
			start = "/?t=" + url.QueryEscape(t)
		}
		w.Header().Set("Content-Type", "application/manifest+json")
		noCache(w)
		json.NewEncoder(w).Encode(map[string]any{
			"name": "Phone Remote", "short_name": "Remote", "id": "/",
			"start_url": start, "scope": "/", "display": "standalone",
			"orientation": "any", "background_color": "#0b0b12", "theme_color": "#0b0b12",
			"icons": []map[string]string{
				{"src": "/icon-192.png", "sizes": "192x192", "type": "image/png", "purpose": "any"},
				{"src": "/icon-512.png", "sizes": "512x512", "type": "image/png", "purpose": "any"},
				{"src": "/icon-maskable.png", "sizes": "512x512", "type": "image/png", "purpose": "maskable"},
			},
		})
	})
	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		if cors(w, r) {
			return
		}
		paired := h.store.check(bearer(r)) != nil
		writeJSON(w, 200, map[string]any{"app": "phoneremote", "name": h.name, "version": version, "full": h.full, "paired": paired})
	})
	mux.HandleFunc("/api/pair", h.handlePair)
	mux.HandleFunc("/api/peers", func(w http.ResponseWriter, r *http.Request) {
		if cors(w, r) {
			return
		}
		if h.store.check(bearer(r)) == nil {
			writeJSON(w, 401, map[string]string{"error": "not paired"})
			return
		}
		writeJSON(w, 200, map[string]any{"peers": otherPCs()})
	})
	mux.HandleFunc("/ws", h.handleWS)
}

func (h *Host) newCode() *pairCode {
	n, _ := rand.Int(rand.Reader, big.NewInt(1000000))
	h.mu.Lock()
	defer h.mu.Unlock()
	h.code = &pairCode{code: fmt.Sprintf("%06d", n.Int64()), expires: time.Now().Add(10 * time.Minute)}
	return h.code
}

func (h *Host) handlePair(w http.ResponseWriter, r *http.Request) {
	if cors(w, r) {
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, 405, map[string]string{"error": "POST only"})
		return
	}
	var req struct {
		Code   string `json:"code"`
		Device string `json:"device"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req)
	req.Code = strings.TrimSpace(req.Code)
	h.mu.Lock()
	c := h.code
	ok := false
	msg := "No pairing code is active. On the PC, open Phone Remote and choose Pair a phone."
	if c != nil {
		switch {
		case time.Now().After(c.expires):
			h.code = nil
			msg = "That code expired. Get a new one on the PC."
		case c.tries >= 6:
			h.code = nil
			msg = "Too many wrong tries. Get a new code on the PC."
		case subtle.ConstantTimeCompare([]byte(c.code), []byte(req.Code)) == 1:
			ok = true
			h.code = nil
			h.lastPaired = time.Now()
		default:
			c.tries++
			msg = "That code is not right."
		}
	}
	h.mu.Unlock()
	if !ok {
		time.Sleep(400 * time.Millisecond)
		writeJSON(w, 403, map[string]string{"error": msg})
		return
	}
	name := strings.TrimSpace(req.Device)
	if name == "" {
		name = "Phone"
	}
	if len(name) > 40 {
		name = name[:40]
	}
	tok := h.store.add(name)
	log.Printf("paired new device %q", name)
	writeJSON(w, 200, map[string]any{"token": tok, "name": h.name, "url": h.reach.URL})
}

// ---------- control page on this PC (loopback only) ----------

func (h *Host) adminGuard(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if host != fmt.Sprintf("127.0.0.1:%d", adminPort) && host != fmt.Sprintf("localhost:%d", adminPort) {
			http.Error(w, "forbidden", 403)
			return
		}
		if o := r.Header.Get("Origin"); o != "" && o != "http://"+host {
			http.Error(w, "forbidden", 403)
			return
		}
		next(w, r)
	}
}

func (h *Host) status() statusInfo {
	h.mu.Lock()
	defer h.mu.Unlock()
	mode := "Standard (normal desktop only)"
	if h.full {
		mode = "Full access (lock screen and admin prompts)"
	}
	s := statusInfo{Running: true, Name: h.name, Version: version, URL: h.reach.URL, Secure: h.reach.Secure, Mode: mode, Problem: h.reach.Problem, FixURL: h.reach.FixURL}
	if h.active != nil {
		s.Connected = h.active.dev.Name
	}
	h.store.mu.Lock()
	s.Devices = len(h.store.Devices)
	h.store.mu.Unlock()
	return s
}

var extraAdmin func(mux *http.ServeMux)

func (h *Host) adminRoutes(mux *http.ServeMux) {
	if extraAdmin != nil {
		extraAdmin(mux)
	}
	mux.HandleFunc("/", h.adminGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		b, _ := webFS.ReadFile("web/admin.html")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		noCache(w)
		w.Write(b)
	}))
	mux.HandleFunc("/api/status", h.adminGuard(func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, h.status())
	}))
	mux.HandleFunc("/api/code", h.adminGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		c := h.newCode()
		link := ""
		if h.reach.URL != "" {
			link = h.reach.URL + "/?pair=" + c.code
		}
		writeJSON(w, 200, map[string]any{"code": c.code, "link": link, "expires": c.expires.UnixMilli()})
	}))
	mux.HandleFunc("/api/devices", h.adminGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			h.store.remove(r.URL.Query().Get("remove"))
			h.mu.Lock()
			c := h.active
			h.mu.Unlock()
			if c != nil && h.store.check(c.token) == nil {
				c.close()
			}
		}
		h.store.mu.Lock()
		type d struct {
			ID       string `json:"id"`
			Name     string `json:"name"`
			LastSeen int64  `json:"lastSeen"`
		}
		list := []d{}
		for _, x := range h.store.Devices {
			list = append(list, d{x.ID, x.Name, x.LastSeen.UnixMilli()})
		}
		h.store.mu.Unlock()
		h.mu.Lock()
		lp := h.lastPaired.UnixMilli()
		h.mu.Unlock()
		writeJSON(w, 200, map[string]any{"devices": list, "lastPaired": lp})
	}))
	mux.HandleFunc("/qr.png", h.adminGuard(func(w http.ResponseWriter, r *http.Request) {
		png, err := qrcode.Encode(r.URL.Query().Get("d"), qrcode.Medium, 520)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Write(png)
	}))
	mux.HandleFunc("/api/stop", h.adminGuard(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", 405)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
		go func() {
			time.Sleep(100 * time.Millisecond)
			h.shutdown()
		}()
	}))
}

// ---------- phone connection ----------

var upgrader = websocket.Upgrader{
	ReadBufferSize:  4096,
	WriteBufferSize: 1 << 16,
	CheckOrigin:     func(r *http.Request) bool { return true }, // auth is the device token, not cookies
}

type inMsg struct {
	T     string  `json:"t"`
	Token string  `json:"token"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	B     int     `json:"b"`
	D     int     `json:"d"`
	VK    int     `json:"vk"`
	Keys  []int   `json:"keys"`
	S     string  `json:"s"`
	MaxW  int     `json:"maxw"`
	Q     int     `json:"q"`
	Mon   int     `json:"mon"`
	Seq   uint32  `json:"seq"`
	TS    float64 `json:"ts"`
}

func (h *Host) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	conn.SetReadLimit(1 << 20)
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var first inMsg
	if err := conn.ReadJSON(&first); err != nil || first.T != "auth" {
		conn.Close()
		return
	}
	dev := h.store.check(first.Token)
	if dev == nil {
		conn.WriteJSON(map[string]any{"t": "bye", "why": "unpaired"})
		conn.Close()
		return
	}
	c := newClient(h, conn, *dev, first.Token)
	h.mu.Lock()
	old := h.active
	h.active = c
	h.mu.Unlock()
	if old != nil {
		old.sendJSON(map[string]any{"t": "bye", "why": "replaced"})
		old.close()
	}
	log.Printf("%s connected", dev.Name)
	c.run()
	h.mu.Lock()
	if h.active == c {
		h.active = nil
	}
	h.lastActive = time.Now()
	h.mu.Unlock()
	log.Printf("%s disconnected", dev.Name)
}
