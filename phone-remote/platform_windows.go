//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	pSetProcessDpiAwarenessContext = user32.NewProc("SetProcessDpiAwarenessContext")
	pSetProcessDPIAware            = user32.NewProc("SetProcessDPIAware")
	pGetDC                         = user32.NewProc("GetDC")
	pReleaseDC                     = user32.NewProc("ReleaseDC")
	pGetSystemMetrics              = user32.NewProc("GetSystemMetrics")
	pEnumDisplayMonitors           = user32.NewProc("EnumDisplayMonitors")
	pGetMonitorInfoW               = user32.NewProc("GetMonitorInfoW")
	pSendInput                     = user32.NewProc("SendInput")
	pMapVirtualKeyW                = user32.NewProc("MapVirtualKeyW")
	pGetCursorInfo                 = user32.NewProc("GetCursorInfo")
	pLoadCursorW                   = user32.NewProc("LoadCursorW")
	pOpenInputDesktop              = user32.NewProc("OpenInputDesktop")
	pSetThreadDesktop              = user32.NewProc("SetThreadDesktop")
	pCloseDesktop                  = user32.NewProc("CloseDesktop")
	pGetUserObjectInformationW     = user32.NewProc("GetUserObjectInformationW")
	pOpenClipboard                 = user32.NewProc("OpenClipboard")
	pCloseClipboard                = user32.NewProc("CloseClipboard")
	pEmptyClipboard                = user32.NewProc("EmptyClipboard")
	pGetClipboardData              = user32.NewProc("GetClipboardData")
	pSetClipboardData              = user32.NewProc("SetClipboardData")
	pLockWorkStation               = user32.NewProc("LockWorkStation")

	pCreateCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection   = gdi32.NewProc("CreateDIBSection")
	pSelectObject       = gdi32.NewProc("SelectObject")
	pDeleteObject       = gdi32.NewProc("DeleteObject")
	pDeleteDC           = gdi32.NewProc("DeleteDC")
	pBitBlt             = gdi32.NewProc("BitBlt")
	pStretchBlt         = gdi32.NewProc("StretchBlt")
	pSetStretchBltMode  = gdi32.NewProc("SetStretchBltMode")
	pSetBrushOrgEx      = gdi32.NewProc("SetBrushOrgEx")

	pGlobalAlloc  = kernel32.NewProc("GlobalAlloc")
	pGlobalLock   = kernel32.NewProc("GlobalLock")
	pGlobalUnlock = kernel32.NewProc("GlobalUnlock")
	pGlobalFree   = kernel32.NewProc("GlobalFree")
)

const sasEventName = `Global\PhoneRemoteSAS`

func platInit() {
	// physical pixels everywhere, whatever the display scaling
	if r, _, _ := pSetProcessDpiAwarenessContext.Call(^uintptr(3)); r == 0 { // PER_MONITOR_AWARE_V2
		pSetProcessDPIAware.Call()
	}
	capThread = newDeskThread()
	inThread = newDeskThread()
}

func dataDir() string {
	pd := filepath.Join(os.Getenv("ProgramData"), "PhoneRemote")
	if st, err := os.Stat(pd); err == nil && st.IsDir() {
		probe := filepath.Join(pd, ".probe")
		if f, err := os.Create(probe); err == nil {
			f.Close()
			os.Remove(probe)
			return pd
		}
	}
	return filepath.Join(os.Getenv("LOCALAPPDATA"), "PhoneRemote")
}

func isFullAccess() bool {
	u, err := windows.GetCurrentProcessToken().GetTokenUser()
	return err == nil && u.User.Sid.IsWellKnown(windows.WinLocalSystemSid)
}

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000} // CREATE_NO_WINDOW
}

