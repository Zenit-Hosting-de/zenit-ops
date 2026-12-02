package server

import (
	"net"
	"os"
	"os/exec"
	"runtime"
	"strings"
)

const (
	lanIfaceSkip        = 0
	lanIfaceLowPriority = 1
	lanIfacePreferred   = 2
)

type lanIfaceCandidate struct {
	name  string
	flags net.Flags
	ips   []net.IP
}

func classifyLANInterface(name string) int {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return lanIfacePreferred
	}
	for _, prefix := range []string{"docker", "veth", "br-", "virbr", "cni", "flannel", "podman"} {
		if strings.HasPrefix(lower, prefix) {
			return lanIfaceSkip
		}
	}
	if strings.HasPrefix(lower, "tailscale") {
		return lanIfaceLowPriority
	}
	return lanIfacePreferred
}

func selectLANIPFromCandidates(candidates []lanIfaceCandidate) string {
	fallbackIP := ""
	for _, cand := range candidates {
		if (cand.flags&net.FlagUp) == 0 || (cand.flags&net.FlagLoopback) != 0 {
			continue
		}
		prio := classifyLANInterface(cand.name)
		if prio == lanIfaceSkip {
			continue
		}
		for _, ip := range cand.ips {
			if ip == nil || ip.IsLoopback() {
				continue
			}
			v4 := ip.To4()
			if v4 == nil {
				continue
			}
			if prio == lanIfacePreferred {
				return v4.String()
			}
			if fallbackIP == "" {
				fallbackIP = v4.String()
			}
		}
	}
	if fallbackIP != "" {
		return fallbackIP
	}
	return "127.0.0.1"
}

// DetectLANIP returns the preferred non-loopback IPv4 address for LAN access.
func DetectLANIP() string {
	// Preferred: determine outbound interface IP without sending packets
	if conn, err := net.Dial("udp", "8.8.8.8:80"); err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsLoopback() {
			if v4 := addr.IP.To4(); v4 != nil {
				return v4.String()
			}
		}
	}

	ifaces, err := net.Interfaces()
	if err != nil {
		return "127.0.0.1"
	}
	candidates := make([]lanIfaceCandidate, 0, len(ifaces))
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		ips := make([]net.IP, 0, len(addrs))
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP != nil {
				ips = append(ips, ipNet.IP)
			}
		}
		candidates = append(candidates, lanIfaceCandidate{
			name:  iface.Name,
			flags: iface.Flags,
			ips:   ips,
		})
	}
	return selectLANIPFromCandidates(candidates)
}

func startAndReap(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

// OpenAppWindow launches Zenit Ops in a frameless Chromium/Edge --app window,
// falling back cleanly to the default system browser.
func OpenAppWindow(targetURL string) string {
	switch runtime.GOOS {
	case "windows":
		candidates := []string{
			"msedge",
			"chrome",
			`C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
			`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		}
		for _, bin := range candidates {
			if path, err := exec.LookPath(bin); err == nil {
				if err := startAndReap(exec.Command(path, "--app="+targetURL)); err == nil {
					return "app-window (" + bin + ")"
				}
			}
		}
		_ = startAndReap(exec.Command("cmd", "/c", "start", "", targetURL))
		return "default-browser"

	case "darwin":
		chromeApps := []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
		for _, bin := range chromeApps {
			if err := startAndReap(exec.Command(bin, "--app="+targetURL)); err == nil {
				return "app-window"
			}
		}
		_ = startAndReap(exec.Command("open", targetURL))
		return "default-browser"

	default: // linux
		if runtime.GOOS == "linux" &&
			strings.TrimSpace(os.Getenv("DISPLAY")) == "" &&
			strings.TrimSpace(os.Getenv("WAYLAND_DISPLAY")) == "" {
			return "headless-no-display"
		}
		candidates := []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"}
		for _, bin := range candidates {
			if path, err := exec.LookPath(bin); err == nil {
				if err := startAndReap(exec.Command(path, "--app="+targetURL)); err == nil {
					return "app-window (" + bin + ")"
				}
			}
		}
		if path, err := exec.LookPath("xdg-open"); err == nil {
			_ = startAndReap(exec.Command(path, targetURL))
			return "default-browser (xdg-open)"
		}
		return "none (no browser detected)"
	}
}
