package tui

import (
	"reflect"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/ziadalzarka/peel/internal/app"
)

// Theme holds every style the UI draws with, so colours are chosen in one
// place rather than scattered through the renderers.
type Theme struct {
	Added       lipgloss.Style
	AddedFill   lipgloss.Style
	Removed     lipgloss.Style
	RemovedFill lipgloss.Style
	Context     lipgloss.Style
	Gutter      lipgloss.Style
	HunkHead    lipgloss.Style
	FileHead    lipgloss.Style
	Note        lipgloss.Style
	Comment     lipgloss.Style
	Resolved    lipgloss.Style
	Author      lipgloss.Style
	Cursor      lipgloss.Style
	Selected    lipgloss.Style
	Header      lipgloss.Style
	Footer      lipgloss.Style
	Key         lipgloss.Style
	Status      lipgloss.Style
	Question    lipgloss.Style
	Error       lipgloss.Style
	Staged      lipgloss.Style
	Partial     lipgloss.Style
	Dim         lipgloss.Style
	Title       lipgloss.Style
}

type palette struct {
	green, red, blue, yellow, purple, velvet, grey, faint, text lipgloss.Color
	greenFill, redFill                                          lipgloss.Color
}

var darkPalette = palette{
	green:     "#3fb950",
	red:       "#f85149",
	blue:      "#58a6ff",
	yellow:    "#d29922",
	purple:    "#bc8cff",
	velvet:    "#e0719f",
	grey:      "#8b949e",
	faint:     "#6e7681",
	text:      "#e6edf3",
	greenFill: "#16321f",
	redFill:   "#3a1c1f",
}

var lightPalette = palette{
	green:     "#17702f",
	red:       "#c01f2a",
	blue:      "#0a5cc2",
	yellow:    "#7d4e00",
	purple:    "#7340cf",
	velvet:    "#9e2a5e",
	grey:      "#59636e",
	faint:     "#6e7781",
	text:      "#1f2328",
	greenFill: "#dafbe1",
	redFill:   "#ffe5e2",
}

func NewTheme(dark bool) Theme {
	p := lightPalette
	if dark {
		p = darkPalette
	}
	return Theme{
		Added:       lipgloss.NewStyle().Foreground(p.green),
		AddedFill:   lipgloss.NewStyle().Background(p.greenFill),
		Removed:     lipgloss.NewStyle().Foreground(p.red),
		RemovedFill: lipgloss.NewStyle().Background(p.redFill),
		Context:     lipgloss.NewStyle().Foreground(p.text),
		Gutter:      lipgloss.NewStyle().Foreground(p.faint),
		HunkHead:    lipgloss.NewStyle().Foreground(p.purple),
		FileHead:    lipgloss.NewStyle().Foreground(p.text).Bold(true),
		Note:        lipgloss.NewStyle().Foreground(p.grey).Italic(true),
		Comment:     lipgloss.NewStyle().Foreground(p.yellow),
		Resolved:    lipgloss.NewStyle().Foreground(p.faint).Strikethrough(true),
		Author:      lipgloss.NewStyle().Foreground(p.grey),
		Cursor:      lipgloss.NewStyle().Foreground(p.blue).Bold(true),
		Selected:    lipgloss.NewStyle().Reverse(true),
		Header:      lipgloss.NewStyle().Foreground(p.text).Bold(true),
		Footer:      lipgloss.NewStyle().Foreground(p.grey),
		Key:         lipgloss.NewStyle().Foreground(p.blue),
		Status:      lipgloss.NewStyle().Foreground(p.green),
		Question:    lipgloss.NewStyle().Foreground(p.velvet),
		Error:       lipgloss.NewStyle().Foreground(p.red).Bold(true),
		Staged:      lipgloss.NewStyle().Foreground(p.green),
		Partial:     lipgloss.NewStyle().Foreground(p.yellow),
		Dim:         lipgloss.NewStyle().Foreground(p.faint),
		Title:       lipgloss.NewStyle().Foreground(p.purple).Bold(true),
	}
}

const (
	followSchemeOn  = "\x1b[?2031h"
	followSchemeOff = "\x1b[?2031l"
	darkSchemeSeq   = "\x1b[?997;1n"
	lightSchemeSeq  = "\x1b[?997;2n"
)

func isDark(mode app.ThemeMode) bool {
	switch mode {
	case app.ThemeLight:
		return false
	case app.ThemeDark:
		return true
	}
	return lipgloss.HasDarkBackground()
}

func colorSchemeReport(msg tea.Msg) (dark, ok bool) {
	v := reflect.ValueOf(msg)
	if !v.IsValid() || v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
		return false, false
	}
	switch string(v.Bytes()) {
	case darkSchemeSeq:
		return true, true
	case lightSchemeSeq:
		return false, true
	}
	return false, false
}

func (m *Model) followScheme(dark bool) {
	if !m.followsTerminal {
		return
	}
	m.theme = NewTheme(dark)
	var syntax *Highlighter
	if m.syntaxOn {
		syntax = NewHighlighter(dark)
	}
	m.renderer.Restyle(m.theme, syntax)
	styleInput(&m.input, m.theme)
}
