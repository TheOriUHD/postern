package platform

import (
	"strings"

	"postern/hub/internal/core"
)

// uaInfo is a coarse User-Agent summary used for default device names.
type uaInfo struct {
	Browser string // "Firefox", "Chrome", ...; "" if unknown
	OS      string // "Linux", "macOS", ...; "" if unknown
}

func parseUA(ua string) uaInfo {
	var i uaInfo
	l := strings.ToLower(ua)
	switch {
	case strings.Contains(l, "iphone"):
		i.OS = "iPhone"
	case strings.Contains(l, "ipad"):
		i.OS = "iPad"
	case strings.Contains(l, "android"):
		i.OS = "Android"
	case strings.Contains(l, "cros"):
		i.OS = "ChromeOS"
	case strings.Contains(l, "mac os x") || strings.Contains(l, "macintosh") || strings.Contains(l, "darwin"):
		i.OS = "macOS"
	case strings.Contains(l, "windows"):
		i.OS = "Windows"
	case strings.Contains(l, "linux") || strings.Contains(l, "x11"):
		i.OS = "Linux"
	case strings.Contains(l, "freebsd"):
		i.OS = "FreeBSD"
	}
	switch {
	case strings.Contains(l, "electron") || strings.Contains(l, "posterndesktop") || strings.Contains(l, "mailclientdesktop"):
		i.Browser = "Desktop app"
	case strings.Contains(l, "edg/") || strings.Contains(l, "edga/") || strings.Contains(l, "edgios/"):
		i.Browser = "Edge"
	case strings.Contains(l, "opr/") || strings.Contains(l, "opera"):
		i.Browser = "Opera"
	case strings.Contains(l, "firefox/") || strings.Contains(l, "fxios/"):
		i.Browser = "Firefox"
	case strings.Contains(l, "vivaldi"):
		i.Browser = "Vivaldi"
	case strings.Contains(l, "chrome/") || strings.Contains(l, "crios/") || strings.Contains(l, "chromium/"):
		i.Browser = "Chrome"
	case strings.Contains(l, "safari/"):
		i.Browser = "Safari"
	}
	return i
}

// platformSummary is the protocol Device.platform ("macOS", "iOS", ...).
func platformSummary(client, ua string) string {
	i := parseUA(ua)
	switch client {
	case core.ClientIOS:
		if i.OS == "iPad" {
			return "iPadOS"
		}
		return "iOS"
	case core.ClientAndroid:
		return "Android"
	case core.ClientWatchOS:
		return "watchOS"
	}
	switch i.OS {
	case "iPhone":
		return "iOS"
	case "iPad":
		return "iPadOS"
	case "":
		return "Unknown"
	}
	return i.OS
}

// defaultDeviceName derives a human device name ("Firefox on Linux").
func defaultDeviceName(client, ua string) string {
	i := parseUA(ua)
	switch client {
	case core.ClientIOS:
		if i.OS == "iPad" {
			return "iPad"
		}
		return "iPhone"
	case core.ClientAndroid:
		return "Android device"
	case core.ClientWatchOS:
		return "Apple Watch"
	case core.ClientDesktop:
		if i.OS != "" {
			return "Desktop app on " + i.OS
		}
		return "Desktop app"
	}
	b := i.Browser
	if b == "" || b == "Desktop app" {
		b = "Browser"
	}
	if i.OS != "" {
		return b + " on " + i.OS
	}
	return b
}

// cleanDeviceName trims and bounds a client-supplied device name.
func cleanDeviceName(name, client, ua string) string {
	n := strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name))
	if rs := []rune(n); len(rs) > 80 {
		n = string(rs[:80])
	}
	if n == "" {
		return defaultDeviceName(client, ua)
	}
	return n
}
