package tui

import (
	"context"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
	"github.com/ziadalzarka/peel/internal/app"
	"github.com/ziadalzarka/peel/internal/store"
)

var foregroundSeq = regexp.MustCompile(`\x1b\[38;5;(\d+)m`)

func TestLightSyntaxColoursAreDarkEnoughToReadOnALightBackground(t *testing.T) {
	h := NewHighlighter(false)
	if h == nil {
		t.Fatal("no highlighter for a light terminal")
	}
	for path, line := range map[string]string{
		"main.go":   `func main() { fmt.Println("hi", 42) } // note`,
		"app.ts":    `const x: number = foo.bar(1) as any;`,
		"query.sql": `SELECT id FROM users WHERE name = 'x';`,
		"notes.md":  "## Heading with **bold**, [a link](https://x.io) and `code`",
		"broken.go": `x := "unterminated`,
	} {
		got := h.Line(path, line)
		if strings.Contains(got, "\x1b[48;") {
			t.Errorf("%s: %q paints a background behind the code", path, got)
		}
		for _, m := range foregroundSeq.FindAllStringSubmatch(got, -1) {
			n, _ := strconv.Atoi(m[1])
			if ratio := contrastOnWhite(termenv.ANSI256Color(n)); ratio < 4.5 {
				t.Errorf("%s: colour %d in %q is %.1f:1 on white, want at least 4.5:1", path, n, got, ratio)
			}
		}
	}
}

func contrastOnWhite(c termenv.Color) float64 {
	r, g, b := termenv.ConvertToRGB(c).LinearRgb()
	return 1.05 / (0.2126*r + 0.7152*g + 0.0722*b + 0.05)
}

type schemeRecorder struct{ dark, ok bool }

func (r *schemeRecorder) Init() tea.Cmd { return nil }

func (r *schemeRecorder) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if dark, ok := colorSchemeReport(msg); ok {
		r.dark, r.ok = dark, true
		return r, tea.Quit
	}
	return r, nil
}

func (r *schemeRecorder) View() string { return "" }

func TestBubbleteaPassesOnTheTerminalsLightOrDarkNotice(t *testing.T) {
	for seq, wantDark := range map[string]bool{darkSchemeSeq: true, lightSchemeSeq: false} {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		rec := &schemeRecorder{}
		program := tea.NewProgram(rec,
			tea.WithContext(ctx),
			tea.WithInput(strings.NewReader(seq)),
			tea.WithOutput(io.Discard),
			tea.WithoutRenderer(),
			tea.WithoutSignals(),
		)
		_, _ = program.Run()
		cancel()
		if !rec.ok {
			t.Errorf("%q never reached the model as a light or dark notice", seq)
			continue
		}
		if rec.dark != wantDark {
			t.Errorf("%q read as dark=%v, want %v", seq, rec.dark, wantDark)
		}
	}
}

type terminalNotice []byte

func newStyledModel(t *testing.T, mode app.ThemeMode) *Model {
	t.Helper()
	backend := newFakeBackend(newSession(t, twoFileDiff))
	backend.walkViews = store.NewReviewStore(t.TempDir()+"/walkthrough.json", "").Viewed()
	return New(context.Background(), backend, backend.session, nil,
		WithThemeMode(mode), WithoutSyntax(), WithSize(100, 30))
}

func textColour(m *Model) lipgloss.TerminalColor { return m.theme.Context.GetForeground() }

func TestTheReviewSwitchesBetweenLightAndDarkWithTheTerminal(t *testing.T) {
	m := newStyledModel(t, app.ThemeAuto)

	m.Update(terminalNotice(lightSchemeSeq))
	if got := textColour(m); got != lightPalette.text {
		t.Errorf("after a light notice, text = %v, want %v", got, lightPalette.text)
	}

	m.Update(terminalNotice(darkSchemeSeq))
	if got := textColour(m); got != darkPalette.text {
		t.Errorf("after a dark notice, text = %v, want %v", got, darkPalette.text)
	}
}

func TestAThemeSetInConfigIgnoresTheTerminal(t *testing.T) {
	m := newStyledModel(t, app.ThemeDark)
	if got := textColour(m); got != darkPalette.text {
		t.Fatalf("peel.theme dark opened with text = %v, want %v", got, darkPalette.text)
	}

	m.Update(terminalNotice(lightSchemeSeq))
	if got := textColour(m); got != darkPalette.text {
		t.Errorf("a light notice changed text to %v under peel.theme dark", got)
	}
}

func TestLightThemeOpensLight(t *testing.T) {
	m := newStyledModel(t, app.ThemeLight)
	if got := textColour(m); got != lightPalette.text {
		t.Errorf("peel.theme light opened with text = %v, want %v", got, lightPalette.text)
	}
}
