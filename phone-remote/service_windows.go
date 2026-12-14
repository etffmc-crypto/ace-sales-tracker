//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

// The service is "start on demand": while stopped, no process exists. When
// started it launches the host inside the signed-in (console) session under
// the SYSTEM account, which is what lets the host see and control the lock
// screen and admin prompts. When the host ends, the service stops itself.

type svcHandler struct{}

func runService() {
	dir := filepath.Join(os.Getenv("ProgramData"), "PhoneRemote")
	os.MkdirAll(dir, 0o755)
	if f, err := os.OpenFile(filepath.Join(dir, "service.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
		log.SetOutput(f)
	}
	if err := svc.Run(serviceName, svcHandler{}); err != nil {
		log.Printf("service: %v", err)
	}
}

func (svcHandler) Execute(args []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	s <- svc.Status{State: svc.StartPending}
	stop := make(chan struct{})
	done := make(chan struct{})
	go func() { supervise(stop); close(done) }()
	s <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	for {
		select {
		case <-done:
			s <- svc.Status{State: svc.StopPending}
			return false, 0
		case c := <-r:
			switch c.Cmd {
			case svc.Interrogate:
				s <- c.CurrentStatus
			case svc.Stop, svc.Shutdown:
				s <- svc.Status{State: svc.StopPending}
				close(stop)
				<-done
				return false, 0
			}
		}
	}
}

func sasLoop() {
	name, _ := windows.UTF16PtrFromString(sasEventName)
	ev, err := windows.CreateEvent(nil, 0, 0, name)
	if err != nil {
		log.Printf("sas event: %v", err)
		return
	}
	sendSASProc := windows.NewLazySystemDLL("sas.dll").NewProc("SendSAS")
	for {
		if r, _ := windows.WaitForSingleObject(ev, windows.INFINITE); r != windows.WAIT_OBJECT_0 {
			return
		}
		if sendSASProc.Find() == nil {
			sendSASProc.Call(0)
		}
	}
}

func spawnInSession(sid uint32) (windows.Handle, error) {
	exe, err := os.Executable()
	if err != nil {
		return 0, err
	}
	var tok, dup windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_ALL_ACCESS, &tok); err != nil {
		return 0, fmt.Errorf("open token: %w", err)
	}
	defer tok.Close()
	if err := windows.DuplicateTokenEx(tok, windows.MAXIMUM_ALLOWED, nil, windows.SecurityImpersonation, windows.TokenPrimary, &dup); err != nil {
		return 0, fmt.Errorf("duplicate token: %w", err)
	}
	defer dup.Close()
	if err := windows.SetTokenInformation(dup, windows.TokenSessionId, (*byte)(unsafe.Pointer(&sid)), 4); err != nil {
		return 0, fmt.Errorf("set session: %w", err)
	}
	desktop, _ := windows.UTF16PtrFromString(`winsta0\default`)
	cmdline, _ := windows.UTF16PtrFromString(`"` + exe + `" host`)
	si := windows.StartupInfo{Desktop: desktop}
	si.Cb = uint32(unsafe.Sizeof(si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcessAsUser(dup, nil, cmdline, nil, nil, false, windows.CREATE_NO_WINDOW, nil, nil, &si, &pi); err != nil {
		return 0, fmt.Errorf("start host: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	return pi.Process, nil
}

func postStop() {
	c := http.Client{Timeout: 2 * time.Second}
	if resp, err := c.Post(adminURL("/api/stop"), "application/json", nil); err == nil {
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}
}

func supervise(stop <-chan struct{}) {
	go sasLoop()
	fails := 0
	for {
		sid := windows.WTSGetActiveConsoleSessionId()
		if sid == 0xFFFFFFFF {
			select {
			case <-stop:
				return
			case <-time.After(time.Second):
			}
			continue
		}
		started := time.Now()
		proc, err := spawnInSession(sid)
		if err != nil {
			log.Printf("%v", err)
			if fails++; fails > 5 {
				return
			}
			time.Sleep(2 * time.Second)
			continue
		}
		log.Printf("host started in session %d", sid)
		respawn := false
		for !respawn {
			ev, _ := windows.WaitForSingleObject(proc, 500)
			if ev == windows.WAIT_OBJECT_0 {
				var code uint32
				windows.GetExitCodeProcess(proc, &code)
				windows.CloseHandle(proc)
				log.Printf("host exited with code %d", code)
				if code == 0 {
					return // ended on purpose: nothing stays running
				}
				if time.Since(started) < 10*time.Second {
					if fails++; fails > 5 {
						return
					}
				} else {
					fails = 0
				}
				time.Sleep(time.Second)
				respawn = true
				continue
			}
			select {
			case <-stop:
				postStop()
				if ev, _ := windows.WaitForSingleObject(proc, 4000); ev != windows.WAIT_OBJECT_0 {
					windows.TerminateProcess(proc, 1)
					teardownReach()
				}
				windows.CloseHandle(proc)
				return
			default:
			}
			if now := windows.WTSGetActiveConsoleSessionId(); now != sid {
				// someone signed out or switched user: follow the screen
				log.Printf("console session changed %d -> %d", sid, now)
				windows.TerminateProcess(proc, 1)
				windows.WaitForSingleObject(proc, 3000)
				windows.CloseHandle(proc)
				respawn = true
			}
		}
	}
}

// ---------- install / uninstall (run elevated) ----------

const svcSDDL = "D:(A;;CCLCSWRPWPDTLOCRRC;;;SY)(A;;CCDCLCSWRPWPDTLOCRSDRCWDWO;;;BA)(A;;CCLCSWRPWPLOCRRC;;;IU)(A;;CCLCSWLOCRRC;;;SU)"
const fwRule = "Phone Remote (Tailscale only)"
const sasKey = `SOFTWARE\Microsoft\Windows\CurrentVersion\Policies\System`

func run(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	hideWindow(cmd)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

func waitStopped(s *mgr.Service) {
	for i := 0; i < 40; i++ {
		st, err := s.Query()
		if err != nil || st.State == svc.Stopped {
			return
		}
		time.Sleep(250 * time.Millisecond)
	}
}

func install() error {
	m, err := mgr.Connect()
	if err != nil {
		return errors.New("this needs administrator rights: right-click Install.cmd and choose Run as administrator")
	}
	defer m.Disconnect()
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	dstDir := filepath.Join(os.Getenv("ProgramFiles"), "PhoneRemote")
	dst := filepath.Join(dstDir, "phoneremote.exe")

	existing, _ := m.OpenService(serviceName)
	if existing != nil {
		existing.Control(svc.Stop)
		waitStopped(existing)
	}
	postStop() // a session started without the service
	time.Sleep(500 * time.Millisecond)

	fmt.Println("1/5  Copying the program to", dstDir)
	if err := os.MkdirAll(dstDir, 0o755); err != nil {
		return err
	}
	if !strings.EqualFold(exe, dst) {
		var cerr error
		for i := 0; i < 10; i++ {
			if cerr = copyFile(exe, dst); cerr == nil {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if cerr != nil {
			return fmt.Errorf("could not copy the program: %w", cerr)
		}
	}

	fmt.Println("2/5  Creating the settings folder")
	data := filepath.Join(os.Getenv("ProgramData"), "PhoneRemote")
	os.MkdirAll(data, 0o755)
	// migrate pairings made before the install
	old := filepath.Join(os.Getenv("LOCALAPPDATA"), "PhoneRemote", "devices.json")
	if _, err := os.Stat(filepath.Join(data, "devices.json")); err != nil {
		copyFile(old, filepath.Join(data, "devices.json"))
	}
	run("icacls", data, "/grant", "*S-1-5-32-545:(OI)(CI)M", "/T", "/Q")

	fmt.Println("3/5  Registering the on-demand service (stopped until you start a session)")
	if existing != nil {
		cfg, err := existing.Config()
		if err == nil {
			cfg.BinaryPathName = `"` + dst + `" service`
			cfg.StartType = mgr.StartManual
			existing.UpdateConfig(cfg)
		}
		existing.Close()
	} else {
		s, err := m.CreateService(serviceName, dst, mgr.Config{
			DisplayName: appName,
			Description: "Lets your paired phone control this PC over Tailscale. Starts only on request and stops when the session ends.",
			StartType:   mgr.StartManual,
		}, "service")
		if err != nil {
			return fmt.Errorf("could not create the service: %w", err)
		}
		s.Close()
	}
	// let the signed-in user (and Jarvis) start and stop it without an admin prompt
	if out, err := run("sc.exe", "sdset", serviceName, svcSDDL); err != nil {
		fmt.Println("     note: could not allow non-admin start:", out)
	}

	fmt.Println("4/5  Allowing Ctrl+Alt+Del from the phone")
	if k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, sasKey, registry.SET_VALUE); err == nil {
		k.SetDWordValue("SoftwareSASGeneration", 1)
		k.Close()
	}
	run("netsh", "advfirewall", "firewall", "delete", "rule", "name="+fwRule)
	run("netsh", "advfirewall", "firewall", "add", "rule", "name="+fwRule, "dir=in", "action=allow",
		"program="+dst, "protocol=TCP", fmt.Sprintf("localport=%d", publicPort), "remoteip=100.64.0.0/10")

	fmt.Println("5/5  Starting a session")
	if out, err := run("sc.exe", "start", serviceName); err != nil {
		return fmt.Errorf("installed, but the service did not start: %s", out)
	}
	s, err := waitRunning(40 * time.Second)
	if err != nil {
		return errors.New("installed, but the host did not come up; see " + filepath.Join(data, "host.log"))
	}
	fmt.Println()
	printStatus(s)
	fmt.Println("\nInstalled. To start it later:  \"" + dst + "\" start")
	return nil
}

func uninstall() error {
	m, err := mgr.Connect()
	if err != nil {
		return errors.New("this needs administrator rights: right-click Uninstall.cmd and choose Run as administrator")
	}
	defer m.Disconnect()
	postStop()
	if s, err := m.OpenService(serviceName); err == nil {
		s.Control(svc.Stop)
		waitStopped(s)
		s.Delete()
		s.Close()
	}
	run("netsh", "advfirewall", "firewall", "delete", "rule", "name="+fwRule)
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, sasKey, registry.SET_VALUE); err == nil {
		k.DeleteValue("SoftwareSASGeneration")
		k.Close()
	}
	teardownReach()
	fmt.Println("Removed the service, firewall rule and Ctrl+Alt+Del setting.")
	fmt.Println("You can now delete", filepath.Join(os.Getenv("ProgramFiles"), "PhoneRemote"), "and", filepath.Join(os.Getenv("ProgramData"), "PhoneRemote"))
	return nil
}
