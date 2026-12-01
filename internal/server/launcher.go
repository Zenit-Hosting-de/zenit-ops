package server

import (
	"net"
	"os/exec"
	"runtime"
)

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
	for _, iface := range ifaces {
		if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipNet, ok := a.(*net.IPNet); ok && ipNet.IP != nil && !ipNet.IP.IsLoopback() {
				if v4 := ipNet.IP.To4(); v4 != nil {
					return v4.String()
				}
			}
		}
	}
	return "127.0.0.1"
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
				if err := exec.Command(path, "--app="+targetURL).Start(); err == nil {
					return "app-window (" + bin + ")"
				}
			}
		}
		_ = exec.Command("cmd", "/c", "start", "", targetURL).Start()
		return "default-browser"

	case "darwin":
		chromeApps := []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
		}
		for _, bin := range chromeApps {
			if err := exec.Command(bin, "--app="+targetURL).Start(); err == nil {
				return "app-window"
			}
		}
		_ = exec.Command("open", targetURL).Start()
		return "default-browser"

	default: // linux
		candidates := []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"}
		for _, bin := range candidates {
			if path, err := exec.LookPath(bin); err == nil {
				if err := exec.Command(path, "--app="+targetURL).Start(); err == nil {
					return "app-window (" + bin + ")"
				}
			}
		}
		if path, err := exec.LookPath("xdg-open"); err == nil {
			_ = exec.Command(path, targetURL).Start()
			return "default-browser (xdg-open)"
		}
		return "none (no browser detected)"
	}
}
