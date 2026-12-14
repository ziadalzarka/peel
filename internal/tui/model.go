package tui

import (
	"context"
	"fmt"
	"reflect"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textarea"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/ziadalzarka/peel/internal/app"
	"github.com/ziadalzarka/peel/internal/git"
	"github.com/ziadalzarka/peel/internal/store"
)

// mode is which of the UI's screens has the keyboard.
type mode int

const (
	modeBrowse mode = iota
	modeComment
	modeHelp
	modeConfirm
	modeFind
	// modeReview is the summary being written for a review about to be posted,
	// and modeReviewEvent is the choice of what posting it does to the pull
	// request. The question that actually sends it is a modeConfirm after those.
	modeReview
	modeReviewEvent
)

// Model is the review UI's state.
//
// Everything it needs from the outside arrives through Backend, so Update can be
// driven key by key in a test with no terminal and no repository.
type Model struct {
	ctx     context.Context
	backend Backend

	session    *app.Session
	comments   []store.Comment
	hiddenRuns []store.HiddenRun
	openRuns   map[string]bool
	// othersHidden is review mode switched off: the notes anyone else signed are
	// out of the diff, leaving the reviewer's own, and nothing is collapsed. It is
	// a display change and nothing else: what is hidden is still in the store, and
	// `A` puts it back.
	othersHidden bool
	me           store.Author
	doc          Document
	collapsed    map[string]bool
	// stagedFolds are the files folded away because they were staged, as opposed
	// to put away by hand. A change arriving in one of those is unreviewed work
	// in a file the reviewer was finished with, so it opens again; a file folded
	// deliberately was closed on purpose and stays closed.
	stagedFolds map[string]bool
	// sideFolds overrides, by path, whether a part-staged file's index half is
	// hidden. It holds only what the reviewer has said with `space`; everything
	// else takes the default.
	sideFolds map[string]bool
	// context is each side's own copy of the file its hunks are numbered
	// against, which is what the unchanged code around a hunk is read out of. A
	// copy is replaced behind the screen when the file it came out of moves on,
	// and left alone when it has not, so a change to one file costs a read of
	// that file rather than of the changeset around it.
	context map[FileSide][]string
	// revealed is how far each run of hidden code has been opened, by `space` on
	// the row standing where it was left out.
	revealed map[ExpandKey]int

	cursor int
	// sel is the run of lines marked with shift and an arrow to write one note
	// about, and nil when nothing is marked.
	sel  *selection
	drag *drag
	top  int
	// fileRows is the side pane's tree: the changed files under the directories
	// they live in, one row each. It is rebuilt with the document, since it is
	// the same files laid out a second way.
	fileRows []paneRow
	// fileTop is the first row drawn in the side pane. It scrolls
	// independently of the diff, and only follows the diff when the marked file
	// has left the pane.
	fileTop     int
	filePaneOff bool
	// xoff is how far the code has been slid sideways under a pinned gutter, for
	// reading a line too long for the pane. It is a property of the window
	// rather than of the cursor, so moving between files keeps it.
	xoff int

	mode   mode
	layout Layout

	width  int
	height int
	screen []string

	theme           Theme
	renderer        *Renderer
	followsTerminal bool
	syntaxOn        bool

	input   textarea.Model
	pending anchor
	// editing is the ID of the note the editor was opened on, and empty when
	// what is being written is a new one. It is what makes `enter` rewrite that
	// note rather than leave a second one beside it.
	editing string
	// ask is the question the footer is putting to the reviewer, and what to do
	// if they say yes. It is set only in modeConfirm.
	ask *confirm
	// posting is the review being sent to the code host: the summary written for
	// it and what it does to the pull request. It is held from `P` until the
	// question is answered, since the editor it was written in is gone by then.
	posting *posting
	// find is the file search, and is only being typed into in modeFind.
	find finder
	// helpTop is the first line of the help screen drawn, for the terminals too
	// short to hold every key at once.
	helpTop int

	// walkSteps is the narrative parsed into the groups it comments on, kept so
	// the diff can be laid out again when the terminal resizes or a step folds.
	walkSteps   []store.Step
	walkIndex   int
	walkWritten bool
	// walkLoaded reports that a narrative has been fetched, so opening the
	// walkthrough again does not pay a provider for one twice.
	walkLoaded bool
	// walkOn lays the diff out under the walkthrough's groups. Turning it off
	// puts the files back in git's order with no commentary between them.
	walkOn bool
	// walkFolded hides a step's explanation, by step index.
	walkID         string
	authoredWalkID string
	walkViewed     map[string]bool
	walkFolded     map[int]bool
	commentFolds   map[string]bool
	descFolded     bool
	// hist is what has been pressed and what has been taken back.
	hist history
	// walkCode identifies the code the narrative was written about: git diff
	// HEAD, which reads the same whether a change is staged or not, so staging a
	// hunk does not date the narrative.
	walkCode string
	// walkStale reports that the code moved on under the narrative, so what it
	// says may no longer be true and `W` is worth pressing.
	walkStale bool

	// moves is where the cursor goes once a file has been dealt with, one
	// setting for `s` and one for `space`. It is read from git config at
	// startup, since the keys it governs draw before they ask git anything.
	moves app.Moves
	// stageMode is what `s` takes: the whole file the cursor is in, or the one
	// hunk it is in. It opens on `peel.stageMode`, read from git config at
	// startup with the moves for the same reason, and `S` switches it, since
	// which size a file wants is not always the size the pass started in.
	stageMode app.StageMode
	// staged is the last hunk staged and when, which is what a second press of
	// `s` is read against.
	staged lastStage
	// now is the clock the double press is measured on, so a test can press a key
	// twice without the two presses being a microsecond apart.
	now func() time.Time

	// follow re-reads the repository on a timer, for watching a build or an
	// agent change files while reviewing.
	follow bool
	// pollEvery is how often follow mode checks. Zero means the default.
	pollEvery  time.Duration
	watchJumps bool
	jumpSeen   time.Time
	// fingerprint identifies the diff currently on screen, so a poll that finds
	// nothing new can be dropped instead of redrawing under the reviewer.
	fingerprint string

	busy   string
	status string
	err    error

	// writes counts the changes on screen whose write has not been read back
	// yet. The goroutines doing the writing count themselves out of it, so it is
	// atomic; what it is for is in optimistic.go.
	writes atomic.Int32
	// drawn counts every change ever drawn ahead of its write, and only ever goes
	// up. It dates a background read against the presses around it: a read that
	// started at one count and comes back at a higher one read the repository
	// before a change the reviewer can already see.
	drawn atomic.Int32
	// writing gates the next write on the one before it, keeping peel's git
	// calls in the order the keys were pressed.
	writing chan struct{}
	// unsavedIDs numbers the comments drawn before their write landed.
	unsavedIDs int

	quitting bool
}

// defaultPollEvery is how often follow mode re-reads the repository. Long
// enough that a large repository is not re-diffed constantly, short enough that
// a build finishing feels immediate.
const defaultPollEvery = 2 * time.Second

// lastStage is the hunk stage a second press of the key is measured against: the
// file it was in, and when it was pressed.
type lastStage struct {
	path string
	at   time.Time
}

// doubleWindow is how close two presses of `s` have to be, staging by hunk, to
// mean the whole file.
//
// Short enough that a pass down a file, reading each hunk before deciding about
// it, never trips it — nobody reads a hunk in a third of a second — and long
// enough that a deliberate double press is one movement of the finger rather
// than a race.
const doubleWindow = 300 * time.Millisecond

// options are the knobs New accepts.
type options struct {
	theme     Theme
	themeSet  bool
	themeMode app.ThemeMode
	layout    Layout
	syntax    *Highlighter
	syntaxSet bool
	width     int
	height    int
	follow    bool
	pollEvery time.Duration
	provider  string
	moves     app.Moves
	stageMode app.StageMode
	me        store.Author
	jumps     bool
}

// Option customises a Model.
type Option func(*options)

// WithTheme replaces the colour scheme.
func WithTheme(t Theme) Option { return func(o *options) { o.theme, o.themeSet = t, true } }

func WithThemeMode(mode app.ThemeMode) Option { return func(o *options) { o.themeMode = mode } }

// WithLayout sets the initial diff layout.
func WithLayout(l Layout) Option { return func(o *options) { o.layout = l } }

// WithoutSyntax turns off colouring by language, which tests rely on so
// rendered rows are comparable as plain text.
func WithoutSyntax() Option { return func(o *options) { o.syntax, o.syntaxSet = nil, true } }

// WithSize sets the initial terminal size, before the first resize arrives.
func WithSize(w, h int) Option {
	return func(o *options) { o.width, o.height = w, h }
}

// WithFollow starts in follow mode, re-reading the repository on a timer.
func WithFollow(on bool) Option { return func(o *options) { o.follow = on } }

// WithProvider selects the AI provider used for the walkthrough.
func WithProvider(name string) Option { return func(o *options) { o.provider = name } }

// WithPollInterval sets how often follow mode re-reads the repository.
func WithPollInterval(d time.Duration) Option {
	return func(o *options) { o.pollEvery = d }
}

// WithMoves sets where the cursor goes after a file has been staged and after
// one has been folded away.
func WithMoves(m app.Moves) Option { return func(o *options) { o.moves = m } }

// WithStageMode sets what `s` takes when the review opens: the whole file the
// cursor is in, or the one hunk it is in.
func WithStageMode(m app.StageMode) Option { return func(o *options) { o.stageMode = m } }

func WithAuthor(name store.Author) Option { return func(o *options) { o.me = name } }

// New builds the review UI for a session and the comments already on it.
func New(ctx context.Context, backend Backend, session *app.Session, comments []store.Comment, opts ...Option) *Model {
	cfg := options{width: 100, height: 30}
	for _, opt := range opts {
		opt(&cfg)
	}
	dark := isDark(cfg.themeMode)
	if !cfg.themeSet {
		cfg.theme = NewTheme(dark)
	}
	if !cfg.syntaxSet {
		cfg.syntax = NewHighlighter(dark)
	}

	m := &Model{
		ctx:          ctx,
		backend:      backend,
		session:      session,
		comments:     comments,
		collapsed:    map[string]bool{},
		stagedFolds:  map[string]bool{},
		sideFolds:    map[string]bool{},
		revealed:     map[ExpandKey]int{},
		layout:       cfg.layout,
		theme:        cfg.theme,
		renderer:     NewRenderer(cfg.theme, cfg.syntax),
		input:        newInput(cfg.theme),
		walkFolded:   map[int]bool{},
		commentFolds: map[string]bool{},
		hiddenRuns:   loadHiddenRuns(ctx, backend),
		openRuns:     map[string]bool{},
		moves:        cfg.moves.OrDefault(),
		stageMode:    cfg.stageMode.OrDefault(),
		me:           cfg.me,
		now:          time.Now,
		follow:       cfg.follow,
		pollEvery:    cfg.pollEvery,
		watchJumps:   cfg.jumps,
		jumpSeen:     time.Now().Add(-jumpMaxAge),
	}
	if m.pollEvery <= 0 {
		m.pollEvery = defaultPollEvery
	}
	m.followsTerminal = !cfg.themeSet && (cfg.themeMode == "" || cfg.themeMode == app.ThemeAuto)
	m.syntaxOn = cfg.syntax != nil
	m.fingerprint = fingerprintOf(session)
	m.restoreFolds()
	m.restoreOthersHidden()
	m.restoreDescriptionFold()
	m.resize(cfg.width, cfg.height)
	m.rebuild()
	m.cursor = m.doc.FirstStop()
	return m
}

// restoreFolds opens the review with the files folded away that were folded
// when it was last read, so a pass carried over from yesterday still shows what
// is left rather than starting again from the top.
//
// Why each one was folded is not written down, but it does not have to be: a
// folded file with all its changes in the index was folded by staging, since
// that is the only way a file ends up in both of those states. So a change
// landing in it tomorrow still opens it, the way it would have today.
func (m *Model) restoreFolds() {
	viewing := m.session.MarksViewed()
	if viewing {
		for _, f := range m.session.Files {
			if f.State() == git.StateStaged {
				m.collapsed[f.Path] = true
				m.stagedFolds[f.Path] = true
			}
		}
	}
	folded, err := m.backend.Folded()
	if err != nil {
		m.err = err
		return
	}
	for _, path := range folded {
		entry, ok := m.session.Entry(path)
		if !ok || (viewing && entry.State() == git.StatePartial) {
			continue
		}
		m.collapsed[path] = true
		if entry.State() == git.StateStaged {
			m.stagedFolds[path] = true
		}
	}
}

// restoreOthersHidden opens the review with everyone else's notes hidden if that
// is how it was last left, so a diff read without them stays that way rather
// than putting a review back that has been dealt with already.
//
// A review with nobody else's notes in it opens showing them whatever was written
// down. There is nothing to take out, and `A` says so rather than lifting a
// filter, so honouring one here would leave a header claiming notes are hidden
// and no key to disagree with it.
func (m *Model) restoreOthersHidden() {
	hidden, err := m.backend.OthersHidden()
	if err != nil {
		m.err = err
		return
	}
	m.othersHidden = hidden && (len(m.others(m.comments)) > 0 || m.activeRuns() > 0)
}

func (m *Model) restoreDescriptionFold() {
	folded, err := m.backend.DescriptionFolded()
	if err != nil {
		m.err = err
		return
	}
	m.descFolded = folded
}

// draftMinHeight and draftMaxHeight bound the inline editor. It opens small, so
// it barely parts the diff, and grows a row per line written until it would take
// the pane over — past that it scrolls inside itself.
const (
	draftMinHeight = 3
	draftMaxHeight = 12
)

// commentPlaceholder is what the editor says before a note is written. The
// summary editor `P` opens borrows the same textarea and says something else
// while it holds it, so this is what it is put back to.
const commentPlaceholder = "Write a review comment…"

