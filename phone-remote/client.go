package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"image"
	"image/jpeg"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

// Monitor is one display, in virtual-screen pixels.
type Monitor struct {
	X       int  `json:"x"`
	Y       int  `json:"y"`
	W       int  `json:"w"`
	H       int  `json:"h"`
	Primary bool `json:"primary"`
}

type streamCfg struct {
	maxW int
	q    int
	mon  int
}

type client struct {
	h     *Host
	conn  *websocket.Conn
	dev   Device
	token string

	wmu    sync.Mutex
	done   chan struct{}
	once   sync.Once
	cfgMu  sync.Mutex
	cfg    streamCfg
	full   atomic.Bool // force a full frame
	flight atomic.Int32
	ackCh  chan struct{}

	held map[int]bool // keys (vk) and buttons (-1-b) currently down
}

func newClient(h *Host, conn *websocket.Conn, dev Device, token string) *client {
	return &client{h: h, conn: conn, dev: dev, token: token, done: make(chan struct{}),
		cfg: streamCfg{maxW: 1600, q: 60, mon: -1}, ackCh: make(chan struct{}, 8), held: map[int]bool{}}
}

func (c *client) close() {
	c.once.Do(func() {
		close(c.done)
		c.conn.Close()
	})
}

func (c *client) closed() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

func (c *client) sendJSON(v any) {
	b, _ := json.Marshal(v)
	c.write(websocket.TextMessage, b)
}

func (c *client) write(kind int, b []byte) {
	c.wmu.Lock()
	defer c.wmu.Unlock()
	c.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := c.conn.WriteMessage(kind, b); err != nil {
		go c.close()
	}
}

func (c *client) run() {
	defer c.close()
	defer c.releaseAll()
	c.sendJSON(map[string]any{"t": "hello", "name": c.h.name, "full": c.h.full, "version": version})
	go c.streamLoop()
	go c.cursorLoop()
	for {
		c.conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var m inMsg
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		c.handle(&m)
	}
}

func (c *client) setHeld(k int, down bool) {
	if down {
		c.held[k] = true
	} else {
		delete(c.held, k)
	}
}

func (c *client) releaseAll() {
	for k := range c.held {
		if k < 0 {
			inputButton(-1-k, false)
		} else {
			inputKey(k, false)
		}
	}
	c.held = map[int]bool{}
}

func (c *client) handle(m *inMsg) {
	switch m.T {
	case "abs":
		inputMove(int(m.X), int(m.Y))
	case "btn":
		if m.B < 0 || m.B > 2 {
			return
		}
		c.setHeld(-1-m.B, m.D == 1)
		inputButton(m.B, m.D == 1)
	case "wh":
		inputWheel(int(m.X), int(m.Y))
	case "key":
		if m.VK <= 0 || m.VK > 255 {
			return
		}
		c.setHeld(m.VK, m.D == 1)
		inputKey(m.VK, m.D == 1)
	case "combo":
		if len(m.Keys) > 6 {
			return
		}
		for _, k := range m.Keys {
			if k > 0 && k <= 255 {
				inputKey(k, true)
			}
		}
		for i := len(m.Keys) - 1; i >= 0; i-- {
			if k := m.Keys[i]; k > 0 && k <= 255 {
				inputKey(k, false)
			}
		}
	case "text":
		if len(m.S) <= 20000 {
			inputText(m.S)
		}
	case "cfg":
		c.cfgMu.Lock()
		if m.MaxW >= 320 && m.MaxW <= 3840 {
			c.cfg.maxW = m.MaxW
		}
		if m.Q >= 20 && m.Q <= 95 {
			c.cfg.q = m.Q
		}
		c.cfg.mon = m.Mon
		c.cfgMu.Unlock()
	case "ack":
		if c.flight.Add(-1) < 0 {
			c.flight.Store(0)
		}
		select {
		case c.ackCh <- struct{}{}:
		default:
		}
	case "full":
		c.full.Store(true)
	case "ping":
		c.sendJSON(map[string]any{"t": "pong", "ts": m.TS})
	case "sas":
		if err := sendSAS(); err != nil {
			c.sendJSON(map[string]any{"t": "note", "s": err.Error()})
		}
	case "lock":
		c.releaseAll()
		if err := lockPC(); err != nil {
			c.sendJSON(map[string]any{"t": "note", "s": err.Error()})
		}
	case "clipget":
		s, err := clipboardGet()
		if err != nil {
			c.sendJSON(map[string]any{"t": "note", "s": "Could not read the PC clipboard."})
			return
		}
		if len(s) > 200000 {
			s = s[:200000]
		}
		c.sendJSON(map[string]any{"t": "clip", "s": s})
	case "clipset":
		if err := clipboardSet(m.S); err != nil {
			c.sendJSON(map[string]any{"t": "note", "s": "Could not set the PC clipboard."})
		} else {
			c.sendJSON(map[string]any{"t": "note", "s": "Copied to the PC clipboard."})
		}
	case "end":
		go c.h.shutdown()
	}
}