func openBrowser(url string) {
	exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

func serviceInstalled() bool {
	cmd := exec.Command("sc.exe", "query", serviceName)
	hideWindow(cmd)
	return cmd.Run() == nil
}

func launchSession() error {
	if serviceInstalled() {
		cmd := exec.Command("sc.exe", "start", serviceName)
		hideWindow(cmd)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return errors.New("could not start the Phone Remote service: " + string(out))
		}
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "host")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000 | 0x00000200} // + NEW_PROCESS_GROUP
	return cmd.Start()
}

// ---------- a thread that follows the input desktop ----------
//
// Windows shows the lock screen and admin (UAC) prompts on a separate
// "secure" desktop. A thread only sees and controls the desktop it is
// attached to, so capture and input each run on a dedicated OS thread that
// re-attaches whenever the active desktop changes. Attaching to the secure
// desktop needs the SYSTEM account, which is what the service provides.

type deskThread struct {
	ch       chan func()
	lastSync time.Time
	desk     uintptr
	name     string
	gen      int
	blocked  atomic.Bool
	secure   atomic.Bool
}

var capThread, inThread *deskThread

func newDeskThread() *deskThread {
	t := &deskThread{ch: make(chan func(), 256)}
	go func() {
		runtime.LockOSThread()
		for f := range t.ch {
			t.sync()
			f()
		}
	}()
	return t
}

func (t *deskThread) do(f func()) {
	done := make(chan struct{})
	t.ch <- func() { f(); close(done) }
	<-done
}

func (t *deskThread) sync() {
	if time.Since(t.lastSync) < 150*time.Millisecond {
		return
	}
	t.lastSync = time.Now()
	h, _, _ := pOpenInputDesktop.Call(0, 0, 0x10000000) // GENERIC_ALL
	if h == 0 {
		// no access: a secure desktop is showing and we are not SYSTEM
		t.blocked.Store(true)
		t.secure.Store(true)
		return
	}
	var buf [128]uint16
	var n uint32
	pGetUserObjectInformationW.Call(h, 2 /*UOI_NAME*/, uintptr(unsafe.Pointer(&buf[0])), unsafe.Sizeof(buf), uintptr(unsafe.Pointer(&n)))
	name := windows.UTF16ToString(buf[:])
	if name == t.name && !t.blocked.Load() {
		pCloseDesktop.Call(h)
		return
	}
	if r, _, _ := pSetThreadDesktop.Call(h); r == 0 {
		pCloseDesktop.Call(h)
		t.blocked.Store(true)
		t.secure.Store(true)
		return
	}
	if t.desk != 0 {
		pCloseDesktop.Call(t.desk)
	}
	t.desk, t.name = h, name
	t.gen++
	t.blocked.Store(false)
	t.secure.Store(name != "Default")
}

func onSecureDesktop() bool { return capThread.secure.Load() }

// ---------- monitors ----------

type winRect struct{ L, T, R, B int32 }

type monitorInfo struct {
	Size    uint32
	Monitor winRect
	Work    winRect
	Flags   uint32
}

var (
	monMu   sync.Mutex
	monList []Monitor
	monCB   = syscall.NewCallback(func(hMon, hdc, lprc, lparam uintptr) uintptr {
		mi := monitorInfo{Size: uint32(unsafe.Sizeof(monitorInfo{}))}
		if r, _, _ := pGetMonitorInfoW.Call(hMon, uintptr(unsafe.Pointer(&mi))); r != 0 {
			monList = append(monList, Monitor{
				X: int(mi.Monitor.L), Y: int(mi.Monitor.T),
				W: int(mi.Monitor.R - mi.Monitor.L), H: int(mi.Monitor.B - mi.Monitor.T),
				Primary: mi.Flags&1 != 0,
			})
		}
		return 1
	})
)

func listMonitors() []Monitor {
	monMu.Lock()
	defer monMu.Unlock()
	monList = nil
	pEnumDisplayMonitors.Call(0, 0, monCB, 0)
	res := append([]Monitor(nil), monList...)
	sort.SliceStable(res, func(i, j int) bool {
		if res[i].Primary != res[j].Primary {
			return res[i].Primary
		}
		return res[i].X < res[j].X
	})
	return res
}

