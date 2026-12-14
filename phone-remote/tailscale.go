package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"time"
)

func tailscaleExe() string {
	if p, err := exec.LookPath("tailscale"); err == nil {
		return p
	}
	for _, p := range []string{
		`C:\Program Files\Tailscale\tailscale.exe`,
		`C:\Program Files (x86)\Tailscale\tailscale.exe`,
	} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func runTailscale(timeout time.Duration, args ...string) (string, error) {
	exe := tailscaleExe()
	if exe == "" {
		return "", errors.New("Tailscale is not installed on this PC")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, args...)
	hideWindow(cmd)
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		err = fmt.Errorf("timed out")
	}
	return out.String(), err
}

type tsPeer struct {
	HostName string   `json:"HostName"`
	DNSName  string   `json:"DNSName"`
	OS       string   `json:"OS"`
	Online   bool     `json:"Online"`
	IPs      []string `json:"TailscaleIPs"`
}

type tsStatus struct {
	BackendState string            `json:"BackendState"`
	Self         tsPeer            `json:"Self"`
	Peer         map[string]tsPeer `json:"Peer"`
}

func tailscaleStatus() (*tsStatus, error) {
	out, err := runTailscale(8*time.Second, "status", "--json")
	if err != nil {
		return nil, fmt.Errorf("Tailscale did not answer (%v)", err)
	}
	var st tsStatus
	if err := json.Unmarshal([]byte(out), &st); err != nil {
		return nil, fmt.Errorf("could not read Tailscale status: %v", err)
	}
	return &st, nil
}

type reach struct {
	URL     string // address the phone opens
	Secure  bool   // https through Tailscale Serve
	Problem string // plain-words reason when not fully working
	FixURL  string
	Listen  []string // extra listen addresses (fallback mode)
}

var urlRe = regexp.MustCompile(`https://login\.tailscale\.com/\S+`)

// setupReach makes this PC reachable from the tailnet. Preferred: Tailscale
// Serve terminates HTTPS on servePort and proxies to our loopback port, so
// nothing is exposed outside the tailnet and no firewall rule is needed.
func setupReach() reach {
	st, err := tailscaleStatus()
	if err != nil {
		return reach{Problem: err.Error() + ". Install Tailscale and sign in, then start again."}
	}
	if st.BackendState != "Running" {
		return reach{Problem: "Tailscale is installed but not connected (state: " + st.BackendState + "). Open Tailscale, connect, then start again."}
	}
	dns := strings.TrimSuffix(st.Self.DNSName, ".")
	target := fmt.Sprintf("http://127.0.0.1:%d", publicPort)
	out, err := runTailscale(25*time.Second, "serve", "--bg", fmt.Sprintf("--https=%d", servePort), target)
	if err == nil && dns != "" {
		return reach{URL: fmt.Sprintf("https://%s:%d", dns, servePort), Secure: true}
	}
	r := reach{
		Problem: "Secure addresses (HTTPS) are not switched on for your Tailscale account yet. It is a one-time click; until then the phone app works but cannot be installed with Face ID.",
		FixURL:  urlRe.FindString(out),
	}
	if r.FixURL == "" {
		r.FixURL = "https://login.tailscale.com/admin/dns"
	}
	// fallback: plain HTTP straight on the Tailscale address
	for _, ip := range st.Self.IPs {
		if strings.Contains(ip, ".") {
			r.Listen = append(r.Listen, fmt.Sprintf("%s:%d", ip, publicPort))
			r.URL = fmt.Sprintf("http://%s:%d", ip, publicPort)
		}
	}
	return r
}

func teardownReach() {
	runTailscale(8*time.Second, "serve", fmt.Sprintf("--https=%d", servePort), "off")
}

type peerInfo struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Online bool   `json:"online"`
}

// otherPCs lists the other Windows machines on the tailnet so the phone app
// can offer them in "Add a PC".
func otherPCs() []peerInfo {
	st, err := tailscaleStatus()
	if err != nil {
		return nil
	}
	var res []peerInfo
	for _, p := range st.Peer {
		if !strings.EqualFold(p.OS, "windows") {
			continue
		}
		dns := strings.TrimSuffix(p.DNSName, ".")
		if dns == "" {
			continue
		}
		res = append(res, peerInfo{Name: p.HostName, URL: fmt.Sprintf("https://%s:%d", dns, servePort), Online: p.Online})
	}
	sort.Slice(res, func(i, j int) bool { return res[i].Name < res[j].Name })
	return res
}