func (c *client) cursorLoop() {
	lx, ly, ls := -1<<30, 0, ""
	t := time.NewTicker(40 * time.Millisecond)
	defer t.Stop()
	for {
		select {
		case <-c.done:
			return
		case <-t.C:
		}
		x, y, s, ok := cursorInfo()
		if !ok || (x == lx && y == ly && s == ls) {
			continue
		}
		lx, ly, ls = x, y, s
		c.sendJSON(map[string]any{"t": "cur", "x": x, "y": y, "s": s})
	}
}

// ---------- screen stream ----------

const tile = 64

type rect struct{ x, y, w, h int }

func (c *client) streamLoop() {
	cp := newCapturer()
	defer cp.Close()
	var prev, cur []byte
	var sw, sh, tw, th int
	var mon Monitor
	monIdx := -1
	var low []bool // tiles last sent at low quality
	var mons []Monitor
	var monsAt time.Time
	lastChange := time.Now()
	refined := true
	deskOK := true
	secure := false
	var seq uint32
	stall := time.Time{}

	for !c.closed() {
		start := time.Now()
		c.cfgMu.Lock()
		cfg := c.cfg
		c.cfgMu.Unlock()

		if time.Since(monsAt) > 2*time.Second {
			mons = listMonitors()
			monsAt = time.Now()
		}
		if len(mons) == 0 {
			time.Sleep(500 * time.Millisecond)
			monsAt = time.Time{}
			continue
		}
		idx := cfg.mon
		if idx < 0 || idx >= len(mons) {
			idx = 0
			for i, m := range mons {
				if m.Primary {
					idx = i
				}
			}
		}
		m := mons[idx]
		scale := 1.0
		if m.W > cfg.maxW {
			scale = float64(cfg.maxW) / float64(m.W)
		}
		nw := int(float64(m.W)*scale+0.5) &^ 1
		nh := int(float64(m.H)*scale+0.5) &^ 1
		if nw != sw || nh != sh || m != mon || idx != monIdx {
			sw, sh, mon, monIdx = nw, nh, m, idx
			tw, th = (sw+tile-1)/tile, (sh+tile-1)/tile
			prev, cur = nil, make([]byte, sw*sh*4)
			low = make([]bool, tw*th)
			c.sendJSON(map[string]any{"t": "geo", "w": sw, "h": sh, "mon": idx, "monitors": mons})
		}
		if c.full.Swap(false) {
			prev = nil
		}

		// flow control: at most two frames on the way to the phone
		if c.flight.Load() >= 2 {
			if stall.IsZero() {
				stall = time.Now()
			}
			if time.Since(stall) > 4*time.Second {
				c.flight.Store(0)
				stall = time.Time{}
			}
			select {
			case <-c.ackCh:
			case <-c.done:
				return
			case <-time.After(200 * time.Millisecond):
			}
			continue
		}
		stall = time.Time{}

		err := cp.Grab(mon, sw, sh, cur)
		if ok, sec := err == nil, onSecureDesktop(); ok != deskOK || sec != secure {
			deskOK, secure = ok, sec
			c.sendJSON(map[string]any{"t": "desk", "ok": ok, "secure": sec})
		}
		if err != nil {
			time.Sleep(400 * time.Millisecond)
			prev = nil
			continue
		}

		q := cfg.q
		changed := diffTiles(prev, cur, sw, sh, tw, th)
		any := false
		for _, ch := range changed {
			if ch {
				any = true
				break
			}
		}
		if !any {
			if !refined && time.Since(lastChange) > 350*time.Millisecond {
				// screen is still: resend the soft tiles crisp so text is readable
				copy(changed, low)
				for i := range low {
					low[i] = false
				}
				refined = true
				q = 90
				any = true
			}
		} else {
			lastChange = time.Now()
			if q < 85 {
				refined = false
				for i, ch := range changed {
					if ch {
						low[i] = true
					}
				}
			}
		}
		if any {
			rects := mergeTiles(changed, tw, th, sw, sh)
			seq++
			msg := encodeFrame(seq, rects, cur, sw, q)
			c.flight.Add(1)
			c.write(websocket.BinaryMessage, msg)
			if prev == nil {
				prev = make([]byte, len(cur))
			}
			prev, cur = cur, prev
		}
		if d := 40*time.Millisecond - time.Since(start); d > 0 {
			time.Sleep(d)
		}
	}
}