// ---------- screen capture ----------

type bitmapInfoHeader struct {
	Size          uint32
	Width, Height int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPPM, YPPM    int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type capturer struct {
	gen        int
	hMem, hBmp uintptr
	oldBmp     uintptr
	bits       unsafe.Pointer
	w, h       int
}

var errBlocked = errors.New("screen is protected")

func newCapturer() *capturer { return &capturer{} }

func (c *capturer) free() {
	if c.hMem != 0 {
		pSelectObject.Call(c.hMem, c.oldBmp)
		pDeleteObject.Call(c.hBmp)
		pDeleteDC.Call(c.hMem)
		c.hMem, c.hBmp, c.bits = 0, 0, nil
	}
}

func (c *capturer) Close() { capThread.do(c.free) }

// Grab copies the monitor, scaled to w x h, into buf as top-down BGRA.
func (c *capturer) Grab(m Monitor, w, h int, buf []byte) error {
	var err error
	capThread.do(func() {
		if capThread.blocked.Load() {
			err = errBlocked
			return
		}
		hScreen, _, _ := pGetDC.Call(0)
		if hScreen == 0 {
			err = errors.New("no screen")
			return
		}
		defer pReleaseDC.Call(0, hScreen)
		if c.hMem == 0 || c.gen != capThread.gen || c.w != w || c.h != h {
			c.free()
			c.hMem, _, _ = pCreateCompatibleDC.Call(hScreen)
			bi := bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32}
			c.hBmp, _, _ = pCreateDIBSection.Call(c.hMem, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&c.bits)), 0, 0)
			if c.hMem == 0 || c.hBmp == 0 || c.bits == nil {
				if c.hMem != 0 {
					pDeleteDC.Call(c.hMem)
				}
				c.hMem, c.hBmp, c.bits = 0, 0, nil
				err = errors.New("could not create capture surface")
				return
			}
			c.oldBmp, _, _ = pSelectObject.Call(c.hMem, c.hBmp)
			pSetStretchBltMode.Call(c.hMem, 4) // HALFTONE: smooth downscale
			pSetBrushOrgEx.Call(c.hMem, 0, 0, 0)
			c.gen, c.w, c.h = capThread.gen, w, h
		}
		const rop = 0x00CC0020 | 0x40000000 // SRCCOPY | CAPTUREBLT
		var r uintptr
		if w == m.W && h == m.H {
			r, _, _ = pBitBlt.Call(c.hMem, 0, 0, uintptr(w), uintptr(h), hScreen, uintptr(int32(m.X)), uintptr(int32(m.Y)), rop)
		} else {
			r, _, _ = pStretchBlt.Call(c.hMem, 0, 0, uintptr(w), uintptr(h), hScreen, uintptr(int32(m.X)), uintptr(int32(m.Y)), uintptr(m.W), uintptr(m.H), rop)
		}
		if r == 0 {
			capThread.lastSync = time.Time{} // re-check the desktop right away
			err = errors.New("capture failed")
			return
		}
		copy(buf, unsafe.Slice((*byte)(c.bits), w*h*4))
	})
	return err
}

// ---------- input ----------

type mouseInput struct {
	typ       uint32
	_         uint32
	dx, dy    int32
	mouseData uint32
	flags     uint32
	time      uint32
	_         uint32
	extra     uintptr
}

type keybdInput struct {
	typ      uint32
	_        uint32
	vk, scan uint16
	flags    uint32
	time     uint32
	_        uint32
	extra    uintptr
	_        [8]byte
}

func sendMouse(in mouseInput) {
	in.typ = 0
	pSendInput.Call(1, uintptr(unsafe.Pointer(&in)), unsafe.Sizeof(in))
}

