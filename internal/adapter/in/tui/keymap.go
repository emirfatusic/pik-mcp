package tui

import (
	"github.com/charmbracelet/bubbles/key"
)

// keys is the central keybinding set. Each tab matches against the subset it
// understands; unmatched keys fall through.
var keys = struct {
	quit      key.Binding
	forceQuit key.Binding
	help      key.Binding
	tabNext   key.Binding
	tabPrev   key.Binding

	enter     key.Binding
	back      key.Binding
	up        key.Binding
	down      key.Binding
	left      key.Binding
	right     key.Binding
	toggle    key.Binding
	searchNow key.Binding

	open        key.Binding
	filters     key.Binding
	retry       key.Binding
	clear       key.Binding
	clearAll    key.Binding
	nextPage    key.Binding
	prevPage    key.Binding
	invNextPage key.Binding
	invPrevPage key.Binding
	home        key.Binding
	end         key.Binding
	pgUp        key.Binding
	pgDown      key.Binding

	save      key.Binding
	publish   key.Binding
	stepNext  key.Binding
	stepPrev  key.Binding
	saveWatch key.Binding
	watches   key.Binding
	runAll    key.Binding
	start     key.Binding
	stop      key.Binding
}{
	quit:      key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit")),
	forceQuit: key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "force quit")),
	help:      key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "help")),
	tabNext:   key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "next tab")),
	tabPrev:   key.NewBinding(key.WithKeys("shift+tab"), key.WithHelp("shift+tab", "prev tab")),

	enter:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "select")),
	back:      key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back")),
	up:        key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up")),
	down:      key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down")),
	left:      key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "prev")),
	right:     key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "next")),
	toggle:    key.NewBinding(key.WithKeys(" "), key.WithHelp("space", "toggle")),
	searchNow: key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "search")),

	open:     key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "open in browser")),
	filters:  key.NewBinding(key.WithKeys("f", "esc"), key.WithHelp("f", "edit filters")),
	retry:    key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "retry")),
	clear:    key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "clear")),
	clearAll: key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "clear all")),
	nextPage:    key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "next page")),
	prevPage:    key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "prev page")),
	invNextPage: key.NewBinding(key.WithKeys("]", ">"), key.WithHelp("]", "next page")),
	invPrevPage: key.NewBinding(key.WithKeys("[", "<", "p"), key.WithHelp("[", "prev page")),
	home:        key.NewBinding(key.WithKeys("home", "g"), key.WithHelp("g", "top")),
	end:         key.NewBinding(key.WithKeys("end", "G"), key.WithHelp("G", "bottom")),
	pgUp:        key.NewBinding(key.WithKeys("pgup", "ctrl+u"), key.WithHelp("pgup", "page up")),
	pgDown:      key.NewBinding(key.WithKeys("pgdown", "ctrl+d"), key.WithHelp("pgdn", "page down")),

	save:      key.NewBinding(key.WithKeys("ctrl+s"), key.WithHelp("ctrl+s", "save")),
	publish:   key.NewBinding(key.WithKeys("ctrl+p"), key.WithHelp("ctrl+p", "save & publish")),
	stepNext:  key.NewBinding(key.WithKeys("ctrl+right", "f2"), key.WithHelp("ctrl+→/F2", "next step")),
	stepPrev:  key.NewBinding(key.WithKeys("ctrl+left", "f3"), key.WithHelp("ctrl+←/F3", "prev step")),
	saveWatch: key.NewBinding(key.WithKeys("ctrl+w"), key.WithHelp("ctrl+w", "save watch")),
	watches:   key.NewBinding(key.WithKeys("ctrl+o"), key.WithHelp("ctrl+o", "watches")),
	runAll:    key.NewBinding(key.WithKeys("R"), key.WithHelp("R", "run all watches")),
	start:     key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "start/stop")),
	stop:      key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "stop server")),
}
