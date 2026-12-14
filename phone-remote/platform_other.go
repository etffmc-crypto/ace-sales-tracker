//go:build !windows

// Development stand-in so the server and phone app can be exercised on a
// non-Windows machine: a synthetic screen, and input that is only recorded.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"sync"
	"time"
)

var (
	fakeMu     sync.Mutex
	fakeX      = 400
	fakeY      = 300
	fakeDown   bool
	fakeLog    []string
	fakeClip   = "clipboard from the PC"
	fakeSecure bool
)

func note(f string, a ...any) {
	fakeMu.Lock()
	fakeLog = append(fakeLog, fmt.Sprintf(f, a...))
	if len(fakeLog) > 2000 {
		fakeLog = fakeLog[1000:]
	}
	fakeMu.Unlock()
}

func debugLog() []string {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return append([]string(nil), fakeLog...)
}

func platInit()                {}
func dataDir() string          { return "./data" }
func isFullAccess() bool       { return false }
func hideWindow(cmd *exec.Cmd) {}
func openBrowser(url string)   {}
func launchSession() error     { return errors.New("only supported on Windows") }
func runService()              {}
func install() error           { return errors.New("only supported on Windows") }
func uninstall() error         { return errors.New("only supported on Windows") }
func onSecureDesktop() bool    { return fakeSecure }

func listMonitors() []Monitor {
	return []Monitor{{X: 0, Y: 0, W: 1920, H: 1080, Primary: true}, {X: 1920, Y: 0, W: 1280, H: 1024}}
}

type capturer struct{}

func newCapturer() *capturer { return &capturer{} }
func (c *capturer) Close()   {}

func (c *capturer) Grab(m Monitor, w, h int, buf []byte) error {
	fakeMu.Lock()
	cx, cy, down := fakeX, fakeY, fakeDown
	fakeMu.Unlock()
	t := int(time.Now().UnixMilli() / 50)
	sx, sy := float64(w)/float64(m.W), float64(h)/float64(m.H)
	px, py := int(float64(cx-m.X)*sx), int(float64(cy-m.Y)*sy)
	bx := (t * 6) % w
	for y := 0; y < h; y++ {
		row := buf[y*w*4:]
		for x := 0; x < w; x++ {
			var r, g, b byte = 24, 26, 38
			if (x/int(120*sx+1)+y/int(120*sy+1))%2 == 0 {
				r, g, b = 36, 40, 58
			}
			if m.X != 0 {
				g += 30
			}
			if y > h-int(60*sy) { // taskbar
				r, g, b = 16, 16, 22
			}
			if x >= bx && x < bx+20 && y > h/2-10 && y < h/2+10 { // moving block
				r, g, b = 240, 180, 40
			}
			dx, dy := x-px, y-py
			if dx*dx+dy*dy < 64 { // where the PC thinks the cursor is
				r, g, b = 255, 60, 60
				if down {
					r, g, b = 60, 255, 60
				}
			}
			row[x*4], row[x*4+1], row[x*4+2], row[x*4+3] = b, g, r, 255
		}
	}
	return nil
}

func inputMove(x, y int) {
	fakeMu.Lock()
	fakeX, fakeY = x, y
	fakeMu.Unlock()
}

func inputButton(b int, down bool) {
	fakeMu.Lock()
	if b == 0 {
		fakeDown = down
	}
	x, y := fakeX, fakeY
	fakeMu.Unlock()
	note("btn %d %v @%d,%d", b, down, x, y)
}
func inputWheel(dx, dy int)      { note("wheel %d %d", dx, dy) }
func inputKey(vk int, down bool) { note("key %d %v", vk, down) }
func inputText(s string)         { note("text %q", s) }

func cursorInfo() (int, int, string, bool) {
	fakeMu.Lock()
	defer fakeMu.Unlock()
	return fakeX, fakeY, "arrow", true
}

func clipboardGet() (string, error) { return fakeClip, nil }
func clipboardSet(s string) error   { fakeClip = s; note("clipset %q", s); return nil }
func sendSAS() error                { note("sas"); return nil }
func lockPC() error                 { note("lock"); return nil }

func init() {
	extraAdmin = func(mux *http.ServeMux) {
		mux.HandleFunc("/api/debug", func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Query().Get("secure") != "" {
				fakeSecure = r.URL.Query().Get("secure") == "1"
			}
			json.NewEncoder(w).Encode(debugLog())
		})
	}
}