func sendKeys(ins []keybdInput) {
	if len(ins) == 0 {
		return
	}
	for i := range ins {
		ins[i].typ = 1
	}
	pSendInput.Call(uintptr(len(ins)), uintptr(unsafe.Pointer(&ins[0])), unsafe.Sizeof(ins[0]))
}

func metric(i int) int {
	r, _, _ := pGetSystemMetrics.Call(uintptr(i))
	return int(int32(r))
}

func inputMove(x, y int) {
	inThread.do(func() {
		vx, vy, vw, vh := metric(76), metric(77), metric(78), metric(79)
		if vw <= 0 || vh <= 0 {
			return
		}
		px := min(max(x-vx, 0), vw-1)
		py := min(max(y-vy, 0), vh-1)
		sendMouse(mouseInput{
			dx:    int32((px*65536 + vw - 1) / vw),
			dy:    int32((py*65536 + vh - 1) / vh),
			flags: 0x0001 | 0x8000 | 0x4000, // MOVE | ABSOLUTE | VIRTUALDESK
		})
	})
}

func inputButton(b int, down bool) {
	flags := [3][2]uint32{{0x0004, 0x0002}, {0x0010, 0x0008}, {0x0040, 0x0020}}
	i := 0
	if down {
		i = 1
	}
	inThread.do(func() { sendMouse(mouseInput{flags: flags[b][i]}) })
}

func inputWheel(dx, dy int) {
	inThread.do(func() {
		if dy != 0 {
			sendMouse(mouseInput{flags: 0x0800, mouseData: uint32(int32(dy))})
		}
		if dx != 0 {
			sendMouse(mouseInput{flags: 0x1000, mouseData: uint32(int32(dx))})
		}
	})
}

func isExtended(vk int) bool {
	switch vk {
	case 0x21, 0x22, 0x23, 0x24, 0x25, 0x26, 0x27, 0x28, 0x2C, 0x2D, 0x2E, 0x5B, 0x5C, 0x5D, 0x6F, 0x90, 0xA3, 0xA5:
		return true
	}
	return false
}

func keyEvent(vk int, down bool) keybdInput {
	sc, _, _ := pMapVirtualKeyW.Call(uintptr(vk), 0)
	k := keybdInput{vk: uint16(vk), scan: uint16(sc)}
	if isExtended(vk) {
		k.flags |= 0x0001
	}
	if !down {
		k.flags |= 0x0002
	}
	return k
}

func inputKey(vk int, down bool) {
	inThread.do(func() { sendKeys([]keybdInput{keyEvent(vk, down)}) })
}

func inputText(s string) {
	inThread.do(func() {
		var batch []keybdInput
		flush := func() {
			sendKeys(batch)
			batch = batch[:0]
		}
		n := 0
		for _, r := range s {
			switch r {
			case '\r':
				continue
			case '\n':
				batch = append(batch, keyEvent(0x0D, true), keyEvent(0x0D, false))
			case '\t':
				batch = append(batch, keyEvent(0x09, true), keyEvent(0x09, false))
			default:
				for _, u := range utf16.Encode([]rune{r}) {
					batch = append(batch, keybdInput{scan: u, flags: 0x0004}, keybdInput{scan: u, flags: 0x0004 | 0x0002})
				}
			}
			if n++; n%24 == 0 {
				flush()
				time.Sleep(4 * time.Millisecond) // long pastes: give the app time to keep up
			}
		}
		flush()
	})
}

type cursorInfoT struct {
	Size    uint32
	Flags   uint32
	HCursor uintptr
	X, Y    int32
}

var (
	cursorOnce   sync.Once
	cursorShapes = map[uintptr]string{}
)