func diffTiles(prev, cur []byte, w, h, tw, th int) []bool {
	changed := make([]bool, tw*th)
	if prev == nil {
		for i := range changed {
			changed[i] = true
		}
		return changed
	}
	stride := w * 4
	for ty := 0; ty < th; ty++ {
		y0, y1 := ty*tile, min((ty+1)*tile, h)
		for tx := 0; tx < tw; tx++ {
			x0, x1 := tx*tile*4, min((tx+1)*tile, w)*4
			for y := y0; y < y1; y++ {
				o := y * stride
				if !bytes.Equal(prev[o+x0:o+x1], cur[o+x0:o+x1]) {
					changed[ty*tw+tx] = true
					break
				}
			}
		}
	}
	return changed
}

// mergeTiles turns the changed-tile grid into a small set of rectangles and
// cuts big ones into bands so they can be encoded on several cores.
func mergeTiles(changed []bool, tw, th, w, h int) []rect {
	type run struct{ x0, x1, y0, y1 int }
	var open, out []run
	for ty := 0; ty < th; ty++ {
		var row []run
		for tx := 0; tx < tw; {
			if !changed[ty*tw+tx] {
				tx++
				continue
			}
			s := tx
			for tx < tw && changed[ty*tw+tx] {
				tx++
			}
			row = append(row, run{s, tx, ty, ty + 1})
		}
		var next []run
		for _, r := range row {
			merged := false
			for i, o := range open {
				if o.x0 == r.x0 && o.x1 == r.x1 && o.y1 == ty && o.y1-o.y0 < 2 {
					o.y1 = ty + 1
					next = append(next, o)
					open[i].x0 = -1
					merged = true
					break
				}
			}
			if !merged {
				next = append(next, r)
			}
		}
		for _, o := range open {
			if o.x0 >= 0 {
				out = append(out, o)
			}
		}
		open = next
	}
	out = append(out, open...)
	rects := make([]rect, 0, len(out))
	for _, r := range out {
		x, y := r.x0*tile, r.y0*tile
		rects = append(rects, rect{x, y, min(r.x1*tile, w) - x, min(r.y1*tile, h) - y})
	}
	return rects
}

var bufPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}

func encodeFrame(seq uint32, rects []rect, frame []byte, w, q int) []byte {
	bufs := make([]*bytes.Buffer, len(rects))
	sem := make(chan struct{}, runtime.NumCPU())
	var wg sync.WaitGroup
	for i, r := range rects {
		wg.Add(1)
		sem <- struct{}{}
		go func(i int, r rect) {
			defer wg.Done()
			defer func() { <-sem }()
			img := image.NewRGBA(image.Rect(0, 0, r.w, r.h))
			for y := 0; y < r.h; y++ {
				src := frame[((r.y+y)*w+r.x)*4:]
				dst := img.Pix[y*img.Stride:]
				for x := 0; x < r.w*4; x += 4 {
					dst[x], dst[x+1], dst[x+2], dst[x+3] = src[x+2], src[x+1], src[x], 255
				}
			}
			b := bufPool.Get().(*bytes.Buffer)
			b.Reset()
			jpeg.Encode(b, img, &jpeg.Options{Quality: q})
			bufs[i] = b
		}(i, r)
	}
	wg.Wait()
	size := 7
	for _, b := range bufs {
		size += 12 + b.Len()
	}
	out := make([]byte, 7, size)
	out[0] = 1
	binary.LittleEndian.PutUint32(out[1:], seq)
	binary.LittleEndian.PutUint16(out[5:], uint16(len(rects)))
	var hd [12]byte
	for i, r := range rects {
		binary.LittleEndian.PutUint16(hd[0:], uint16(r.x))
		binary.LittleEndian.PutUint16(hd[2:], uint16(r.y))
		binary.LittleEndian.PutUint16(hd[4:], uint16(r.w))
		binary.LittleEndian.PutUint16(hd[6:], uint16(r.h))
		binary.LittleEndian.PutUint32(hd[8:], uint32(bufs[i].Len()))
		out = append(out, hd[:]...)
		out = append(out, bufs[i].Bytes()...)
		bufPool.Put(bufs[i])
	}
	return out
}
