package tui

import (
	"os/exec"
)

// openURL opens u in the user's browser via xdg-open (Linux).
func openURL(u string) error {
	return exec.Command("xdg-open", u).Start()
}

// truncateWidth cuts s to at most max display cells, on rune boundaries.
func truncateWidth(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max-1]) + "…"
}