func newInput(theme Theme) textarea.Model {
	ta := textarea.New()
	ta.Placeholder = commentPlaceholder
	ta.ShowLineNumbers = false
	ta.CharLimit = 4000
	// The editor draws in the comment's own bar and colour, so a note being
	// written reads as the note it is about to become. The line being typed on
	// takes the same colour rather than the library's highlight band, which would
	// sit as a block of background across a diff that now tints its own lines.
	ta.Prompt = "┃ "
	// Enter saves, since most comments are one line and reaching for a chord to
	// finish one is the wrong default. Writing a second line is the deliberate
	// press: shift+enter, which reaches the editor as alt+enter, and alt+enter
	// itself for the terminals that keep shift+enter to themselves.
	ta.KeyMap.InsertNewline = key.NewBinding(
		key.WithKeys("alt+enter"),
		key.WithHelp("shift+enter", "new line"),
	)
	styleInput(&ta, theme)
	ta.SetHeight(draftMinHeight)
	return ta
}

func styleInput(ta *textarea.Model, theme Theme) {
	for _, style := range []*textarea.Style{&ta.FocusedStyle, &ta.BlurredStyle} {
		style.Prompt = theme.Comment
		style.Text = theme.Comment
		style.CursorLine = theme.Comment
		style.Placeholder = theme.Note
	}
}

// Init satisfies tea.Model.
//
// The session and its comments are already loaded. What is left is the follow
// timer and the copies of the files the diff is measured against — read behind
// the first frame, since nothing on screen waits on them: until they land the
// diff is what git printed, with no offer to read past it.
func (m *Model) Init() tea.Cmd {
	cmd := m.contextCmd()
	if m.follow {
		cmd = tea.Batch(cmd, m.tickCmd())
	}
	if m.watchJumps {
		cmd = tea.Batch(cmd, m.jumpCmd())
	}
	return cmd
}

// Update satisfies tea.Model.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if dark, ok := colorSchemeReport(msg); ok {
		m.followScheme(dark)
		return m, nil
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.resize(msg.Width, msg.Height)
		return m, nil
	case loadedMsg:
		return m, m.applyLoaded(msg)
	case contextMsg:
		m.setContext(msg)
		return m, nil
	case walkthroughMsg:
		m.busy = ""
		m.showWalkthrough(msg.Walkthrough)
		return m, nil
	case postedMsg:
		m.busy = ""
		m.status = msg.note
		return m, nil
	case errMsg:
		m.busy = ""
		m.err = msg.err
		return m, nil
	case revertMsg:
		m.restore(msg.before)
		if msg.missed != nil {
			msg.missed()
		}
		m.busy = ""
		m.err = msg.err
		return m, nil
	case jumpMsg:
		return m, m.applyJump(msg)
	case tickMsg:
		if !m.follow {
			return m, nil
		}
		return m, tea.Batch(m.pollCmd(), m.tickCmd())
	case tea.MouseMsg:
		return m, m.mouse(msg)
	case tea.KeyMsg:
		return m, m.key(msg)
	}
	seq, ok := rawBytes(msg)
	if !ok {
		return m, nil
	}
	if key, named := unnamedKey(seq); named {
		return m, m.key(key)
	}
	switch letter, shift := cmdLetter(seq); {
	case letter == 'p':
		return m, m.cmdFind()
	case letter == 'z' && !shift:
		return m, m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'z'}})
	case letter == 'z' && shift:
		return m, m.key(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'Z'}})
	}
	return m, nil
}

// rawBytes is what a press bubbletea could not name carries: the bytes the
// terminal sent for it.
//
// These arrive as bubbletea's own unexported message, so there is no type to
// compare against — only the shape of what it holds, which is what this reads.
func rawBytes(msg tea.Msg) (string, bool) {
	v := reflect.ValueOf(msg)
	if v.Kind() != reflect.Slice || v.Type().Elem().Kind() != reflect.Uint8 {
		return "", false
	}
	return string(v.Bytes()), true
}

// cmdFind opens the file search, which is what cmd+p does and nothing else
// does. There is no key of bubbletea's to turn the press into — no other key
// peel binds means go to a file — so it is routed by hand from the bytes, and
// says nothing while a comment, a question or the search itself is on screen.
func (m *Model) cmdFind() tea.Cmd {
	if m.mode == modeBrowse {
		m.openFind()
	}
	return nil
}

// shiftEnterSeqs are what a terminal sends for shift+enter when it can say
// which modifier was held: the CSI u form kitty and the terminals that followed
// it use, and the older modifyOtherKeys form — which is what Ghostty sends by
// default.
//
// bubbletea has no key of its own for either. It reads the sequence, finds
// nothing to call it, and hands the raw bytes on, so shift+enter arrives as a
// press with no name and is dropped.
var shiftEnterSeqs = []string{"\x1b[13;2u", "\x1b[27;2;13~"}

// modifiedArrowRe matches an arrow press a terminal has named a modifier for:
// `ESC [ 1 ; <modifiers> <A|B>`, with the event type kitty appends when it is
// asked to report one. The modifier is a bitmask offset by one — shift 1, alt 2,
// ctrl 4 — so `1;9A` is cmd+↑ and `1;10A` is cmd+shift+↑.
//
// bubbletea names the combinations of shift, alt and ctrl itself; what is left
// for this to read is the ones with cmd in them.
var modifiedArrowRe = regexp.MustCompile(`^\x1b\[1;(\d+)(?::\d+)?([AB])$`)

// cmdKeyRe matches a letter press a terminal has named a modifier for, in the
// two forms terminals write one: kitty's `ESC [ <letter> ; <modifiers> u`, with
// the event type it appends when it is asked to report one, and the older
// modifyOtherKeys `ESC [ 27 ; <modifiers> ; <letter> ~` — the same two forms
// shiftEnterSeqs is written out for. The letter is its code point, so `112` is
// `p`, and the shifted key a terminal asked to report alternates puts after it
// is read and thrown away: the modifier mask already says shift was held.
//
// bubbletea names no press in either form, so what reaches peel is the bytes.
var cmdKeyRe = regexp.MustCompile(`^\x1b\[(?:(\d+)(?::\d+)*;(\d+)(?::\d+)?u|27;(\d+);(\d+)~)$`)

// cmdBits are the places cmd can take in that mask. Terminals disagree on which
// it is — kitty's protocol calls the key super and gives it bit 8, xterm's older
// encoding has no super and gives bit 8 to meta, which is what a terminal
// configured to send cmd as meta then uses — so both are read as cmd. Neither is
// a key peel binds otherwise.
//
// Which other modifiers are held alongside does not matter: cmd and an arrow is
// the press being read, and a terminal reporting cmd+shift+↓ means the same
// thing by it.
const cmdBits = 8 | 32

// shiftBit is shift's place in that same mask, which is what tells cmd+z from
// cmd+shift+z: the letter reported is the same for both.
const shiftBit = 1

// unnamedKey turns a press bubbletea could not name into one peel already
// handles, and reports whether it was one.
//
//   - shift+enter becomes the alt+enter the editor writes a new line on. A
//     terminal that says nothing about the shift key sends a bare carriage
//     return instead, and no program can tell that press from enter.
//   - cmd+↑ and cmd+↓ become home and end, the first and last row. Whether they
//     arrive at all is the terminal's to decide: several keep cmd to themselves
//     for scrollback, and there is nothing an application can do about that.
func unnamedKey(seq string) (tea.KeyMsg, bool) {
	if slices.Contains(shiftEnterSeqs, seq) {
		return tea.KeyMsg{Type: tea.KeyEnter, Alt: true}, true
	}
	if match := modifiedArrowRe.FindStringSubmatch(seq); match != nil {
		mods, err := strconv.Atoi(match[1])
		if err != nil || (mods-1)&cmdBits == 0 {
			return tea.KeyMsg{}, false
		}
		if match[2] == "A" {
			return tea.KeyMsg{Type: tea.KeyHome}, true
		}
		return tea.KeyMsg{Type: tea.KeyEnd}, true
	}
	return tea.KeyMsg{}, false
}

// cmdLetter is the letter a terminal has reported cmd being held on, and
// whether shift was held with it. The letter is zero for a sequence that is not
// one — including a letter reported for some other modifier, which is a press
// meant for something else.
//
// A terminal reports the unshifted letter and says shift in the mask, so cmd+z
// and cmd+shift+z are the same letter and only the bit tells them apart.
func cmdLetter(seq string) (rune, bool) {
	match := cmdKeyRe.FindStringSubmatch(seq)
	if match == nil {
		return 0, false
	}
	// The two forms write the letter and the modifiers in opposite orders.
	code, mods := match[1], match[2]
	if code == "" {
		code, mods = match[4], match[3]
	}
	held, err := strconv.Atoi(mods)
	if err != nil || (held-1)&cmdBits == 0 {
		return 0, false
	}
	letter, err := strconv.Atoi(code)
	if err != nil {
		return 0, false
	}
	return rune(letter), (held-1)&shiftBit != 0
}

// wheelLines is how far one notch of the wheel scrolls.
const wheelLines = 3

// wheelColumns is how far one notch of a horizontal wheel slides the code.
// Shorter than a key press, since a terminal reports a trackpad swipe as a
// stream of notches rather than as one.
const wheelColumns = 4

// mouse routes a wheel notch to whatever it should move.
func (m *Model) mouse(msg tea.MouseMsg) tea.Cmd {
	// Reaching for the mouse is doing something else, the way any other key is:
	// a wheel notch drags the cursor off the run it was marking.
	if m.mode == modeBrowse {
		m.sel = nil
	}
	if cmd, swept := m.dragMouse(msg); swept {
		return cmd
	}
	m.drag = nil
	if m.mode != modeBrowse {
		return nil
	}

	switch msg.Button {
	case tea.MouseButtonWheelDown:
		m.wheel(msg, wheelLines)
	case tea.MouseButtonWheelUp:
		m.wheel(msg, -wheelLines)
	case tea.MouseButtonWheelLeft:
		m.scrollCode(-wheelColumns)
	case tea.MouseButtonWheelRight:
		m.scrollCode(wheelColumns)
	}
	return nil
}

// wheel sends a vertical notch to whichever pane the pointer is over, so the
// file list and the diff scroll separately.
//
// A horizontal notch skips this and always reaches the diff: the file pane
// shortens paths from the left already and has nothing to slide.
func (m *Model) wheel(msg tea.MouseMsg, delta int) {
	if pane := m.filePaneWidth(); pane > 0 && msg.X < pane {
		m.scrollFiles(delta)
		return
	}
	m.scrollDiff(delta)
}

// key routes a press to whichever screen has the keyboard.
func (m *Model) key(msg tea.KeyMsg) tea.Cmd {
	m.drag = nil
	switch m.mode {
	case modeHelp:
		return m.helpKey(msg)
	case modeComment:
		return m.commentKey(msg)
	case modeConfirm:
		return m.confirmKey(msg)
	case modeFind:
		return m.findKey(msg)
	case modeReview:
		return m.reviewKey(msg)
	case modeReviewEvent:
		return m.reviewEventKey(msg)
	default:
		return m.browseKey(msg)
	}
}

// leapLines is how far the brackets move the cursor when nothing on the way
// stops them sooner: far enough to cross a hunk in one press, short enough to
// keep the row it lands on in sight of the one it left.
const leapLines = 10