func cursorInfo() (x, y int, shape string, ok bool) {
	cursorOnce.Do(func() {
		for id, name := range map[uintptr]string{
			32512: "arrow", 32513: "text", 32514: "wait", 32650: "arrow", 32649: "hand",
			32644: "ew", 32645: "ns", 32642: "nwse", 32643: "nesw", 32646: "move", 32515: "cross", 32648: "no",
		} {
			if h, _, _ := pLoadCursorW.Call(0, id); h != 0 {
				cursorShapes[h] = name
			}
		}
	})
	inThread.do(func() {
		ci := cursorInfoT{Size: uint32(unsafe.Sizeof(cursorInfoT{}))}
		if r, _, _ := pGetCursorInfo.Call(uintptr(unsafe.Pointer(&ci))); r == 0 {
			return
		}
		x, y, ok = int(ci.X), int(ci.Y), true
		shape = cursorShapes[ci.HCursor]
		if shape == "" {
			shape = "arrow"
		}
	})
	return
}

// ---------- clipboard ----------

func openClipboard() bool {
	for i := 0; i < 10; i++ {
		if r, _, _ := pOpenClipboard.Call(0); r != 0 {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

func clipboardGet() (s string, err error) {
	inThread.do(func() {
		if !openClipboard() {
			err = errors.New("clipboard busy")
			return
		}
		defer pCloseClipboard.Call()
		h, _, _ := pGetClipboardData.Call(13) // CF_UNICODETEXT
		if h == 0 {
			return
		}
		p, _, _ := pGlobalLock.Call(h)
		if p == 0 {
			return
		}
		defer pGlobalUnlock.Call(h)
		s = windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&p)))
	})
	return
}

func clipboardSet(s string) (err error) {
	inThread.do(func() {
		u, e := windows.UTF16FromString(s)
		if e != nil {
			err = e
			return
		}
		if !openClipboard() {
			err = errors.New("clipboard busy")
			return
		}
		defer pCloseClipboard.Call()
		pEmptyClipboard.Call()
		h, _, _ := pGlobalAlloc.Call(0x0002, uintptr(len(u)*2)) // GMEM_MOVEABLE
		if h == 0 {
			err = errors.New("out of memory")
			return
		}
		p, _, _ := pGlobalLock.Call(h)
		if p == 0 {
			pGlobalFree.Call(h)
			err = errors.New("clipboard lock failed")
			return
		}
		copy(unsafe.Slice(*(**uint16)(unsafe.Pointer(&p)), len(u)), u)
		pGlobalUnlock.Call(h)
		if r, _, _ := pSetClipboardData.Call(13, h); r == 0 {
			pGlobalFree.Call(h)
			err = errors.New("clipboard refused the text")
		}
	})
	return
}

// ---------- Ctrl+Alt+Del and lock ----------

func sendSAS() error {
	name, _ := windows.UTF16PtrFromString(sasEventName)
	ev, err := windows.OpenEvent(0x0002 /*EVENT_MODIFY_STATE*/, false, name)
	if err != nil {
		return errors.New("Ctrl+Alt+Del needs the full-access install (run Install on the PC).")
	}
	defer windows.CloseHandle(ev)
	return windows.SetEvent(ev)
}

func lockPC() error {
	if isFullAccess() {
		// LockWorkStation must come from the signed-in user, so run it as them
		sid := windows.WTSGetActiveConsoleSessionId()
		var tok windows.Token
		if err := windows.WTSQueryUserToken(sid, &tok); err == nil {
			defer tok.Close()
			desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
			cmdline, _ := windows.UTF16PtrFromString(`rundll32.exe user32.dll,LockWorkStation`)
			si := windows.StartupInfo{Desktop: desktop}
			si.Cb = uint32(unsafe.Sizeof(si))
			var pi windows.ProcessInformation
			if err := windows.CreateProcessAsUser(tok, nil, cmdline, nil, nil, false, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi); err == nil {
				windows.CloseHandle(pi.Thread)
				windows.CloseHandle(pi.Process)
				return nil
			}
		}
	}
	var ok uintptr
	inThread.do(func() { ok, _, _ = pLockWorkStation.Call() })
	if ok != 0 {
		return nil
	}
	return errors.New("Could not lock the PC.")
}
