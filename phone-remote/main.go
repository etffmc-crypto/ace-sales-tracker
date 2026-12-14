// Phone Remote: control this Windows PC from a phone over Tailscale.
//
// Commands:
//
//	phoneremote            start (if needed) and open the control page on this PC
//	phoneremote start      start a session (what Jarvis runs)
//	phoneremote stop       end the session; nothing keeps running
//	phoneremote status     say whether a session is running and at which address
//	phoneremote pair       start and open the pairing page (QR code)
//	phoneremote install    (admin) install the on-demand service for lock screen + admin prompts
//	phoneremote uninstall  (admin) remove the service
//	phoneremote host       run the host in this console (used internally and for debugging)
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const (
	appName     = "Phone Remote"
	serviceName = "PhoneRemote"
	version     = "1.0.0"
	publicPort  = 47800 // loopback; Tailscale Serve proxies HTTPS to this
	adminPort   = 47801 // loopback only; control page for this PC
	servePort   = 8443  // HTTPS port on the tailnet
)

func adminURL(path string) string {
	return fmt.Sprintf("http://127.0.0.1:%d%s", adminPort, path)
}

type statusInfo struct {
	Running   bool   `json:"running"`
	Name      string `json:"name"`
	Version   string `json:"version"`
	URL       string `json:"url"`
	Secure    bool   `json:"secure"`
	Mode      string `json:"mode"`
	Problem   string `json:"problem"`
	FixURL    string `json:"fixUrl"`
	Connected string `json:"connected"`
	Devices   int    `json:"devices"`
}

func fetchStatus() (*statusInfo, error) {
	c := http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := c.Get(adminURL("/api/status"))
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var s statusInfo
	if err := json.NewDecoder(resp.Body).Decode(&s); err != nil {
		return nil, err
	}
	return &s, nil
}

func waitRunning(d time.Duration) (*statusInfo, error) {
	deadline := time.Now().Add(d)
	var err error
	for time.Now().Before(deadline) {
		var s *statusInfo
		if s, err = fetchStatus(); err == nil {
			return s, nil
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil, err
}

func cmdStart() (*statusInfo, error) {
	if s, err := fetchStatus(); err == nil {
		return s, nil
	}
	if err := launchSession(); err != nil {
		return nil, err
	}
	// the first start can wait on Tailscale for a certificate
	return waitRunning(40 * time.Second)
}

func printStatus(s *statusInfo) {
	fmt.Printf("%s %s is running on %s\n", appName, s.Version, s.Name)
	fmt.Printf("  mode:    %s\n", s.Mode)
	if s.URL != "" {
		fmt.Printf("  address: %s\n", s.URL)
	}
	if s.Problem != "" {
		fmt.Printf("  problem: %s\n", s.Problem)
		if s.FixURL != "" {
			fmt.Printf("  fix:     %s\n", s.FixURL)
		}
	}
	fmt.Printf("  paired phones: %d\n", s.Devices)
	if s.Connected != "" {
		fmt.Printf("  connected now: %s\n", s.Connected)
	}
}

func main() {
	cmd := ""
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "host":
		fs := flag.NewFlagSet("host", flag.ExitOnError)
		dev := fs.String("dev", "", "development: listen on this address and skip Tailscale")
		data := fs.String("data", "", "data directory")
		fs.Parse(os.Args[2:])
		runHost(*dev, *data)
	case "service":
		runService()
	case "install":
		exitOn(install())
	case "uninstall":
		exitOn(uninstall())
	case "start":
		s, err := cmdStart()
		exitOn(err)
		printStatus(s)
	case "stop":
		c := http.Client{Timeout: 3 * time.Second}
		resp, err := c.Post(adminURL("/api/stop"), "application/json", nil)
		if err != nil {
			fmt.Println("Not running.")
			return
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		fmt.Println("Stopped. Nothing is left running.")
	case "status":
		s, err := fetchStatus()
		if err != nil {
			fmt.Println("Not running.")
			os.Exit(1)
		}
		printStatus(s)
	case "version":
		fmt.Println(version)
	case "", "pair", "open":
		s, err := cmdStart()
		exitOn(err)
		printStatus(s)
		openBrowser(adminURL("/"))
	default:
		fmt.Println("usage: phoneremote [start|stop|status|pair|install|uninstall|host]")
		os.Exit(2)
	}
}

func exitOn(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func setupLog(dir string) {
	p := filepath.Join(dir, "host.log")
	if st, err := os.Stat(p); err == nil && st.Size() > 1<<20 {
		os.Rename(p, p+".old")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	log.SetOutput(teeLog{f})
}

// teeLog writes to the log file and, when there is a console, to it as well.
type teeLog struct{ f *os.File }

func (t teeLog) Write(p []byte) (int, error) {
	os.Stderr.Write(p) // no console when started by the service: ignore
	return t.f.Write(p)
}