func (m *Model) browseKey(msg tea.KeyMsg) tea.Cmd {
	m.status, m.err = "", nil

	key := msg.String()
	// Marked lines are held, not entered: anything that is not extending the run
	// or writing the note it was marked for lets it go.
	if !keepsSelection(key) {
		m.sel = nil
	}

	switch key {
	case "q", "ctrl+c":
		return m.quit()
	case "?":
		m.mode, m.helpTop = modeHelp, 0
	case "j":
		m.moveTo(m.doc.NextMark(m.cursor))
	case "k":
		m.moveTo(m.doc.PrevMark(m.cursor))
	case "down":
		m.moveTo(m.doc.NextStop(m.cursor))
	case "up":
		m.moveTo(m.doc.PrevStop(m.cursor))
	case "]":
		m.moveTo(m.doc.Leap(m.cursor, leapLines))
	case "[":
		m.moveTo(m.doc.Leap(m.cursor, -leapLines))
	case "shift+down":
		m.mark(1)
	case "shift+up":
		m.mark(-1)
	case "alt+down":
		if !m.moveWalkthroughStep(1) {
			m.showFile(m.doc.NextFile(m.cursor))
		}
	case "alt+up":
		if !m.moveWalkthroughStep(-1) {
			m.showFile(m.doc.PrevFile(m.cursor))
		}
	case "enter":
		m.goToWalkthroughLine()
	case "}":
		m.scrollFiles(1)
	case "{":
		m.scrollFiles(-1)
	case "l", "right":
		m.scrollCode(codeStep)
	case "h", "left":
		m.scrollCode(-codeStep)
	case "0":
		m.scrollCode(-m.xoff)
	case "$":
		m.scrollCode(m.maxCodeOffset())
	case "b":
		m.toggleFilePane()
	case "g", "home":
		m.moveTo(m.doc.FirstStop())
	case "G", "end":
		m.moveTo(m.doc.LastStop())
	case "ctrl+d", "pgdown":
		m.moveTo(m.doc.Nearest(m.cursor + m.bodyHeight()/2))
	case "ctrl+u", "pgup":
		m.moveTo(m.doc.Nearest(m.cursor - m.bodyHeight()/2))
	case " ":
		m.toggleCollapse()
	case "s":
		return m.stage()
	case "S":
		m.switchStageMode()
	case "u":
		return m.unstageAt()
	case "o":
		return m.openAt()
	case "a":
		return m.stageEverything()
	case "U":
		return m.unstageEverything()
	case "c":
		m.openComment()
	case "e":
		m.editComment()
	case "x":
		return m.toggleResolved()
	case "D":
		return m.deleteComment()
	case "C":
		return m.copyComments()
	case "A":
		m.toggleOthers()
	case "X":
		m.askClearOthers()
	case "P":
		m.openReview()
	case `\`:
		m.setLayout(m.layout.Toggle())
	case "w":
		return m.toggleWalkthrough()
	case "W":
		return m.walkCmd(true)
	case "z":
		return m.undoLast()
	case "Z":
		return m.redoLast()
	case "r":
		return m.reload("reloaded")
	case "f":
		return m.toggleFollow()
	}
	return nil
}

// selection is a run of lines marked to write one note about: a hunk, and the
// two ends of the run inside it.
//
// The ends are positions in the hunk's body rather than row numbers, so the run
// survives the document being laid out again — which is what opening the comment
// editor inside it does. anchor is the line shift was first held on and stays
// put; head is the cursor, so reversing the arrow gives lines back instead of
// starting a second run.
type selection struct {
	hunk         git.HunkID
	anchor, head int
}

func (s selection) lo() int { return min(s.anchor, s.head) }
func (s selection) hi() int { return max(s.anchor, s.head) }

// keepsSelection reports the keys a marked run survives: the ones that extend
// it, and the ones that write the note it was marked for.
//
// Everything else is the reviewer doing something else, and a run still marked
// behind them is a note about to land on lines they had stopped looking at. So
// the run is not something to dismiss — it is let go of by carrying on.
func keepsSelection(key string) bool {
	switch key {
	case "shift+down", "shift+up", "c", "C":
		return true
	}
	return false
}

// mark takes one more line of the diff into the run, or gives one back when the
// arrow reverses.
//
// The run starts on the line under the cursor and grows with the cursor's own
// movement, so what is marked is what has been moved over. It stops at the ends
// of the hunk: a note's two numbers are only a range if the file holds every
// line between them, and between one hunk and the next they number code that is
// not on screen.
func (m *Model) mark(delta int) {
	hunk, at, ok := m.lineRowAt(m.cursor)
	if !ok {
		m.status = "move to a line of the diff to mark lines to comment on"
		return
	}
	if m.sel == nil || m.sel.hunk != m.doc.Hunks[hunk].ID {
		m.sel = &selection{hunk: m.doc.Hunks[hunk].ID, anchor: at, head: at}
	}

	rows := m.doc.LineRows(hunk)
	next := m.sel.head + delta
	if next < 0 || next >= len(rows) {
		m.status = "the run stops at the end of the hunk"
		return
	}
	m.sel.head = next
	m.moveTo(rows[next])
	m.status = plural(m.sel.hi()-m.sel.lo()+1, "line") + " marked — c writes one note on them"
}

// lineRowAt resolves a row to the hunk it is a body line of, and how far down
// that body it sits.
func (m *Model) lineRowAt(row int) (hunk, at int, ok bool) {
	if row < 0 || row >= m.doc.Len() {
		return 0, 0, false
	}
	r := m.doc.Rows[row]
	if r.Kind != RowLine {
		return 0, 0, false
	}
	for i, body := range m.doc.LineRows(r.Hunk) {
		if body == row {
			return r.Hunk, i, true
		}
	}
	return 0, 0, false
}

// selectedRows is the span of rows the marked run covers, and false when
// nothing is marked or the hunk it was marked in has left the document.
func (m *Model) selectedRows() (lo, hi int, ok bool) {
	if m.sel == nil {
		return 0, 0, false
	}
	rows := m.doc.LineRows(m.findHunk(m.sel.hunk))
	if m.sel.hi() >= len(rows) {
		return 0, 0, false
	}
	return rows[m.sel.lo()], rows[m.sel.hi()], true
}

// confirm is a question the footer is putting to the reviewer, and what to do
// if they say yes.
type confirm struct {
	question string
	yes      func() tea.Cmd
}

// confirmKey answers the question in the footer. Only `y` is a yes, so a key
// pressed out of habit while it is up cancels rather than deletes.
func (m *Model) confirmKey(msg tea.KeyMsg) tea.Cmd {
	if msg.String() == "ctrl+c" {
		return m.quit()
	}
	ask := m.ask
	m.mode, m.ask = modeBrowse, nil
	if ask == nil || msg.String() != "y" {
		m.status = "cancelled"
		return nil
	}
	return ask.yes()
}

func (m *Model) commentKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "esc":
		editing := m.editing != ""
		m.closeComment()
		m.status = "comment cancelled"
		if editing {
			m.status = "edit cancelled — the comment is as it was"
		}
		return nil
	case "enter":
		return m.submitComment()
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.fitDraft()
	return cmd
}

// fitDraft sizes the editor to what has been written, so the diff parts by
// exactly as much as the comment needs and closes back up as lines are deleted.
func (m *Model) fitDraft() {
	want := m.draftHeight()
	if want == m.input.Height() {
		return
	}
	m.input.SetHeight(want)
	m.relayout()
	m.revealDraft()
}

// draftHeight is the room what is written needs, within what the editor is
// allowed to take from the diff.
func (m *Model) draftHeight() int {
	return min(max(m.input.LineCount(), draftMinHeight), draftMaxHeight)
}

// groups is the walkthrough the document is laid out under. It stays empty until
// a narrative has been fetched and the reviewer has it on, and an empty grouping
// is what leaves the diff in git's order with nothing between the files.
func (m *Model) groups() Groups {
	if !m.walkOn || !m.walkLoaded {
		return Groups{}
	}
	return Groups{Steps: m.walkSteps, Folded: m.walkFolded, Viewed: m.walkViewed, ID: m.walkID, Width: m.walkWidth()}
}

// walkWidth is the room a step's explanation is wrapped to, leaving the indent
// the renderer puts in front of it.
func (m *Model) walkWidth() int { return max(m.diffWidth()-stepIndent-1, 20) }

func walkthroughID(w store.Walkthrough) string {
	return store.Fingerprint(w.Fingerprint + "\x00" + w.Markdown())
}

func (m *Model) showWalkthrough(walkthrough store.Walkthrough) {
	if !m.walkLoaded {
		viewed, err := m.backend.WalkthroughViews().Load()
		if err != nil {
			m.err = err
			return
		}
		m.walkViewed = make(map[string]bool, len(viewed))
		for _, key := range viewed {
			m.walkViewed[key] = true
		}
	}
	m.walkID = walkthroughID(walkthrough)
	m.walkSteps = walkthrough.Steps()
	m.walkWritten = len(walkthrough.Written) > 0
	if m.walkWritten {
		m.authoredWalkID = m.walkID
	}
	m.walkIndex = 0
	m.walkLoaded = true
	m.walkOn = true
	m.walkFolded = map[int]bool{}
	for i := 0; i <= len(m.walkSteps); i++ {
		if m.walkViewed[stepViewKey(m.walkID, i)] {
			m.walkFolded[i] = true
		}
	}
	m.walkCode, m.walkStale = codeFingerprintOf(m.session), false
	m.relayout()
	if m.walkWritten {
		m.showFile(m.doc.Steps[0].Row)
	}
	if len(m.walkSteps) == 0 {
		m.status = "the walkthrough came back empty"
	}
}

func (m *Model) moveWalkthroughStep(delta int) bool {
	if !m.walkOn || !m.walkWritten {
		return false
	}
	if step := m.doc.StepAt(m.cursor); step >= 0 {
		m.walkIndex = step
	}
	m.walkIndex = max(0, min(m.walkIndex+delta, len(m.walkSteps)-1))
	m.showFile(m.doc.Steps[m.walkIndex].Row)
	return true
}

func (m *Model) goToWalkthroughLine() {
	index := m.doc.StepAt(m.cursor)
	if index < 0 || index >= len(m.walkSteps) || !m.walkWritten {
		return
	}
	if m.walkStale {
		m.status = "the diff changed since this walkthrough was written"
		return
	}
	m.walkIndex = index
	step := m.walkSteps[index]
	m.goTo(step.Files[0], step.Line)
}

// toggleWalkthrough shows or hides the walkthrough's grouping, fetching the
// narrative the first time it is asked for.
func (m *Model) toggleWalkthrough() tea.Cmd {
	if m.walkOn {
		m.walkOn = false
		m.relayout()
		m.status = "walkthrough hidden"
		return nil
	}
	if !m.walkLoaded || m.walkWritten {
		return m.walkCmd(false)
	}
	m.walkOn = true
	m.relayout()
	return nil
}

// spot identifies what the cursor is on in a way that survives a rebuild, since
// rebuilding renumbers every row.
type spot struct {
	walkID string
	step   int
	path   string
	// comment is the ID of the comment the cursor is on, when it is on one.
	comment string
	// under and over are the notes drawn either side of comment, for the notes
	// that hang off no line and are stacked under their file. They are what the
	// cursor falls back to when comment has been deleted, since the row above
	// that stack is the end of a diff the note was never about.
	under, over string
	hunk        git.HunkID
	// line indexes into the hunk's lines, and is -1 when the cursor is not on
	// one. Hunk IDs carry the hunk header, so a hunk that kept its ID kept its
	// lines too and the index still names the same code.
	line int
	// side names the half of the file the cursor is heading, when it is on one
	// of the two headings rather than in the diff under them.
	side        store.Origin
	description bool
	run         string
	first       int
}

// spot records where the cursor is, so a rebuild can put it back.
//
// A comment records the line it hangs off as well as its own ID, since the
// rebuild that follows deleting or hiding one is the rebuild where the ID names
// nothing: the cursor belongs on the code the comment was about, not at the top
// of the file. A comment with no line to hang off records the notes stacked
// beside it instead, which is the same rule where there is no code to fall back
// to.
func (m *Model) spot() spot {
	at := spot{path: m.currentPath(), line: -1}
	row := m.cursor
	if step := m.doc.StepAt(row); step >= 0 {
		at.walkID, at.step = m.walkID, step
	}
	if c, ok := m.doc.CommentAt(row); ok {
		at.comment = c.ID
		// A note on the file as a whole, and one whose line is not in the diff,
		// are both drawn under their file rather than on a line — stacked one on
		// the next, with the end of the diff above them.
		// Losing one of those puts the cursor on its neighbour in the stack, not
		// on code the note was never about.
		if m.doc.Rows[row].Hunk < 0 {
			at.under, at.over = m.doc.StackedAround(row)
		}
		row = m.doc.AnchorOf(row)
	}
	if hidden := m.doc.HiddenAt(row); hidden >= 0 {
		ref := m.doc.HiddenRows[hidden]
		at.run, at.first = ref.RunID, ref.First
		if ref.Hunk >= 0 {
			at.hunk, at.line = m.doc.Hunks[ref.Hunk].ID, ref.First
		}
		return at
	}
	if side := m.doc.SideAt(row); side >= 0 {
		at.side = m.doc.Sides[side].Origin()
		return at
	}
	if m.doc.inDescription(row) {
		at.description, at.line = true, m.doc.Rows[row].Left
		return at
	}
	switch target := m.doc.TargetAt(row); target.Kind {
	case TargetHunk:
		at.hunk = m.doc.Hunks[target.Hunk].ID
	case TargetLine:
		if ref, index, ok := m.doc.LineAt(row); ok {
			at.hunk, at.line = ref.ID, index
		}
	}
	return at
}

// moveToSpot puts the cursor back on what spot named, falling back through the
// line, the hunk and then the file when the comment or the exact line has gone.
func (m *Model) moveToSpot(at spot) {
	if at.walkID != "" && at.walkID == m.walkID && at.step < len(m.doc.Steps) {
		m.moveTo(m.doc.Steps[at.step].Row)
		return
	}
	for _, id := range []string{at.comment, at.under, at.over} {
		if row := m.doc.RowOfComment(id); row >= 0 {
			m.moveTo(row)
			return
		}
	}
	if at.side != "" {
		if row := m.doc.RowOfSide(at.path, at.side); row >= 0 {
			m.moveTo(row)
			return
		}
	}
	if at.description {
		if row := m.doc.RowOfDescription(at.line); row >= 0 {
			m.moveTo(m.doc.Nearest(row))
			return
		}
	}
	hunk := m.findHunk(at.hunk)
	if at.run != "" {
		if row := m.doc.RowOfHidden(at.run, hunk, at.first); row >= 0 {
			m.moveTo(row)
			return
		}
	}
	if row := m.doc.RowOfLine(hunk, at.line); row >= 0 {
		m.moveTo(row)
		return
	}
	if row := m.doc.RowHiding(hunk, at.line); row >= 0 {
		m.moveTo(row)
		return
	}
	if row := m.doc.RowOfHunk(hunk); row >= 0 {
		m.moveTo(row)
		return
	}
	if row := m.doc.RowOfFile(m.fileIndex(at.path)); row >= 0 {
		m.moveTo(row)
		return
	}
	m.moveTo(m.doc.Nearest(min(m.cursor, max(m.doc.Len()-1, 0))))
}

// relayout rebuilds after something that renumbers every row — switching the
// hunk layout, grouping the files under a walkthrough, or opening the comment
// editor — and puts the cursor back on the code it was on rather than leaving it
// at the same row index.
func (m *Model) relayout() {
	at := m.spot()
	m.rebuild()
	m.moveToSpot(at)
}

// foldStep hides the explanation of the step at the cursor, so a walkthrough
// that has been read stops taking room from the diff it describes.
func (m *Model) foldStep(step int) string {
	what := "folding a walkthrough note"
	if m.walkFolded[step] {
		delete(m.walkFolded, step)
		what = "opening a walkthrough note"
	} else {
		m.walkFolded[step] = true
	}
	m.rebuild()
	if step < len(m.doc.Steps) {
		m.moveTo(m.doc.Steps[step].Row)
	}
	return what
}

// helpKey closes the help screen, or reads further down it — the list of keys
// is longer than a short terminal, and the same keys that move the diff move it.
func (m *Model) helpKey(msg tea.KeyMsg) tea.Cmd {
	switch msg.String() {
	case "ctrl+c":
		return m.quit()
	case "down", "j":
		m.scrollHelp(1)
	case "up", "k":
		m.scrollHelp(-1)
	case " ", "ctrl+d", "pgdown":
		m.scrollHelp(m.bodyHeight() / 2)
	case "ctrl+u", "pgup":
		m.scrollHelp(-m.bodyHeight() / 2)
	default:
		m.mode = modeBrowse
	}
	return nil
}

func (m *Model) scrollHelp(delta int) {
	m.helpTop = min(max(m.helpTop+delta, 0), m.helpBottom(m.helpLines()))
}

// quit leaves, once the changes already pressed have been written.
//
// A change is on screen the moment it is pressed, which makes quitting straight
// after one the natural thing to do — so the last writes are waited for rather
// than killed with the process. Waiting on the tail of the queue waits for all
// of them, since each write opens the gate for the next only once it is done.
func (m *Model) quit() tea.Cmd {
	m.quitting = true
	writing := m.writing
	if writing == nil || m.writes.Load() == 0 {
		return tea.Quit
	}
	return func() tea.Msg {
		<-writing
		return tea.Quit()
	}
}

// stage is `s`: it stages what the mode says, and the mode is the reviewer's.
//
// One key rather than two because it is one decision at whichever size the pass
// is being read in, and the size is the reviewer's to say — a review that reads
// whole files never wants the hunk under that finger, and a review that goes
// hunk by hunk never wants the file.
func (m *Model) stage() tea.Cmd {
	if step := m.doc.StepAt(m.cursor); step >= 0 {
		return m.markStep(step, true)
	}
	if m.stageMode == app.StageModeHunk {
		return m.stageHunkAt()
	}
	return m.stageAt()
}

// switchStageMode is `S`: it moves `s` between the file and the hunk.
//
// A pass is mostly one size, but not entirely: a diff read file by file still
// holds the file with one change finished and one not, and a diff read hunk by
// hunk still holds the file that is all one change. So the size is a switch on
// the keyboard rather than a setting to have got right beforehand, and what it
// switched to is said on the status line, since a mode nobody can see is a mode
// that stages the wrong thing.
func (m *Model) switchStageMode() {
	m.stageMode = m.stageMode.Other()
	// A press either side of a switch is two decisions about two things, so the
	// double press does not carry across it.
	m.staged = lastStage{}
	if m.stageMode == app.StageModeHunk {
		m.status = m.terms().hunkMode
		return
	}
	m.status = m.terms().fileMode
}

// stageAt stages the file the cursor is in.
//
// It acts on the whole file from anywhere inside it, so a hunk header or a diff
// line stages the file it belongs to rather than asking the cursor to be moved
// to the header first. The file folds away once it is staged and the cursor
// carries on to the next file with work still out of the index, since this one
// has been dealt with —
// `space` opens it again. Where the cursor goes is `peel.afterStage`, for the
// passes that read the diff in another order.
func (m *Model) stageAt() tea.Cmd {
	t := m.terms()
	file, ok := m.doc.FileTargetAt(m.cursor)
	if !ok {
		m.status = "nothing to " + t.stage + " here"
		return nil
	}
	path := file.Entry.Path
	if file.Orphan {
		m.status = path + " has no changes to " + t.stage + " — its notes outlived them"
		return nil
	}
	if file.Entry.State() == git.StateStaged {
		// Nothing to write, but `s` still means "done with this one" — a file
		// reopened with `space` folds again, and moves on, without a pointless git
		// call.
		view := m.viewport()
		was, wasStaged := m.collapsed[path], m.stagedFolds[path]
		m.status = path + " is already " + t.staged
		m.foldStaged(path)
		m.hist.add(drawn("folding "+path,
			fileFold(path, was, wasStaged, view),
			fileFold(path, m.collapsed[path], m.stagedFolds[path], m.viewport())))
		return nil
	}
	if !m.canStage() {
		return nil
	}
	before, view := file.Entry, m.viewport()
	folded := m.collapsed[path]
	hiddenLines := m.doc.hiddenInFile(m.doc.FileAt(m.cursor))
	show := func() {
		m.session = restaged(m.session, true, only(path))
		m.status = withHiddenLines(t.staged+" "+path, hiddenLines)
		m.foldStaged(path)
	}
	staged := m.stagedFolds[path]
	back := func(m *Model) {
		m.session = withEntry(m.session, before)
		fileFold(path, folded, staged, view)(m)
	}
	backend := m.backend
	return m.record(written(t.staged+" "+path, back, func(*Model) { show() }), show,
		indexWrite(backend, func(ctx context.Context) error {
			return backend.StageFile(ctx, path)
		}))
}

// stageHunkAt stages the one hunk the cursor is in and leaves the rest of the
// file out of the index.
//
// It is the same decision as the file mode at the size a diff is read in: a file
// often holds one change that is finished and one that is not, and the only
// other way to say so is to leave the whole file open and read it again later.
// What is staged moves into the file's index half, which opens folded, so the
// press leaves exactly the work still out of the index on screen, and the cursor
// carries on to the next hunk still out of it — the rule the file mode follows
// between files, inside one.
//
// Like every other change it is drawn on the keypress. What moving a hunk does to
// the two diffs is arithmetic rather than a question for git — the working tree's
// diff loses it and is renumbered under it, the index's gains it — so the screen
// goes where the write is about to take it and the read-back behind it confirms
// it. Where the hunk turns out not to be where the screen had it, nothing is
// drawn and the read-back is left to say what happened.
//
// Pressing the key twice, close together and in the same file, means the file:
// two decisions about hunks that fast are one decision about all of them, and it
// takes the whole file without leaving the mode the pass is in.
//
// A file whose work is one hunk is staged as the file, since that is what
// staging its only hunk comes to. It goes in through `git add` rather than
// through a patch, which is what a deletion, a mode change, an untracked path
// and a file with no newline at its end all need, and none of which the reviewer
// pressing `s` was making a claim about.
func (m *Model) stageHunkAt() tea.Cmd {
	t := m.terms()
	file, ok := m.doc.FileTargetAt(m.cursor)
	if !ok {
		m.status = "nothing to " + t.stage + " here"
		return nil
	}
	path := file.Entry.Path
	if ref, inside := m.doc.HunkTargetAt(m.cursor); inside && ref.Staged {
		m.status = "that hunk is " + t.in + " already"
		return nil
	}
	if file.Orphan {
		m.status = path + " has no changes to " + t.stage + " — its notes outlived them"
		return nil
	}
	if m.doubledOn(path) {
		// One double press is one decision. What follows it is a press of its own,
		// measured from nothing.
		m.staged = lastStage{}
		return m.stageAt()
	}
	if file.Entry.Untracked || onlyHunkInTheFile(file.Entry) || file.Hidden {
		return m.stageAt()
	}
	if !m.canStage() {
		return nil
	}
	id, ok := m.hunkToStage(file)
	if !ok {
		m.status = path + " has nothing " + t.out
		return nil
	}

	m.staged = lastStage{path: path, at: m.now()}
	before, view := file.Entry, m.viewport()
	hiddenLines := 0
	if at := m.findHunk(id); at >= 0 {
		hiddenLines = m.doc.Hunks[at].HiddenLines
	}
	show := func() {
		// There is always work left over: a file whose work was one hunk went in
		// as the file above, so what is being patched here had at least two.
		session, _, ok := restagedHunk(m.session, id)
		if ok {
			m.session = session
			m.carryOnInside(path)
		}
		m.status = withHiddenLines(t.staged+" one hunk of "+path, hiddenLines)
	}
	back := func(m *Model) {
		m.session = withEntry(m.session, before)
		m.rebuild()
		m.putViewport(view)
	}
	backend := m.backend
	return m.record(written(t.staged+" one hunk of "+path, back, func(*Model) { show() }), show,
		indexWrite(backend, func(ctx context.Context) error {
			return backend.StageHunk(ctx, id)
		}))
}

// onlyHunkInTheFile reports that what the file has out of the index is a single
// hunk, so the two modes would leave the same index.
//
// An untracked file is the same case read another way — it is all one addition,
// and the index has never heard of the path, so `git apply --cached` has nothing
// to apply against.
func onlyHunkInTheFile(e git.FileEntry) bool {
	return e.Unstaged != nil && len(e.Unstaged.Hunks) == 1
}

// hunkToStage is the hunk the key acts on: the one the cursor is in, or the
// first of the file's still out of the index when the cursor is not in one.
//
// The cursor arrives on a file's header without being put there — finishing the
// file above leaves it exactly there — so a key that only worked from inside a
// hunk would stop the pass at every file, one press short of the change it was
// about to make. From the header it takes the change at the top of what is left,
// which is the one the reviewer is reading.
func (m *Model) hunkToStage(file FileRef) (git.HunkID, bool) {
	if ref, ok := m.doc.HunkTargetAt(m.cursor); ok {
		return ref.ID, true
	}
	work := file.Entry.Unstaged
	if work == nil || len(work.Hunks) == 0 {
		return git.HunkID{}, false
	}
	return work.ID(work.Hunks[0]), true
}

// doubledOn reports that this press of `s` follows one close enough behind it, in
// the same file, to be a decision about the file rather than a second one about a
// hunk.
//
// The file is what it takes, not the file plus a guess about which hunks: `s`
// then `s` leaves the same index as `s` in the other mode, without the pass
// having to leave the mode it is in. It is the same file or nothing — the cursor
// moves on by itself once a file is finished, and a press that lands in the next
// file is a new decision about a file nobody has read yet.
func (m *Model) doubledOn(path string) bool {
	return m.staged.path == path && m.now().Sub(m.staged.at) < doubleWindow
}

// carryOnInside puts the cursor on the next hunk of a file still out of the
// index, once the one it was on has gone into it.
//
// Forwards first, since the pass runs down the diff and what is behind the cursor
// was left behind on purpose; backwards only when the hunk staged was the last
// one, so the cursor lands on work rather than on the header of a file that still
// has some. A file with nothing left open to it is not this function's case —
// that file is finished, and it folds.
func (m *Model) carryOnInside(path string) {
	at := m.spot()
	m.rebuild()

	file := m.fileIndex(path)
	if file >= 0 {
		var back int = -1
		for _, hunk := range m.doc.Files[file].Hunks {
			if m.doc.Hunks[hunk].Staged {
				continue
			}
			row := m.doc.firstChangeRow(hunk)
			if row < 0 {
				continue
			}
			if row >= m.cursor {
				m.moveTo(row)
				return
			}
			back = row
		}
		if back >= 0 {
			m.moveTo(back)
			return
		}
	}
	m.moveToSpot(at)
}

// unstageAt takes the file the cursor is in back out of the index, and opens it
// again — it is back to being something to review.
func (m *Model) unstageAt() tea.Cmd {
	if step := m.doc.StepAt(m.cursor); step >= 0 {
		return m.markStep(step, false)
	}
	t := m.terms()
	file, ok := m.doc.FileTargetAt(m.cursor)
	if !ok {
		m.status = "nothing to " + t.unstage + " here"
		return nil
	}
	path := file.Entry.Path
	if file.Entry.Staged == nil {
		m.status = path + " has nothing " + t.staged
		return nil
	}
	if !m.canStage() {
		return nil
	}
	before, view := file.Entry, m.viewport()
	folded := m.collapsed[path]
	show := func() {
		m.session = restaged(m.session, false, only(path))
		m.setCollapsed(unfold(path))
		m.status = t.unstaged + " " + path
		m.relayout()
	}
	staged := m.stagedFolds[path]
	back := func(m *Model) {
		m.session = withEntry(m.session, before)
		fileFold(path, folded, staged, view)(m)
	}
	backend := m.backend
	return m.record(written(t.unstaged+" "+path, back, func(*Model) { show() }), show,
		indexWrite(backend, func(ctx context.Context) error {
			return backend.UnstageFile(ctx, path)
		}))
}

// stageEverything and unstageEverything are `a` and `U`: the whole tree in one
// press, leaving the screen a pass of single files would have left.
func (m *Model) stageEverything() tea.Cmd {
	if !m.canStage() {
		return nil
	}
	before, was, view := m.session, m.folds(), m.viewport()
	show := func() {
		m.session = restaged(m.session, true, every)
		folds := m.foldEvery(true)
		m.setCollapsed(folds)
		for path := range folds {
			m.stagedFolds[path] = true
		}
		m.status = m.terms().stagedAll
		m.relayout()
	}
	back := func(m *Model) {
		m.session = before
		m.putFolds(was)
		m.rebuild()
		m.putViewport(view)
	}
	backend := m.backend
	return m.record(written(m.terms().stagedAll, back, func(*Model) { show() }), show,
		indexWrite(backend, backend.StageAll))
}

func (m *Model) unstageEverything() tea.Cmd {
	if !m.canStage() {
		return nil
	}
	before, was, view := m.session, m.folds(), m.viewport()
	show := func() {
		m.session = restaged(m.session, false, every)
		m.setCollapsed(m.foldEvery(false))
		m.status = m.terms().unstagedAll
		m.relayout()
	}
	back := func(m *Model) {
		m.session = before
		m.putFolds(was)
		m.rebuild()
		m.putViewport(view)
	}
	backend := m.backend
	return m.record(written(m.terms().unstagedAll, back, func(*Model) { show() }), show,
		indexWrite(backend, backend.UnstageAll))
}

// canStage reports whether staging applies here, saying why on the spot when it
// does not. A read-only session is refused on the keypress rather than shown a
// change that would have to be taken back.
func (m *Model) canStage() bool {
	if err := m.session.NotStageable(); err != nil {
		m.err = err
		return false
	}
	return true
}

// openAt hands the file the cursor is in to the desktop, for the times the diff
// is not enough and the whole file has to be read — or edited — outside peel.
//
// Nothing about the diff changes, so there is nothing to reload and nothing to
// queue: the open is reported as done straight away, and only comes back if the
// desktop had nothing to open it with.
func (m *Model) openAt() tea.Cmd {
	file, ok := m.doc.FileTargetAt(m.cursor)
	if !ok {
		m.status = "nothing to open here"
		return nil
	}
	path := file.Entry.Path
	before := m.snapshot()
	m.status = "opened " + path
	backend, ctx := m.backend, m.ctx
	return func() tea.Msg {
		if err := backend.OpenFile(ctx, path); err != nil {
			return revertMsg{err: err, before: before}
		}
		return nil
	}
}

// fold and unfold name the two one-file collapse changes staging makes.
func fold(path string) map[string]bool   { return map[string]bool{path: true} }
func unfold(path string) map[string]bool { return map[string]bool{path: false} }

// setCollapsed folds the named files away, or opens the ones marked false. It is
// the only place folds change, so it is also where they are written down.
func (m *Model) setCollapsed(collapse map[string]bool) {
	changed := false
	for path, hide := range collapse {
		if m.collapsed[path] == hide {
			continue
		}
		if hide {
			m.collapsed[path] = true
		} else {
			delete(m.collapsed, path)
			// An open file is not folded for any reason, staging included.
			delete(m.stagedFolds, path)
		}
		changed = true
	}
	// Every reload comes through here, most of them with nothing to change —
	// follow mode would otherwise write the same folds every few seconds.
	if changed {
		m.saveFolds()
	}
}

// saveFolds records what is folded away for the next time this review is opened.
//
// A fold that fails to persist is worth saying but not worth undoing: the file
// is still folded on screen, and the reviewer's place in the pass is intact for
// as long as peel is running.
func (m *Model) saveFolds() {
	paths := make([]string, 0, len(m.collapsed))
	for path := range m.collapsed {
		// Only what is in the diff now: a file whose change has been committed
		// away is done with, and the next change to it is a new thing to read,
		// not something to hide.
		if _, ok := m.session.Entry(path); ok {
			paths = append(paths, path)
		}
	}
	if err := m.backend.SetFolded(paths); err != nil {
		m.err = err
	}
}

// foldNow folds a file away immediately, without waiting on git, and carries
// the pass on under the rule the key that folded it goes by.
func (m *Model) foldNow(path string, move app.Move) {
	header := m.doc.RowOfFile(m.fileIndex(path))
	startOffScreen := header >= 0 && header < m.top
	m.setCollapsed(fold(path))
	m.rebuild()
	if row := m.doc.RowOfFile(m.fileIndex(path)); startOffScreen && row >= 0 {
		m.top = row
		m.clampTop()
	}
	m.advanceFrom(path, move)
}

// foldStaged folds a file away because it has just been staged, and records
// that that is why.
//
// The distinction is what a change arriving in the file later turns on: staging
// says "this file is dealt with" about the changes that went into the index, and
// nothing about the ones that turn up afterwards — so those open the file again.
// A file put away by hand was put away deliberately and stays that way.
func (m *Model) foldStaged(path string) {
	m.stagedFolds[path] = true
	m.foldNow(path, m.moves.AfterStage)
}

// reopenStagedChanged opens the files that were folded away by staging and have
// since picked up working-tree changes, and returns them.
//
// What arrived is unreviewed, and it arrived in a file whose header says `✓` —
// the one place a change can hide from a pass through the diff. Its index half
// stays folded, so what the file opens on is exactly what is new.
func (m *Model) reopenStagedChanged() []string {
	var opened []string
	for path := range m.stagedFolds {
		entry, ok := m.session.Entry(path)
		if !ok {
			// The change was committed away. What is left is not a fold of this
			// review's, and the next change to that file is a new thing to read.
			delete(m.stagedFolds, path)
			continue
		}
		if entry.Unstaged == nil || !m.collapsed[path] {
			continue
		}
		opened = append(opened, path)
	}
	sort.Strings(opened)
	for _, path := range opened {
		m.setCollapsed(unfold(path))
	}
	return opened
}

// advanceFrom moves the cursor on to the next file the pass carries on with
// once path has been dealt with. It stays on path when there is no such file,
// since a file that has just been folded is a better place to be than an
// arbitrary one — and when the setting says the cursor was never to move.
func (m *Model) advanceFrom(path string, move app.Move) {
	if move != app.MoveStay {
		if next := m.nextToReview(path, move); next >= 0 {
			m.revealFile(m.doc.topOf(m.doc.RowOfFile(next)))
			return
		}
	}
	m.restoreCursor(path)
}

// nextToReview finds the first file below path the pass stops on, or -1 when
// there is none, including when path itself has gone.
//
// What is above path does not come into it — the pass runs down the diff, and a
// file left behind the cursor was left that way on purpose.
func (m *Model) nextToReview(path string, move app.Move) int {
	file := m.fileIndex(path)
	if file < 0 {
		return -1
	}
	for i := file + 1; i < len(m.doc.Files); i++ {
		if m.stopsOn(m.doc.Files[i], move) {
			return i
		}
	}
	return -1
}

// stopsOn reports whether a pass moving on lands on this file.
//
// Under `next-unstaged` the index is what says a file is done: everything of it
// is in there, so there is nothing left to decide about it, and whether it is
// folded is only where it happens to be on screen. A file folded away with work
// still out of the index is a stop — the fold was the reviewer's, and the work
// it hid is work nobody has staged.
//
// Under `next-open` the fold is what says it, whatever the index holds: a file
// staged outside peel has never been read here, so its diff is a stop like any
// other. A session with no index to stage into reads that way too, since there
// the fold is the only record of the pass there is.
func (m *Model) stopsOn(f FileRef, move app.Move) bool {
	if move == app.MoveUnstaged && m.session.Stageable {
		return f.Entry.State() != git.StateStaged
	}
	return !m.collapsed[f.Entry.Path]
}

// foldEvery collapses or opens every file on screen, for the whole-tree
// operations, so `a` leaves the same folded list one file at a time would.
func (m *Model) foldEvery(collapsed bool) map[string]bool {
	out := make(map[string]bool, len(m.doc.Files))
	for _, f := range m.doc.Files {
		out[f.Entry.Path] = collapsed
	}
	return out
}

// findHunk locates a hunk by ID after a rebuild, since rebuilding renumbers the
// document's hunk indexes.
func (m *Model) findHunk(id git.HunkID) int {
	for i, ref := range m.doc.Hunks {
		if ref.ID == id {
			return i
		}
	}
	return -1
}

// anchor is where a new comment will attach.
type anchor struct {
	path string
	line int
	side store.Side
	// origin is which of the two diffs line counts lines in. A part-staged file
	// has both on screen at once, and the same number names a different line in
	// each, so the note has to record which one it was written on.
	origin store.Origin
	hunk   string
	// end is the last line of the run the note is being written on, when it was
	// written on a run rather than on one line.
	end int
}

func (a anchor) location() string {
	if a.line <= 0 {
		return a.path
	}
	if a.end > a.line {
		return fmt.Sprintf("%s:%d-%d", a.path, a.line, a.end)
	}
	return fmt.Sprintf("%s:%d", a.path, a.line)
}

// rangeEnd is the far end of the run to store with the note, and zero when the
// note is about a single line — which is every note written without marking one.
func (a anchor) rangeEnd() int {
	if a.end > a.line {
		return a.end
	}
	return 0
}

// openComment opens the editor where the comment will land, rather than on a
// screen of its own: what is being commented on stays in front of the reviewer
// while they write about it.
func (m *Model) openComment() {
	if at := m.doc.HiddenAt(m.cursor); at >= 0 && m.doc.HiddenRows[at].Hunk >= 0 {
		m.status = "space opens these lines, then c comments on one of them"
		return
	}
	got, ok := m.anchorAt()
	if !ok {
		m.status = "nothing to comment on here"
		return
	}
	m.openEditor(got, "", "")
	m.status = "commenting on " + got.location()
}

// editComment opens the editor on the note at the cursor, holding what it says,
// so a note is corrected where it stands rather than deleted and written again.
//
// Only the reviewer's own. Anyone else's note is signed with their name, and
// rewriting one would put the reviewer's words behind that name — where `C` would
// then leave them out of the review it hands over, and `X` would clear them with
// everyone else's. What to do with someone else's note is answer it, resolve it
// or delete it.
func (m *Model) editComment() {
	c, ok := m.commentAtCursor("edit")
	if !ok {
		return
	}
	if c.Remote != "" {
		m.status = "that note came from " + c.Remote + " — x resolves it, D deletes it"
		return
	}
	if !c.Author.Mine(m.me) {
		m.status = "that note is " + string(c.Author) + "'s — x resolves it, D deletes it"
		return
	}
	m.openEditor(anchor{path: c.File, line: c.Line, end: c.EndLine, side: sideOr(c.Side),
		origin: c.Origin, hunk: c.Hunk}, c.ID, c.Body)
	m.status = "editing the comment on " + c.Location()
}

// openEditor puts the editor up at an anchor, holding the text it starts from:
// nothing for a new note, what the note says for one being rewritten.
func (m *Model) openEditor(at anchor, editing, body string) {
	m.pending, m.editing = at, editing
	m.mode = modeComment
	m.input.Reset()
	m.input.SetWidth(m.draftWidth())
	m.input.SetValue(body)
	m.input.SetHeight(m.draftHeight())
	m.input.Focus()

	m.relayout()
	m.revealDraft()
}

// closeComment puts the editor away, leaving the cursor on the code it was
// opened from — or, for an editor opened on a note that has stood in its place
// since, back on the note itself, which is where the cursor was when `e` was
// pressed.
func (m *Model) closeComment() {
	editing := m.editing
	m.input.Blur()
	m.mode = modeBrowse
	m.editing = ""
	// The run stays marked while the note about it is written, and is let go of
	// with the editor: it was marked to write that note, saved or not.
	m.sel = nil
	m.relayout()

	if editing == "" {
		return
	}
	if row := m.doc.RowOfComment(editing); row >= 0 {
		m.moveTo(row)
	}
}

// draft is the comment being written, or the zero draft when nothing is.
func (m *Model) draft() Draft {
	if m.mode != modeComment {
		return Draft{}
	}
	return Draft{anchor: m.pending, Editing: m.editing, Height: m.input.Height()}
}

// draftWidth is the room the editor has, leaving the indent that lines it up
// with the comment bar — and, where the note being written will hang under one
// half of a split row, leaving the other half alone.
func (m *Model) draftWidth() int {
	return max(noteHalf(m.layout, m.pending.line > 0, m.pending.side).editorRoom(m.diffWidth()), minDraftWidth)
}

// minDraftWidth keeps the editor usable in a pane too narrow to line it up with
// the comment it is being written as.
const minDraftWidth = 20

// revealDraft scrolls the editor into view without taking the cursor off the
// code the comment is about.
func (m *Model) revealDraft() {
	if m.doc.DraftRow < 0 {
		return
	}
	m.ensureVisible(m.doc.DraftRow + m.doc.Draft.Height - 1)
	m.ensureFileVisible()
}

// draftLines is the editor as the rows that show it, one line each.
func (m *Model) draftLines() []string {
	if m.doc.DraftRow < 0 {
		return nil
	}
	return strings.Split(m.input.View(), "\n")
}

// anchorAt resolves the cursor to a comment anchor: the run of lines marked to
// comment on, the line under the cursor, the first changed line of a hunk, an
// existing comment's own anchor, or the file as a whole.
//
// A line anchor does not care whether the line changed, so a note can be left on
// the untouched code a change breaks.
func (m *Model) anchorAt() (anchor, bool) {
	if got, ok := m.markedAnchor(); ok {
		return got, true
	}
	if c, ok := m.doc.CommentAt(m.cursor); ok {
		line, end := c.Line, c.EndLine
		if c.Outdated && c.NearestLine > 0 {
			line, end = c.NearestLine, 0
		}
		return anchor{path: c.File, line: line, end: end, side: sideOr(c.Side),
			origin: c.Origin, hunk: c.Hunk}, true
	}

	target := m.doc.TargetAt(m.cursor)
	switch target.Kind {
	case TargetLine:
		ref, index, ok := m.doc.LineAt(m.cursor)
		if !ok {
			return anchor{}, false
		}
		return lineAnchor(ref, ref.Hunk.Lines[index]), true
	case TargetHunk:
		ref := m.doc.Hunks[target.Hunk]
		if i, ok := headlineIndex(ref.Hunk); ok {
			return lineAnchor(ref, ref.Hunk.Lines[i]), true
		}
		return anchor{path: ref.Path, side: store.SideNew, origin: ref.Origin(), hunk: ref.ID.String()}, true
	case TargetFile:
		return anchor{path: target.Path, side: store.SideNew}, true
	default:
		return anchor{}, false
	}
}

// markedAnchor is where a note on the marked run attaches: the two ends of the
// run, counted on one side of the diff.
//
// A note is about one side — the code arriving or the code leaving, not both —
// and the side is the one the run reaches rather than the one it started on.
// Marking a removal and the lines that replaced it is reading a replacement, and
// what a note on a replacement is about is the code that arrived.
//
// The ends are then the first and last numbers the run has on that side, so a
// run passes over the lines the other side owns instead of being cut short by
// them.
//
// A run the reviewer has walked back to a single line is no run at all, and
// falls through to the plain line anchor the cursor already resolves to.
func (m *Model) markedAnchor() (anchor, bool) {
	lo, hi, ok := m.selectedRows()
	if !ok || lo >= hi {
		return anchor{}, false
	}
	ref, index, ok := m.doc.LineAt(lo)
	if !ok {
		return anchor{}, false
	}

	marked := m.markedLines(lo, hi)
	got := lineAnchor(ref, ref.Hunk.Lines[index])
	got.side = runSide(marked)

	got.line = 0
	for _, l := range marked {
		n := lineNumberOn(l, got.side)
		if n <= 0 {
			continue
		}
		if got.line == 0 || n < got.line {
			got.line = n
		}
		got.end = max(got.end, n)
	}
	return got, true
}

// markedLines is the diff's own lines under a run of rows, in the order they are
// read.
func (m *Model) markedLines(lo, hi int) []git.Line {
	var out []git.Line
	for row := lo; row <= hi; row++ {
		r := m.doc.Rows[row]
		if r.Kind != RowLine || r.Hunk < 0 || r.Hunk >= len(m.doc.Hunks) {
			continue
		}
		lines := m.doc.Hunks[r.Hunk].Hunk.Lines
		for _, i := range []int{r.Left, r.Right} {
			if i >= 0 && i < len(lines) {
				out = append(out, lines[i])
			}
		}
	}
	return out
}

// runSide is the side of the diff a run is counted on: the new one as soon as
// the run takes in a line that is arriving, the old one when all it holds of the
// change is code leaving, and the new one for a run of untouched code, whose
// numbers are the current file's.
func runSide(lines []git.Line) store.Side {
	side := store.SideNew
	for _, l := range lines {
		switch l.Kind {
		case git.LineAdded:
			return store.SideNew
		case git.LineRemoved:
			side = store.SideOld
		}
	}
	return side
}

// lineNumberOn is a line's number on one side of the diff, and zero where that
// side does not have the line at all.
func lineNumberOn(l git.Line, side store.Side) int {
	if side == store.SideOld {
		return l.OldLine
	}
	return l.NewLine
}

// headlineIndex picks the line a comment on a whole hunk should attach to. An
// addition is preferred over a removal because a review note is usually about
// the code that is arriving, not the code leaving.
func headlineIndex(h git.Hunk) (int, bool) {
	fallback := -1
	for i, l := range h.Lines {
		if l.Kind == git.LineAdded {
			return i, true
		}
		if l.Kind == git.LineRemoved && fallback < 0 {
			fallback = i
		}
	}
	return fallback, fallback >= 0
}

// lineAnchor anchors to whichever side of the diff the line exists on, so a
// comment on a deletion lands on the old file. The diff the line was read from
// is recorded with it: in a part-staged file the index and the working tree both
// have a line 12, and they are not the same line.
func lineAnchor(ref HunkRef, l git.Line) anchor {
	if l.Kind == git.LineRemoved {
		return anchor{path: ref.Path, line: l.OldLine, side: store.SideOld, origin: ref.Origin(), hunk: ref.ID.String()}
	}
	return anchor{path: ref.Path, line: l.NewLine, side: store.SideNew, origin: ref.Origin(), hunk: ref.ID.String()}
}

func sideOr(s store.Side) store.Side {
	if s.Valid() {
		return s
	}
	return store.SideNew
}

func (m *Model) submitComment() tea.Cmd {
	body := strings.TrimSpace(m.input.Value())
	got, editing := m.pending, m.editing
	m.closeComment()
	if editing != "" {
		return m.saveEdit(editing, body)
	}
	if body == "" {
		m.status = "empty comment discarded"
		return nil
	}

	comment := store.Comment{
		File:    got.path,
		Line:    got.line,
		EndLine: got.rangeEnd(),
		Side:    got.side,
		Origin:  got.origin,
		Body:    body,
		Hunk:    got.hunk,
		Author:  m.author(),
	}
	// The note takes its place in the diff on the keypress, under the code it was
	// written about, with the cursor left on that code: writing a note is not
	// progress through the diff.
	drafted := m.unsavedID()
	show := func() {
		shown := comment
		shown.ID = drafted
		shown.CreatedAt = time.Now()
		m.comments = withComment(m.comments, shown)
		m.status = "commented on " + got.location()
		m.relayout()
	}
	backend := m.backend
	e := written("commented on "+got.location(), nil, nil)
	e.back = func(m *Model) {
		m.comments = withoutComment(m.comments, drafted)
		if saved, ok := e.carried().(store.Comment); ok {
			m.comments = withoutComment(m.comments, saved.ID)
		}
		m.relayout()
	}
	e.forth = func(m *Model) {
		shown := comment
		shown.ID = drafted
		if saved, ok := e.carried().(store.Comment); ok {
			shown = saved
		}
		m.comments = withComment(m.comments, shown)
		m.relayout()
	}
	return m.record(e, show, func(ctx context.Context) (recorded, error) {
		saved, err := backend.AddComment(ctx, comment)
		if err != nil {
			return recorded{}, err
		}
		e.carry(saved)
		return recorded{
			undo: func(ctx context.Context) error { return backend.RemoveComment(ctx, saved.ID) },
			redo: func(ctx context.Context) error { _, err := backend.AddComment(ctx, saved); return err },
		}, nil
	})
}

// saveEdit stores what a note says now. Where it is anchored is untouched: the
// note is about the same code it always was, and the reviewer was correcting the
// words rather than pointing it somewhere else.
//
// Emptying the editor is not how a note is deleted. `D` is that key, and it
// says which note it is about to remove first, where an editor cleared with
// ctrl+u would take one away silently.
func (m *Model) saveEdit(id, body string) tea.Cmd {
	c, ok := commentByID(m.comments, id)
	if !ok {
		m.status = "that comment is gone"
		return nil
	}
	if body == "" {
		m.status = "an empty comment is not a way to delete one — D does that"
		return nil
	}
	if body == c.Body {
		m.status = "comment unchanged"
		return nil
	}
	was := c.Body
	show := func() {
		m.comments = withBody(m.comments, id, body)
		m.status = "edited the comment on " + c.Location()
		m.relayout()
	}
	back := func(m *Model) {
		m.comments = withBody(m.comments, id, was)
		m.relayout()
	}
	backend := m.backend
	return m.record(written("edited the comment on "+c.Location(), back, func(m *Model) {
		m.comments = withBody(m.comments, id, body)
		m.relayout()
	}), show, func(ctx context.Context) (recorded, error) {
		if err := backend.EditComment(id, body); err != nil {
			return recorded{}, err
		}
		return recorded{
			undo: rewrite(backend, id, body, was),
			redo: rewrite(backend, id, was, body),
		}, nil
	})
}

func (m *Model) toggleResolved() tea.Cmd {
	c, ok := m.commentAtCursor("resolve")
	if !ok {
		return nil
	}
	want := !c.Resolved
	done := "resolved " + c.Location()
	if !want {
		done = "reopened " + c.Location()
	}
	fold, hadFold := m.commentFolds[c.ID]
	show := func() {
		m.comments = withResolved(m.comments, c.ID, want)
		delete(m.commentFolds, c.ID)
		m.status = done
		m.relayout()
	}
	back := func(m *Model) {
		m.comments = withResolved(m.comments, c.ID, !want)
		if hadFold {
			m.commentFolds[c.ID] = fold
		} else {
			delete(m.commentFolds, c.ID)
		}
		m.relayout()
	}
	backend := m.backend
	return m.record(written(done, back, func(*Model) { show() }), show, func(ctx context.Context) (recorded, error) {
		if err := backend.SetResolved(c.ID, want); err != nil {
			return recorded{}, err
		}
		return recorded{
			undo: func(context.Context) error { return backend.SetResolved(c.ID, !want) },
			redo: func(context.Context) error { return backend.SetResolved(c.ID, want) },
		}, nil
	})
}

func (m *Model) deleteComment() tea.Cmd {
	c, ok := m.commentAtCursor("delete")
	if !ok {
		return nil
	}
	next := m.doc.NextInThread(m.cursor)
	show := func() {
		m.comments = withoutComment(m.comments, c.ID)
		m.status = "deleted comment on " + c.Location()
		m.relayout()
		if row := m.doc.RowOfComment(next); row >= 0 {
			m.moveTo(row)
		}
	}
	back := func(m *Model) {
		m.comments = withComment(m.comments, c)
		m.relayout()
	}
	backend := m.backend
	return m.record(written("deleted the comment on "+c.Location(), back, func(*Model) { show() }), show,
		func(ctx context.Context) (recorded, error) {
			stored, err := storedComments(backend, c.ID)
			if err != nil {
				return recorded{}, err
			}
			if err := backend.RemoveComment(ctx, c.ID); err != nil {
				return recorded{}, err
			}
			return recorded{
				undo: writeBack(backend, stored...),
				redo: func(ctx context.Context) error { return backend.RemoveComment(ctx, c.ID) },
			}, nil
		})
}

// copyComments puts the review on the clipboard as text to paste into an agent.
//
// An agent working in this repository reads the store instead, so what this is
// for is the one that cannot: a browser tab, or another machine. What it hands
// over is every thread the person still has an open note in, with everyone
// else's notes and the resolved ones in that thread alongside. A thread with no open
// note of the person's own stays behind.
//
// Nothing about the review changes, so there is nothing to queue: the copy is
// reported as done straight away, and only comes back if there was nothing on
// PATH to copy with.
func (m *Model) copyComments() tea.Cmd {
	threads, resolved := reviewThreads(m.comments, m.me)
	if len(threads) == 0 {
		switch {
		case resolved > 0:
			m.status = "every comment of your own is resolved — nothing to copy"
		case len(m.others(m.comments)) > 0:
			m.status = "no comments of your own to copy — the rest are left out"
		default:
			m.status = "no comments to copy"
		}
		return nil
	}

	text := commentHandoff(threads, m.doc.orphanPaths())
	before := m.snapshot()
	m.status = "copied " + plural(noteCount(threads), "comment")
	if resolved > 0 {
		m.status += " — " + plural(resolved, "resolved one") + " left out"
	}
	backend, ctx := m.backend, m.ctx
	return func() tea.Msg {
		if err := backend.Copy(ctx, text); err != nil {
			return revertMsg{err: err, before: before}
		}
		return nil
	}
}

// toggleOthers takes everyone else's notes out of the diff, or puts them
// back — for reading the code without a review that has already been read
// sitting in it. Nothing is written: `X` is the one that deletes.
func (m *Model) toggleOthers() {
	n := len(m.others(m.comments))
	if n == 0 && m.activeRuns() == 0 {
		m.status = "no comments by others"
		return
	}
	m.setOthersHidden(!m.othersHidden)
	m.relayout()
	m.status = m.reviewModeStatus(n)
}

// setOthersHidden takes everyone else's notes out of the diff or puts them
// back. It is the only place that changes, so it is also where the choice is
// written down for the next reading of this review.
//
// A choice that fails to persist is worth saying but not worth undoing, the way
// a fold is: the diff on screen is the one that was asked for either way.
func (m *Model) setOthersHidden(hidden bool) {
	if m.othersHidden == hidden {
		return
	}
	m.othersHidden = hidden
	if err := m.backend.SetOthersHidden(hidden); err != nil {
		m.err = err
	}
}

// askClearOthers puts the deletion to the reviewer before doing it. One
// comment deleted by mistake is a comment to write again; a whole review is
// not, so `X` asks and `D` does not.
func (m *Model) askClearOthers() {
	ids := savedIDs(m.others(m.comments))
	if len(ids) == 0 {
		m.status = "no comments by others to delete"
		return
	}
	m.mode = modeConfirm
	m.ask = &confirm{
		question: "delete " + plural(len(ids), "comment") + " by others?",
		yes:      func() tea.Cmd { return m.clearOthers(ids) },
	}
}

// clearOthers removes everyone else's notes, a store call each behind a
// single change on screen. Hiding them again would say nothing once they are
// gone, so the filter comes off with them.
func (m *Model) clearOthers(ids []string) tea.Cmd {
	backend := m.backend
	what := "deleted " + plural(len(ids), "comment") + " by others"
	gone := make([]store.Comment, 0, len(ids))
	for _, c := range m.comments {
		if slices.Contains(ids, c.ID) {
			gone = append(gone, c)
		}
	}
	hidden := m.othersHidden
	show := func() {
		m.comments = withoutComments(m.comments, ids)
		m.setOthersHidden(false)
		m.status = what
		m.relayout()
	}
	back := func(m *Model) {
		for _, c := range gone {
			m.comments = withComment(m.comments, c)
		}
		m.setOthersHidden(hidden)
		m.relayout()
	}
	return m.record(written(what, back, func(*Model) { show() }), show, func(ctx context.Context) (recorded, error) {
		stored, err := storedComments(backend, ids...)
		if err != nil {
			return recorded{}, err
		}
		for _, id := range ids {
			if err := backend.RemoveComment(ctx, id); err != nil {
				return recorded{}, err
			}
		}
		return recorded{
			undo: writeBack(backend, stored...),
			redo: func(ctx context.Context) error {
				for _, id := range ids {
					if err := backend.RemoveComment(ctx, id); err != nil {
						return err
					}
				}
				return nil
			},
		}, nil
	})
}

// others picks out the notes signed by anyone but the reviewer. A comment
// written here is the reviewer's own, so `A` and `X` never reach one.
func (m *Model) others(comments []store.Comment) []store.Comment {
	out := make([]store.Comment, 0, len(comments))
	for _, c := range comments {
		if !c.Author.Mine(m.me) {
			out = append(out, c)
		}
	}
	return out
}

// own picks out the reviewer's own notes — what is left on screen once
// `A` hides the rest.
func (m *Model) own(comments []store.Comment) []store.Comment {
	out := make([]store.Comment, 0, len(comments))
	for _, c := range comments {
		if c.Author.Mine(m.me) {
			out = append(out, c)
		}
	}
	return out
}

// visibleComments is the list the document is built from: all of them, until
// everyone else's are hidden.
func (m *Model) visibleComments() []store.Comment {
	if !m.othersHidden {
		return m.comments
	}
	return m.own(m.comments)
}

// savedIDs collects the ids of comments the store knows about, leaving out any
// drawn ahead of their own write — those have no id to remove yet.
func savedIDs(comments []store.Comment) []string {
	out := make([]string, 0, len(comments))
	for _, c := range comments {
		if !unsaved(c) {
			out = append(out, c.ID)
		}
	}
	return out
}

// commentAtCursor resolves the comment a key is about to act on.
//
// A comment written a moment ago is on screen before the store has it, and the
// store is what the keys address a comment through — so that one is left alone
// until its write lands, which is the next thing to happen either way.
func (m *Model) commentAtCursor(verb string) (store.Comment, bool) {
	c, ok := m.doc.CommentAt(m.cursor)
	if !ok {
		m.status = "move to a comment to " + verb + " it"
		return store.Comment{}, false
	}
	if unsaved(c) {
		m.status = "that comment is still being saved"
		return store.Comment{}, false
	}
	return c, true
}

// walkBusyNote is the banner shown while a provider writes a narrative. It
// doubles as the guard against a second keypress starting a second one, since
// generating is slow enough to be pressed again out of impatience.
const walkBusyNote = "generating walkthrough"

func (m *Model) walkCmd(regenerate bool) tea.Cmd {
	if m.busy == walkBusyNote {
		m.status = "already generating a walkthrough"
		return nil
	}
	m.busy = walkBusyNote
	backend, ctx := m.backend, m.ctx
	return func() tea.Msg {
		walkthrough, err := backend.Walkthrough(ctx, regenerate)
		if err != nil {
			return errMsg{err}
		}
		return walkthroughMsg{walkthrough}
	}
}

func (m *Model) reload(note string) tea.Cmd {
	m.busy = "reloading"
	backend, ctx := m.backend, m.ctx
	return func() tea.Msg { return loadWithWalkthrough(ctx, backend, note) }
}

// toggleFollow turns the re-read timer on or off.
func (m *Model) toggleFollow() tea.Cmd {
	m.follow = !m.follow
	if !m.follow {
		m.status = "following off"
		return nil
	}
	m.status = "following the repository every " + m.pollEvery.String()
	return m.tickCmd()
}

// tickCmd schedules the next follow check.
func (m *Model) tickCmd() tea.Cmd {
	return tea.Tick(m.pollEvery, func(time.Time) tea.Msg { return tickMsg{} })
}

// pollCmd re-reads in the background without the "reloading" banner, since a
// follow check that finds nothing should be invisible.
func (m *Model) pollCmd() tea.Cmd {
	if m.writes.Load() > 0 {
		return nil
	}
	backend, ctx := m.backend, m.ctx
	// Taken here, on the UI goroutine, before the read goes out: what the poll
	// comes back holding is only as new as the repository was when it started.
	drawn := m.drawn.Load()
	return func() tea.Msg {
		msg := loadWithWalkthrough(ctx, backend, "")
		loaded, ok := msg.(loadedMsg)
		if !ok {
			// A failed poll is dropped: it is usually a mid-write index lock,
			// and there is no point interrupting a review over it.
			return nil
		}
		loaded.poll, loaded.drawn = true, drawn
		return loaded
	}
}

func loadWithWalkthrough(ctx context.Context, backend Backend, note string) tea.Msg {
	msg := load(ctx, backend, note)
	loaded, ok := msg.(loadedMsg)
	if !ok {
		return msg
	}
	loaded.walkthrough, loaded.walkErr = backend.SavedWalkthrough(loaded.session)
	if loaded.walkthrough != nil {
		loaded.walkID = walkthroughID(*loaded.walkthrough)
	}
	return loaded
}

// load re-reads the session and its comments.
func load(ctx context.Context, backend Backend, note string) tea.Msg {
	session, err := backend.Reload(ctx)
	if err != nil {
		return errMsg{err}
	}
	comments, err := backend.Comments(ctx)
	if err != nil {
		return errMsg{err}
	}
	return loadedMsg{session: session, comments: comments, runs: loadHiddenRuns(ctx, backend), note: note}
}

type loadedMsg struct {
	walkthrough *store.Walkthrough
	walkID      string
	walkErr     error
	session     *app.Session
	comments    []store.Comment
	runs        []store.HiddenRun
	note        string
	// poll marks a load nobody asked for, which may be dropped.
	poll bool
	// drawn is the count of changes drawn when a poll's read went out, so a read
	// overtaken by a keypress can be told apart from one nothing happened during.
	drawn int32
	// reconcile marks the read-back behind a change already on screen. It
	// confirms what the reviewer is looking at rather than telling them
	// something, so it moves nothing and says nothing.
	reconcile bool
}

type walkthroughMsg struct{ store.Walkthrough }

// contextMsg carries the copies of the files the diff is measured against, for
// reading in the unchanged code it leaves out.
type contextMsg struct{ copies Copies }

type errMsg struct{ err error }

type tickMsg struct{}

// contextCmd reads those copies behind the screen.
//
// The session it reads is the one on screen now, passed along rather than read
// off the backend, so a reload landing meanwhile cannot swap the files out from
// under it.
//
// A read that fails says nothing. It costs the rows offering to open a run of
// hidden code and nothing else, and a banner over a review because a file could
// not be read a second time would be reporting on something nobody asked for.
func (m *Model) contextCmd() tea.Cmd {
	backend, ctx, session := m.backend, m.ctx, m.session
	return func() tea.Msg {
		copies, err := backend.Context(ctx, session)
		if err != nil {
			return nil
		}
		return contextMsg{copies: copies}
	}
}

// setContext draws the rows that offer to open what the diff left out, now that
// there is something to open them from.
//
// A read that turned nothing up hands back the copies the screen is drawn from
// already, so there is nothing to lay out again — which is every reload but the
// ones where a file the review is about actually changed.
func (m *Model) setContext(msg contextMsg) {
	m.context = msg.copies.Files
	if msg.copies.Fresh {
		m.relayout()
	}
}

// expansion is the code read in around the hunks, as the document takes it.
func (m *Model) expansion() Expansion {
	return Expansion{Files: m.context, Revealed: m.revealed}
}

// expandAt reads in a step's worth of the code the diff left out at the cursor.
//
// The cursor stays on the row it was pressed on, so holding `space` walks
// outwards from the hunk a step at a time. A run finished off has no row left to
// stand on, and the cursor lands on the code that arrived where it was.
func (m *Model) expandAt(at int) {
	ref := m.doc.Expands[at]
	shown := min(expandStep, ref.Hidden)
	m.revealed[ref.ExpandKey] += shown

	row := ref.Row
	m.rebuild()
	if back := m.doc.RowOfExpand(ref.ExpandKey, ref.Dir); back >= 0 {
		m.moveTo(back)
	} else {
		m.moveTo(m.doc.Nearest(min(row, max(m.doc.Len()-1, 0))))
	}
	m.status = "showing " + plural(shown, "line") + " more of " + ref.Path
}

// applyLoaded swaps in a freshly read session, leaving the reviewer on the line
// they were reading rather than jumping them back to the top.
//
// It hands back the read of the files behind it: the diff has moved on, so the
// copies the revealed code came out of have to be taken as moved on too, and a
// load nobody applied leaves them alone.
func (m *Model) applyLoaded(msg loadedMsg) tea.Cmd {
	if msg.reconcile && m.writes.Load() > 0 {
		// A change pressed while this was being read is on screen already: this
		// session was read before it, so applying it would take that change back
		// off. The write behind it brings its own read-back.
		return nil
	}
	newWalkthrough := msg.walkthrough != nil && msg.walkID != m.authoredWalkID && msg.walkID != m.walkID
	if msg.poll && !m.acceptPoll(msg, newWalkthrough) {
		return nil
	}
	at := m.spot()
	before := m.comments
	fingerprint := fingerprintOf(msg.session)
	treeMoved := fingerprint != m.fingerprint
	m.session = msg.session
	m.comments = msg.comments
	m.hiddenRuns = msg.runs
	if m.othersHidden && len(m.others(m.comments)) == 0 && m.activeRuns() == 0 {
		m.setOthersHidden(false)
	}
	// The copies the code around the hunks is read out of are left up while the
	// read that follows this load goes out. Taking them down first would take
	// every row offering to read more of every file with them — a whole
	// changeset blanked and redrawn because one file was staged — and put them
	// back a pass over the repository later. The copies that moved are the ones
	// that come back changed; the rest are the same bytes either way.
	if !msg.reconcile {
		m.busy = ""
		m.err = nil
		// A reload that lands under an open editor takes the keyboard back, so the
		// editor has to be put away with it rather than left focused and invisible.
		// A question waiting for an answer goes the same way: what it was about to
		// delete was read before the reload. So does a search: the files it was
		// listing are the ones this reload has just replaced. And so does a review
		// being written, since the notes it was about to carry have just been read
		// again.
		m.input.Blur()
		m.input.Placeholder = commentPlaceholder
		m.mode, m.ask, m.editing, m.find = modeBrowse, nil, "", finder{}
		m.posting = nil
	}
	// The narrative is kept: it is the notes the reviewer is reading, and
	// dropping it would reorder the diff underneath them every time they staged
	// a hunk. When the code itself moved on it is marked instead, since only the
	// reviewer knows whether waiting for a new one is worth it.
	m.walkStale = m.walkStale || (m.walkLoaded && codeFingerprintOf(msg.session) != m.walkCode)

	m.fingerprint = fingerprint
	// Not on a reconciling read-back: that is the reviewer's own stage coming
	// back from git, and a file folded a moment ago by pressing `s` is not a file
	// that has changed since it was staged.
	var reopened []string
	if !msg.reconcile {
		reopened = m.reopenStagedChanged()
	}
	m.rebuild()
	// A reload is not somewhere to be taken: it is the same review with newer
	// text under it, so the cursor stays on the line it was on and falls back
	// through the hunk and the file only when that line has gone.
	m.moveToSpot(at)
	if msg.note != "" {
		m.status = msg.note
	}
	if msg.poll {
		m.status = m.pollNote(treeMoved, before)
	}
	// A file that had been dealt with is open again, which is a change to the
	// screen nobody asked for: it is worth saying which file, and why.
	if len(reopened) > 0 {
		m.status = "reopened " + strings.Join(reopened, ", ") + " — changed since it was " + m.terms().staged
	}
	if newWalkthrough {
		m.status = "opened walkthrough"
		m.showWalkthrough(*msg.walkthrough)
	}
	if !msg.poll && msg.walkErr != nil {
		m.err = msg.walkErr
	}
	return m.contextCmd()
}

// acceptPoll decides whether an unrequested reload is worth applying. Redrawing
// while someone is mid-comment or mid-answer, or when nothing actually changed,
// is worse than waiting for the next tick.
func (m *Model) acceptPoll(msg loadedMsg, newWalkthrough bool) bool {
	// A search half typed is a file about to be gone to, the way a comment half
	// written is: relisting what it matches mid-thought is worse than waiting for
	// the next tick, which will still find whatever changed. A review being
	// written is the same, and the one where a redraw would also take away the
	// count of what is about to be sent.
	switch m.mode {
	case modeComment, modeConfirm, modeFind, modeReview, modeReviewEvent:
		return false
	}
	// Lines marked to comment on are a note half written: redrawing the diff
	// under them would take the run away mid-thought, and the next tick will
	// still find whatever changed.
	if m.sel != nil {
		return false
	}
	// A change of the reviewer's own is on screen and still being written: this
	// poll may have read git before it landed, and would undraw it.
	if m.writes.Load() > 0 {
		return false
	}
	// The same case a moment later. A press during the read leaves the poll
	// holding the repository as it was before it — the file `s` has just folded
	// away still out of the index — and its write has since been read back, so
	// the count outstanding no longer says so. Whatever this poll would have
	// found, the read-back behind that press has already brought, and the next
	// tick brings anything it did not.
	if msg.drawn != m.drawn.Load() {
		return false
	}
	return newWalkthrough || fingerprintOf(msg.session) != m.fingerprint || !sameComments(msg.comments, m.comments) ||
		!sameRuns(msg.runs, m.hiddenRuns)
}

func (m *Model) pollNote(treeMoved bool, before []store.Comment) string {
	if treeMoved {
		return "reloaded — the working tree changed"
	}
	arrived := newComments(before, m.comments)
	if len(arrived) == 0 {
		if sameComments(before, m.comments) {
			return "reloaded — the hidden lines changed"
		}
		return "reloaded — the comments changed"
	}
	note := plural(len(arrived), "new comment")
	if m.othersHidden && len(m.others(arrived)) > 0 {
		note += " — comments by others are hidden, A shows them"
	}
	return note
}

func newComments(before, after []store.Comment) []store.Comment {
	seen := make(map[string]bool, len(before))
	for _, c := range before {
		seen[c.ID] = true
	}
	var out []store.Comment
	for _, c := range after {
		if !seen[c.ID] {
			out = append(out, c)
		}
	}
	return out
}

func sameComments(a, b []store.Comment) bool {
	return slices.EqualFunc(a, b, func(x, y store.Comment) bool {
		if !x.CreatedAt.Equal(y.CreatedAt) {
			return false
		}
		x.CreatedAt, y.CreatedAt = time.Time{}, time.Time{}
		return x == y
	})
}

// fingerprintOf identifies what a session puts on screen, cheaply enough to
// compare on every poll.
//
// It walks the file entries rather than hashing Session.DiffText, which is
// git diff HEAD: that text omits untracked files and reads the same whether a
// change is staged or not, so it cannot see a new file appear or an agent stage
// something underneath the reviewer.
func fingerprintOf(s *app.Session) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	for _, f := range s.Files {
		fmt.Fprintf(&b, "%s\t%v\t%t\t%t\n", f.Path, f.State(), f.Untracked, f.Conflicted)
		writeSideFingerprint(&b, "staged", f.Staged)
		writeSideFingerprint(&b, "unstaged", f.Unstaged)
	}
	return store.Fingerprint(b.String())
}

// codeFingerprintOf identifies the changed code a narrative describes.
func codeFingerprintOf(s *app.Session) string {
	if s == nil {
		return ""
	}
	return s.WalkthroughFingerprint()
}

func writeSideFingerprint(b *strings.Builder, side string, d *git.FileDiff) {
	if d == nil {
		return
	}
	fmt.Fprintf(b, "%s\t", side)
	writeDiffFingerprint(b, d)
}

// writeDiffFingerprint writes one side's diff without saying which side it is,
// so the same change hashes alike wherever it is held.
func writeDiffFingerprint(b *strings.Builder, d *git.FileDiff) {
	if d == nil {
		return
	}
	fmt.Fprintf(b, "%v\t%t\t%s\t%s\n", d.Status, d.IsBinary, d.OldMode, d.NewMode)
	for _, h := range d.Hunks {
		fmt.Fprintf(b, "%s\n", h.Header())
		for _, l := range h.Lines {
			fmt.Fprintf(b, "%c%s\n", l.Kind.Origin(), l.Text)
		}
	}
}

// restoreCursor puts the cursor back on path, preferring its first unstaged
// hunk so staging repeatedly advances through what is left to review.
func (m *Model) restoreCursor(path string) {
	if path == "" {
		m.moveTo(m.doc.FirstStop())
		return
	}
	for fi, f := range m.doc.Files {
		if f.Entry.Path != path {
			continue
		}
		for _, hi := range f.Hunks {
			if !m.doc.Hunks[hi].Staged {
				m.moveTo(m.doc.RowOfHunk(hi))
				return
			}
		}
		m.moveTo(m.doc.RowOfFile(fi))
		return
	}
	m.moveTo(m.doc.Nearest(min(m.cursor, max(m.doc.Len()-1, 0))))
}

func (m *Model) currentPath() string {
	file := m.doc.FileAt(m.cursor)
	if file < 0 || file >= len(m.doc.Files) {
		return ""
	}
	return m.doc.Files[file].Entry.Path
}

func (m *Model) rebuild() {
	m.doc = Build(m.session, m.visibleComments(), m.collapsed, m.layout,
		WithGroups(m.groups()), WithDraft(m.draft()), WithSideFolds(m.sideFolds),
		WithPaneWidth(m.diffWidth()), WithExpansion(m.expansion()), WithCommentFolds(m.commentFolds),
		WithDescriptionFolded(m.descFolded), WithHiddenRuns(m.runsInForce(), m.openRuns))
	m.fileRows = fileTree(m.doc.Files)
	if m.cursor >= m.doc.Len() {
		m.cursor = m.doc.LastStop()
	}
	m.renderer.SetWidth(m.diffWidth())
	m.clampTop()
	m.clampFileTop()
	m.clampCode()
}

// setLayout changes how hunk bodies are laid out.
//
// Rebuilding renumbers every row, so the cursor is put back on the same line or
// hunk rather than left at the same row index — switching layout is a display
// change and should not move the reviewer.
func (m *Model) setLayout(l Layout) {
	m.layout = l
	m.relayout()
	m.status = l.String() + " layout"
}

func (m *Model) toggleFilePane() {
	m.filePaneOff = !m.filePaneOff
	m.relayout()
	if m.filePaneOff {
		m.status = "file tree hidden"
		return
	}
	m.ensureFileVisible()
	m.status = "file tree shown"
}

// fileIndex looks a file up by path, since rebuilding can renumber files too.
func (m *Model) fileIndex(path string) int {
	for i, f := range m.doc.Files {
		if f.Entry.Path == path {
			return i
		}
	}
	return -1
}

// toggleCollapse opens or puts away whatever the cursor is on: a walkthrough
// step's explanation, one half of a part-staged file, a run of code the diff
// left out, or a file's body.
//
// One key for all of them because they are one question — is this worth having
// on screen — asked of whatever the cursor names. On a row standing where code
// was left out the answer runs the other way: there is more of the file to read,
// and this shows it.
//
// Folding a file means the same thing staging one does — done with it — so the
// cursor moves on, by its own setting: `peel.afterFold`, which defaults to the
// next file with work still out of the index. Opening one again leaves the
// cursor on it, since that is the file being read.
func (m *Model) toggleCollapse() {
	if at := m.doc.ExpandAt(m.cursor); at >= 0 {
		m.expandAt(at)
		return
	}
	if at := m.doc.HiddenAt(m.cursor); at >= 0 {
		what, back, forth := m.toggleRun(at)
		m.hist.add(drawn(what, back, forth))
		return
	}
	what, back, forth, ok := m.foldAt()
	if !ok {
		return
	}
	m.hist.add(drawn(what, back, forth))
}

func (m *Model) foldAt() (what string, back, forth func(*Model), ok bool) {
	view := m.viewport()
	if m.doc.inDescription(m.cursor) {
		was := m.descFolded
		m.setDescriptionFolded(!was)
		m.moveTo(m.doc.RowOfDescription(-1))
		what = "opening the description"
		if m.descFolded {
			what = "folding the description"
		}
		m.status = what
		return what, descriptionFold(was, view), descriptionFold(m.descFolded, m.viewport()), true
	}
	if c, ok := m.doc.CommentAt(m.cursor); ok {
		was, had := m.commentFolds[c.ID]
		what := m.foldComment(c)
		now, has := m.commentFolds[c.ID]
		return what, commentFold(c.ID, was, had, view), commentFold(c.ID, now, has, m.viewport()), true
	}
	if step := m.doc.StepAt(m.cursor); step >= 0 {
		was, had := m.walkFolded[step]
		what := m.foldStep(step)
		now, has := m.walkFolded[step]
		return what, stepFold(step, was, had, view), stepFold(step, now, has, m.viewport()), true
	}
	if side := m.doc.SideAt(m.cursor); side >= 0 {
		path := m.doc.Sides[side].Path
		was, had := m.sideFolds[path]
		what, ok := m.foldSide(side)
		if !ok {
			return "", nil, nil, false
		}
		now, has := m.sideFolds[path]
		return what, sideFold(path, was, had, view), sideFold(path, now, has, m.viewport()), true
	}
	file := m.doc.FileAt(m.cursor)
	if file < 0 || file >= len(m.doc.Files) {
		return "", nil, nil, false
	}
	path := m.doc.Files[file].Entry.Path
	was, wasStaged := m.collapsed[path], m.stagedFolds[path]
	if !m.collapsed[path] {
		// A file put away by hand is put away for good: it was read and closed,
		// where a file folded by staging opens again when something lands in it.
		delete(m.stagedFolds, path)
		m.foldNow(path, m.moves.AfterFold)
		what = "folding " + path
	} else {
		m.setCollapsed(unfold(path))
		m.rebuild()
		m.moveTo(m.doc.RowOfFile(file))
		what = "opening " + path
	}
	return what,
		fileFold(path, was, wasStaged, view),
		fileFold(path, m.collapsed[path], m.stagedFolds[path], m.viewport()),
		true
}

func (m *Model) setDescriptionFolded(folded bool) {
	m.descFolded = folded
	if err := m.backend.SetDescriptionFolded(folded); err != nil {
		m.err = err
	}
	m.rebuild()
}

// foldSide hides or shows one half of a part-staged file, leaving the cursor on
// the heading it was pressed on.
//
// Only the index half can be hidden: the working tree's is the change still to
// be reviewed, and folding that away would leave a file that says it has changes
// and shows none.
func (m *Model) foldSide(side int) (string, bool) {
	ref := m.doc.Sides[side]
	if !ref.Staged {
		m.status = "only the " + m.terms().staged + " half folds — this is what is left to review"
		return "", false
	}
	m.sideFolds[ref.Path] = !ref.Folded
	m.rebuild()
	if row := m.doc.RowOfSide(ref.Path, ref.Origin()); row >= 0 {
		m.moveTo(row)
	}
	if ref.Folded {
		m.status = "showing what is already " + m.terms().staged + " in " + ref.Path
		return m.status, true
	}
	m.status = "hiding what is already " + m.terms().staged + " in " + ref.Path
	return m.status, true
}

// showFile moves to the top of a file — its walkthrough note, where it has one —
// and opens the window there, so a file jump reads the file from its first line
// instead of leaving it at the bottom of a window still filled by the file
// before it.
func (m *Model) showFile(row int) {
	if row < 0 || row >= m.doc.Len() {
		return
	}
	switch m.doc.Rows[row].Kind {
	case RowFile, RowStep:
	default:
		m.moveTo(row)
		return
	}
	m.cursor = row
	m.top = row
	m.clampTop()
	m.ensureFileVisible()
}

// revealFile puts the cursor on the top of the file the pass has moved on to
// after folding or staging the one before it, and moves the window only when
// that row is off screen. Folding a file pulls what is below it up, so the file
// the pass carries on with is often already in front of the reviewer — jumping
// it to the first row would throw away the diff they are still looking at to
// show them something they can already see.
//
// When the window does have to move it stops as soon as the file's first
// revealLines rows are on screen, rather than carrying on until its header is at
// the top. The file arrives at the bottom of the window with what came before it
// still above, which is how it would have arrived had the reviewer scrolled
// there.
func (m *Model) revealFile(row int) {
	if row < 0 || row >= m.doc.Len() {
		return
	}
	m.cursor = row
	if height := m.bodyHeight(); row < m.top || row >= m.top+height {
		m.top = row - max(height-revealLines, 0)
	}
	m.clampTop()
	m.ensureFileVisible()
}

// revealLines is how much of a file revealFile brings on screen when the window
// has to move: enough to read the header and start on the first hunk, and few
// enough that the file lands at the bottom of the window rather than filling it.
const revealLines = 12

func (m *Model) moveTo(row int) {
	if row < 0 || row >= m.doc.Len() {
		return
	}
	m.cursor = row
	m.ensureVisible(row)
	m.ensureFileVisible()
}

// scrollDiff moves the diff window by whole lines, for the wheel. The cursor is
// dragged along as far as it must to stay on screen, so it never addresses a row
// the reviewer cannot see.
func (m *Model) scrollDiff(delta int) {
	before := m.top
	m.top += delta
	m.clampTop()
	if m.top == before {
		return
	}
	m.keepCursorInView()
	m.ensureFileVisible()
}

// keepCursorInView pulls the cursor back to the nearest row inside the window,
// so wheeling the diff moves the line cursor with it.
func (m *Model) keepCursorInView() {
	height := m.bodyHeight()
	lo, hi := m.top, m.top+height-1
	if m.cursor >= lo && m.cursor <= hi {
		return
	}
	if row := m.doc.StopBetween(lo, hi, m.cursor < lo); row >= 0 {
		m.cursor = row
	}
}

// scrollFiles moves the file pane on its own, without touching the diff.
func (m *Model) scrollFiles(delta int) {
	m.fileTop += delta
	m.clampFileTop()
}

// codeStep is how far one press of h or l slides the code: one tab stop, so a
// press moves the code by an indent level rather than by an arbitrary distance.
const codeStep = tabWidth

// scrollCode slides the code sideways under a pinned gutter, for a line too long
// for the pane.
//
// Unlike the vertical window this does not touch the cursor: the same rows are
// on screen either way, so there is nothing to drag it back to.
func (m *Model) scrollCode(delta int) {
	m.xoff += delta
	m.clampCode()
}

func (m *Model) clampCode() {
	m.xoff = min(max(m.xoff, 0), m.maxCodeOffset())
	m.renderer.SetOffset(m.xoff)
}

// maxCodeOffset stops the diff sliding past the longest thing it has to read,
// so scrolling right can never leave the pane blank with nothing to scroll back
// to. A file header counts as well as a line of code: a path too long for the
// pane is as unreadable as a line is, and a diff of long paths over short lines
// would otherwise refuse to scroll at all.
func (m *Model) maxCodeOffset() int {
	code := m.doc.CodeWidth - m.renderer.CodeColumns(m.layout)
	head := m.doc.HeadWidth - m.renderer.FileColumns()
	return max(0, max(code, head))
}

// markedFile is the file the pane marks: the one the diff window opens on, so
// the mark names the file being read rather than a file the cursor left behind
// when the window scrolled past it. The blank row between files belongs to the
// file above, so a window starting on one is already reading the file below.
func (m *Model) markedFile() int {
	for row := m.top; row < m.top+m.bodyHeight() && row < m.doc.Len(); row++ {
		if m.doc.Rows[row].Kind != RowBlank && m.doc.Rows[row].File >= 0 {
			return m.doc.Rows[row].File
		}
	}
	return m.doc.FileAt(m.top)
}

// markedPath is the path of the file the pane marks, or "" when there is none.
// The pane addresses its rows by path, since a row of the tree is a directory
// as often as it is a file.
func (m *Model) markedPath() string {
	file := m.markedFile()
	if file < 0 || file >= len(m.doc.Files) {
		return ""
	}
	return m.doc.Files[file].Entry.Path
}

// ensureFileVisible scrolls the pane only when the marked file has left it, so
// a pane scrolled by hand stays where it was put.
func (m *Model) ensureFileVisible() {
	height := m.bodyHeight()
	row := m.paneRowOf(m.markedFile())
	if row < 0 || height <= 0 {
		return
	}
	if row < m.fileTop {
		m.fileTop = row
	}
	if row >= m.fileTop+height {
		m.fileTop = row - height + 1
	}
	m.clampFileTop()
}

// paneRowOf is where a file sits in the pane, which is past its own index once
// the directories above it have rows of their own.
func (m *Model) paneRowOf(file int) int {
	if file < 0 {
		return -1
	}
	for i, row := range m.fileRows {
		if row.File == file {
			return i
		}
	}
	return -1
}

func (m *Model) clampFileTop() {
	m.fileTop = min(max(m.fileTop, 0), max(0, len(m.fileRows)-m.bodyHeight()))
}

func (m *Model) ensureVisible(row int) {
	height := m.bodyHeight()
	if row < 0 || height <= 0 {
		return
	}
	if row < m.top {
		m.top = row
	}
	if row >= m.top+height {
		m.top = row - height + 1
	}
	m.clampTop()
}

func (m *Model) clampTop() {
	m.top = min(max(m.top, 0), max(0, m.doc.Len()-m.bodyHeight()))
}

func (m *Model) resize(width, height int) {
	m.width = max(width, 20)
	m.height = max(height, 8)
	m.drag = nil
	m.renderer.SetWidth(m.diffWidth())
	if m.mode == modeComment {
		m.input.SetWidth(m.draftWidth())
	}
	if m.mode == modeReview {
		m.input.SetWidth(m.reviewWidth())
	}
	// A walkthrough's explanations and a comment's text are both wrapped into
	// rows, so a resize changes how many rows the document has.
	if len(m.doc.Steps) > 0 || len(m.doc.Comments) > 0 {
		m.relayout()
	}
	m.clampTop()
	m.clampCode()
	m.ensureVisible(m.cursor)
	m.ensureFileVisible()
	m.revealDraft()
}

func (m *Model) author() store.Author {
	if m.me.Valid() {
		return m.me
	}
	return store.AuthorUser
}

func (m *Model) foldComment(c store.Comment) string {
	folded := !m.doc.CommentFolded(c)
	if folded == m.doc.FoldsByDefault(c) {
		delete(m.commentFolds, c.ID)
	} else {
		m.commentFolds[c.ID] = folded
	}
	m.rebuild()
	if row := m.doc.RowOfComment(c.ID); row >= 0 {
		m.moveTo(row)
	}
	if folded {
		m.status = "folding the comment on " + c.Location()
		return m.status
	}
	m.status = "opening the comment on " + c.Location()
	return m.status
}
