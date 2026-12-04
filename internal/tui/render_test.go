package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/ziadalzarka/peel/internal/git"
	"github.com/ziadalzarka/peel/internal/store"
)

// plainRenderer renders without colour or syntax highlighting, so rows can be
// compared as ordinary strings.
func plainRenderer(width int) *Renderer {
	r := NewRenderer(Theme{}, nil)
	r.SetWidth(width)
	return r
}

func TestRenderUnifiedLineNumbersTheLineInTheFileItLivesIn(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(40)

	rows := map[string]string{}
	for i, row := range doc.Rows {
		if row.Kind != RowLine || row.Hunk != 0 {
			continue
		}
		line := doc.Hunks[0].Hunk.Lines[row.Left]
		rows[line.Render()] = strings.TrimRight(r.Row(doc, i, RowState{}), " ")
	}

	// One marker column, then a four-wide line-number column, then the origin
	// character. A removal is numbered in the old file and everything else in the
	// new one, which is the number a comment on the line would be written against.
	cases := map[string]string{
		" package alpha":               "    1  package alpha",
		"-func One() int { return 1 }": "    3 -func One() int { return 1 }",
		"+func One() int { return 2 }": "    3 +func One() int { return 2 }",
	}
	for render, want := range cases {
		got, ok := rows[render]
		if !ok {
			t.Fatalf("no row rendered for %q; have %v", render, keys(rows))
		}
		if got != want {
			t.Errorf("line %q\n got %q\nwant %q", render, got, want)
		}
	}
}

func TestRenderSplitLineShowsBothSidesAcrossADivider(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutSplit)
	r := plainRenderer(80)

	var found string
	for i, row := range doc.Rows {
		if row.Kind != RowLine || row.Left < 0 || row.Right < 0 {
			continue
		}
		lines := doc.Hunks[row.Hunk].Hunk.Lines
		if lines[row.Left].Kind.Origin() != '-' {
			continue
		}
		found = r.Row(doc, i, RowState{})
		break
	}
	if found == "" {
		t.Fatal("no replaced line was rendered side by side")
	}
	if !strings.Contains(found, "│") {
		t.Errorf("split row has no divider: %q", found)
	}
	if !strings.Contains(found, "-func One() int { return 1 }") {
		t.Errorf("split row is missing the old text: %q", found)
	}
	if !strings.Contains(found, "+func One() int { return 2 }") {
		t.Errorf("split row is missing the new text: %q", found)
	}
}

func TestRenderEveryRowIsExactlyOneLineOfTheGivenWidth(t *testing.T) {
	comments := []store.Comment{
		{ID: "c1", File: "alpha.go", Line: 4, Side: store.SideNew, Body: "short\nand a second line", Author: store.AuthorUser},
		{ID: "c2", File: "beta.txt", Body: strings.Repeat("very long comment ", 12), Author: store.AuthorAgent},
	}
	for _, layout := range []Layout{LayoutUnified, LayoutSplit} {
		for _, width := range []int{24, 40, 120} {
			doc := Build(newSession(t, twoFileDiff), comments, nil, layout)
			r := plainRenderer(width)
			for i, row := range doc.Rows {
				got := r.Row(doc, i, RowState{Cursor: i == 3})
				if strings.Contains(got, "\n") {
					t.Fatalf("%v width %d row %d contains a newline", layout, width, i)
				}
				if w := ansi.StringWidth(got); w != width {
					t.Fatalf("%v width %d row %d (%v) rendered %d cells: %q", layout, width, i, row.Kind, w, got)
				}
			}
		}
	}
}

func TestRenderCursorGetsAMarker(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(60)
	row := doc.RowOfHunk(0)

	if got := r.Row(doc, row, RowState{}); strings.HasPrefix(got, "▌") {
		t.Errorf("uncursored row starts with the marker: %q", got)
	}
	if got := r.Row(doc, row, RowState{Cursor: true}); !strings.HasPrefix(got, "▌") {
		t.Errorf("cursored row = %q, want a leading marker", got)
	}
}

func TestRenderHunkHeaderNamesWhereTheChangeLives(t *testing.T) {
	doc := Build(partStagedSession(t), nil, nil, LayoutUnified, WithSideFolds(map[string]bool{"alpha.go": false}))
	r := plainRenderer(80)

	first := r.Row(doc, doc.RowOfHunk(0), RowState{})
	second := r.Row(doc, doc.RowOfHunk(1), RowState{})

	if !strings.Contains(first, "index") {
		t.Errorf("staged hunk header = %q, want it marked index", first)
	}
	if !strings.Contains(second, "worktree") {
		t.Errorf("unstaged hunk header = %q, want it marked worktree", second)
	}
	if strings.Contains(first, "@@") {
		t.Errorf("hunk header = %q, want the @@ range dropped", first)
	}
	if !strings.Contains(first, "package alpha") {
		t.Errorf("hunk header = %q, want git's section context", first)
	}
}

func TestRenderHunkHeaderWithoutSectionStillSeparates(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(80)

	got := r.Row(doc, doc.RowOfHunk(1), RowState{})
	if !strings.Contains(got, "⋯") {
		t.Errorf("sectionless hunk header = %q, want a separator mark", got)
	}
}

func TestRenderFileHeaderShowsStateAndCounts(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(80)

	got := r.Row(doc, doc.RowOfFile(0), RowState{})
	for _, want := range []string{"alpha.go", "+2 -1", "modified", "▾"} {
		if !strings.Contains(got, want) {
			t.Errorf("file header = %q, want it to contain %q", got, want)
		}
	}

	collapsed := Build(newSession(t, twoFileDiff), nil, map[string]bool{"alpha.go": true}, LayoutUnified)
	if got := r.Row(collapsed, collapsed.RowOfFile(0), RowState{}); !strings.Contains(got, "▸") {
		t.Errorf("collapsed file header = %q, want the closed arrow", got)
	}
}

func TestRenderCommentShowsAuthorAndResolvedState(t *testing.T) {
	comments := []store.Comment{
		{ID: "open", File: "alpha.go", Body: "needs a test", Author: store.AuthorAgent},
		{ID: "done", File: "beta.txt", Body: "fixed", Author: store.AuthorUser, Resolved: true},
	}
	doc := Build(newSession(t, twoFileDiff), comments, nil, LayoutUnified)
	r := plainRenderer(80)

	open := r.Row(doc, doc.RowOfComment("open"), RowState{})
	if !strings.Contains(open, "agent: needs a test") {
		t.Errorf("comment row = %q", open)
	}
	done := r.Row(doc, doc.RowOfComment("done"), RowState{})
	if !strings.Contains(done, "✓ user: fixed") {
		t.Errorf("resolved comment row = %q, want a tick", done)
	}
}

// The cursor rests on diff lines now, so the marker has to appear on a line row
// without shifting the row it marks.
func TestRenderCursorMarksADiffLineWithoutShiftingIt(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(60)

	row := -1
	for i, x := range doc.Rows {
		if x.Kind == RowLine {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("no diff line row")
	}

	plain := r.Row(doc, row, RowState{})
	marked := r.Row(doc, row, RowState{Cursor: true})
	if strings.Contains(plain, "▌") {
		t.Errorf("a row the cursor is not on shows the marker: %q", plain)
	}
	if !strings.Contains(marked, "▌") {
		t.Errorf("the cursor row = %q, want the marker", marked)
	}
	if ansi.StringWidth(plain) != ansi.StringWidth(marked) {
		t.Errorf("the marker changed the row width: %d without, %d with",
			ansi.StringWidth(plain), ansi.StringWidth(marked))
	}
	if strings.TrimPrefix(marked, "▌") != strings.TrimPrefix(plain, " ") {
		t.Errorf("the marker shifted the line body:\n%q\n%q", marked, plain)
	}
}

// A marker only at the far left of a split row says which row the cursor is on
// but leaves the other pane unmarked, so each side gets one.
func TestRenderCursorMarksBothSidesOfASplitRow(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutSplit)
	r := plainRenderer(60)

	row := -1
	for i, x := range doc.Rows {
		if x.Kind == RowLine {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("no diff line row")
	}

	plain := r.Row(doc, row, RowState{})
	marked := r.Row(doc, row, RowState{Cursor: true})
	if strings.Contains(plain, "▌") {
		t.Errorf("a split row the cursor is not on shows a marker: %q", plain)
	}
	if !strings.HasPrefix(marked, "▌") {
		t.Errorf("the cursor row = %q, want the old side marked at the left edge", marked)
	}
	if !strings.Contains(marked, splitRule+"▌") {
		t.Errorf("the cursor row = %q, want the new side marked across the divider", marked)
	}
	if got := strings.ReplaceAll(marked, "▌", " "); got != plain {
		t.Errorf("the markers shifted the split row:\n%q\n%q", got, plain)
	}
}

func TestRenderOutOfRangeRowIsEmpty(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(40)

	if got := r.Row(doc, -1, RowState{}); got != "" {
		t.Errorf("row -1 = %q, want empty", got)
	}
	if got := r.Row(doc, doc.Len(), RowState{}); got != "" {
		t.Errorf("row past the end = %q, want empty", got)
	}
}

// The fills are set by hand rather than taken from NewTheme, which renders
// bare when the test binary's output is not a terminal.
const (
	testAddedFill   = "\x1b[42m"
	testRemovedFill = "\x1b[41m"
)

func TestRenderBandsChangedLinesInTheirColour(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(40)
	r.addedFill, r.removedFill = testAddedFill, testRemovedFill

	rows := map[string]string{}
	for i, row := range doc.Rows {
		if row.Kind != RowLine || row.Hunk != 0 {
			continue
		}
		rows[doc.Hunks[0].Hunk.Lines[row.Left].Render()] = r.Row(doc, i, RowState{})
	}

	for render, want := range map[string]string{
		"+func One() int { return 2 }": testAddedFill,
		"-func One() int { return 1 }": testRemovedFill,
		" package alpha":               "",
	} {
		got, ok := rows[render]
		if !ok {
			t.Fatalf("no row rendered for %q; have %v", render, keys(rows))
		}
		if want == "" {
			if strings.Contains(got, "\x1b") {
				t.Errorf("context line %q was banded: %q", render, got)
			}
			continue
		}
		if !strings.HasPrefix(got, " "+want) {
			t.Errorf("line %q = %q, want the band to open the row after the marker", render, got)
		}
		if !strings.HasSuffix(got, resetSequence) {
			t.Errorf("line %q = %q, want the band to close at the end of the row", render, got)
		}
		if !strings.Contains(got, render) {
			t.Errorf("line %q = %q, want the band to leave the text alone", render, got)
		}
	}
}

func TestRenderBandsBothSidesOfASplitRow(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutSplit)
	r := plainRenderer(80)
	r.addedFill, r.removedFill = testAddedFill, testRemovedFill

	var got string
	for i, row := range doc.Rows {
		if row.Kind == RowLine && row.Left >= 0 && row.Right >= 0 &&
			doc.Hunks[row.Hunk].Hunk.Lines[row.Left].Kind == git.LineRemoved {
			got = r.Row(doc, i, RowState{})
			break
		}
	}
	if got == "" {
		t.Fatal("no replaced line was rendered side by side")
	}
	red, green := strings.Index(got, testRemovedFill), strings.Index(got, testAddedFill)
	if red < 0 || green < 0 {
		t.Fatalf("split row = %q, want both sides banded", got)
	}
	if red > green {
		t.Errorf("split row = %q, want the removed side banded left of the added one", got)
	}
}

func TestRenderBandSurvivesSyntaxHighlighting(t *testing.T) {
	h := NewHighlighter(true)
	if h == nil {
		t.Skip("no formatter available")
	}
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := NewRenderer(Theme{}, h)
	r.SetWidth(60)
	r.addedFill = testAddedFill

	var got string
	for i, row := range doc.Rows {
		if row.Kind == RowLine && doc.Hunks[row.Hunk].Hunk.Lines[row.Left].Kind == git.LineAdded {
			got = r.Row(doc, i, RowState{})
			break
		}
	}
	if !strings.Contains(got, "\x1b[38") {
		t.Fatalf("added row = %q, want it syntax highlighted", got)
	}
	spans := strings.Split(strings.TrimSuffix(got, resetSequence), resetSequence)
	for _, span := range spans[1:] {
		if !strings.HasPrefix(span, testAddedFill) {
			t.Errorf("added row = %q, want the band armed again after every reset", got)
			break
		}
	}
}

func TestFillLeavesAnUnbandedLineAlone(t *testing.T) {
	if got := fill("", "plain"); got != "plain" {
		t.Errorf("fill without a colour changed the line: %q", got)
	}
	if got := fillSequence(lipgloss.NewStyle()); got != "" {
		t.Errorf("a style with no background has the sequence %q", got)
	}
}

func TestFitTruncatesAndPads(t *testing.T) {
	if got := fit("abc", 6); got != "abc   " {
		t.Errorf("fit padded to %q", got)
	}
	if got := fit("abcdefgh", 4); ansi.StringWidth(got) != 4 || !strings.HasSuffix(got, "…") {
		t.Errorf("fit truncated to %q", got)
	}
	if got := fit("abc", 0); got != "" {
		t.Errorf("fit to width 0 = %q", got)
	}
}

func TestShortenTrimsFromTheLeftSoTheFilenameSurvives(t *testing.T) {
	if got := shorten("internal/tui/model.go", 12); got != "…tui/model.go" && ansi.StringWidth(got) > 12 {
		t.Errorf("shorten = %q (width %d)", got, ansi.StringWidth(got))
	}
	if got := shorten("model.go", 20); got != "model.go" {
		t.Errorf("short path was changed: %q", got)
	}
	if got := shorten("model.go", 1); got != "…" {
		t.Errorf("shorten to 1 = %q", got)
	}
	if got := shorten("model.go", 0); got != "" {
		t.Errorf("shorten to 0 = %q", got)
	}
}

func TestHighlighterLeavesTextAloneForUnknownLanguages(t *testing.T) {
	h := NewHighlighter(true)
	if h == nil {
		t.Skip("no formatter available")
	}
	if got := h.Line("notes.unknownext", "hello"); got != "hello" {
		t.Errorf("unknown language changed the text: %q", got)
	}
	if got := h.Line("main.go", "   "); got != "   " {
		t.Errorf("blank text was altered: %q", got)
	}
	coloured := h.Line("main.go", "func main() {}")
	if !strings.Contains(coloured, "func") {
		t.Errorf("highlighted line lost its text: %q", coloured)
	}
	if strings.Contains(coloured, "\n") {
		t.Errorf("highlighted line gained a newline: %q", coloured)
	}
}

func TestNilHighlighterIsInactive(t *testing.T) {
	var h *Highlighter
	if h.Active() {
		t.Error("a nil highlighter should be inactive")
	}
	if got := h.Line("main.go", "x := 1"); got != "x := 1" {
		t.Errorf("nil highlighter changed the text: %q", got)
	}
}

func TestExtensionOfCachesByExtensionOrBaseName(t *testing.T) {
	cases := map[string]string{
		"internal/tui/model.go": ".go",
		"Makefile":              "Makefile",
		"a/b/Dockerfile":        "Dockerfile",
		".gitignore":            ".gitignore",
	}
	for path, want := range cases {
		if got := extensionOf(path); got != want {
			t.Errorf("extensionOf(%q) = %q, want %q", path, got, want)
		}
	}
}

func keys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

// lineRow finds the row displaying the hunk line with the given origin.
func lineRow(t *testing.T, d Document, origin byte) int {
	t.Helper()
	for i, row := range d.Rows {
		if row.Kind != RowLine {
			continue
		}
		for _, side := range []int{row.Left, row.Right} {
			lines := d.Hunks[row.Hunk].Hunk.Lines
			if side >= 0 && side < len(lines) && lines[side].Kind.Origin() == origin {
				return i
			}
		}
	}
	t.Fatalf("no %q line in the document", origin)
	return -1
}

func TestRenderScrolledCodeSlidesUnderAPinnedGutter(t *testing.T) {
	doc := Build(newSession(t, longLineDiff), nil, nil, LayoutUnified)
	r := plainRenderer(60)
	row := lineRow(t, doc, '+')

	at0 := r.Row(doc, row, RowState{})
	r.SetOffset(20)

	// One marker column, the line-number column, the space before the code and the
	// origin character. None of it moves, so the row still says which line it is
	// and whether the line was added.
	head := 1 + lineNumWidth + 1 + 1
	want := at0[:head] + fit(wideLine[20:], 60-head)
	if got := r.Row(doc, row, RowState{}); got != want {
		t.Errorf("scrolled row\n got %q\nwant %q", got, want)
	}
}

func TestRenderAScrolledFileHeaderSlidesUnderAPinnedSymbol(t *testing.T) {
	doc := Build(newSession(t, longPathDiff), nil, nil, LayoutUnified)
	r := plainRenderer(60)

	at0 := r.Row(doc, 0, RowState{})
	if !strings.Contains(at0, longPath[:20]) {
		t.Fatalf("row 0 is not the file header: %q", at0)
	}
	r.SetOffset(20)

	got := r.Row(doc, 0, RowState{})
	if want := at0[:fileHeadIndent]; !strings.HasPrefix(got, want) {
		t.Errorf("scrolled header starts %q, want the symbol and arrow left where they were: %q",
			got[:fileHeadIndent], want)
	}
	if strings.Contains(got, longPath[:20]) {
		t.Errorf("scrolled header still shows the columns scrolled past: %q", got)
	}
	if !strings.Contains(got, longPath[20:40]) {
		t.Errorf("scrolled header does not show the path scrolled to: %q", got)
	}
}

// TestRenderAFileHeaderStopsAtItsOwnEnd keeps the path on screen through a scroll
// that is not about it: a header slides only as far as it has to, so reading out
// along a long line of code does not take the name of the file with it.
func TestRenderAFileHeaderStopsAtItsOwnEnd(t *testing.T) {
	doc := Build(newSession(t, longLineDiff), nil, nil, LayoutUnified)
	r := plainRenderer(60)

	r.SetOffset(80)
	if got := r.Row(doc, 0, RowState{}); !strings.Contains(got, "wide.go") {
		t.Errorf("scrolling the code out left the header as %q, want it still naming wide.go", got)
	}
}

func TestRenderScrolledCodeSlidesBothSidesOfASplitRow(t *testing.T) {
	doc := Build(newSession(t, longLineDiff), nil, nil, LayoutSplit)
	r := plainRenderer(80)
	row := lineRow(t, doc, '+')
	r.SetOffset(20)

	got := r.Row(doc, row, RowState{})
	if !strings.Contains(got, splitDivider) {
		t.Fatalf("split row lost its divider: %q", got)
	}
	if strings.Contains(got, wideLine[:20]) {
		t.Errorf("split row still shows the columns scrolled past: %q", got)
	}
	if !strings.Contains(got, wideLine[20:40]) {
		t.Errorf("split row does not show the code scrolled to: %q", got)
	}
	// The old side is far shorter than the offset, so it scrolls away entirely
	// rather than staying put beside the new side.
	if strings.Contains(got, "var short") {
		t.Errorf("the old side did not scroll with the new one: %q", got)
	}
}

// TestShiftKeepsTheColourOpenedLeftOfTheCut covers what makes it safe to
// highlight a whole line and then cut it: a cut landing inside a token would
// otherwise drop the escape that coloured it and leave the tail bare.
func TestShiftKeepsTheColourOpenedLeftOfTheCut(t *testing.T) {
	const want = "\x1b[31mtext\x1b[0m"
	if got := shift("\x1b[31mred text\x1b[0m", 4); got != want {
		t.Errorf("shift = %q, want %q", got, want)
	}
}

func TestCodeColumnsLeavesLessRoomSideBySide(t *testing.T) {
	r := plainRenderer(80)
	unified, split := r.CodeColumns(LayoutUnified), r.CodeColumns(LayoutSplit)
	if split >= unified {
		t.Errorf("split fits %d columns of code and unified %d, want split to fit fewer", split, unified)
	}
	if split < 1 {
		t.Errorf("split fits %d columns, want at least one", split)
	}
}

// The two halves of a part-staged file are the same run of green lines one after
// the other, so where one ends and the other begins is drawn as a break across
// the pane rather than said in a word at the end of a line.
func TestRenderSideHeadingBreaksTheDiffInTwo(t *testing.T) {
	doc := Build(sessionOf([]git.FileEntry{partStagedFile(t, "notes.txt")}), nil, nil, LayoutUnified)
	r := plainRenderer(70)

	staged := r.Row(doc, doc.Sides[0].Row, RowState{})
	work := r.Row(doc, doc.Sides[1].Row, RowState{})

	if !strings.Contains(staged, "staged") || !strings.Contains(staged, "index") {
		t.Errorf("staged heading = %q, want it to say what is in the index", staged)
	}
	if !strings.Contains(staged, "+4 -0") {
		t.Errorf("staged heading = %q, want the counts of the half it heads", staged)
	}
	if !strings.Contains(staged, "▸") {
		t.Errorf("staged heading = %q, want a folded arrow — it opens hidden", staged)
	}
	if !strings.Contains(work, "unstaged") || strings.Contains(work, "▸") || strings.Contains(work, "▾") {
		t.Errorf("working-tree heading = %q, want it named and unfoldable", work)
	}
	for _, row := range []string{staged, work} {
		if !strings.Contains(row, "──") {
			t.Errorf("heading = %q, want a rule across the pane", row)
		}
		if got := ansi.StringWidth(row); got != 70 {
			t.Errorf("heading is %d columns wide, want the pane's 70", got)
		}
	}
}

// A folded part-staged file shows nothing but its header, so the header is where
// the split has to be readable: four lines staged and one new is not one change
// of five lines.
func TestRenderFileHeaderSplitsAPartStagedCount(t *testing.T) {
	doc := Build(sessionOf([]git.FileEntry{partStagedFile(t, "notes.txt")}), nil, nil, LayoutUnified)
	r := plainRenderer(70)

	got := r.Row(doc, doc.RowOfFile(0), RowState{})
	if !strings.Contains(got, "index +4 -0") || !strings.Contains(got, "worktree +1 -0") {
		t.Errorf("file header = %q, want each half counted", got)
	}
}

// An ordinary file has one half, and a word naming it on every hunk says
// nothing.
func TestRenderHunkHeaderOfAnUnstagedFileNamesNoHalf(t *testing.T) {
	doc := Build(newSession(t, twoFileDiff), nil, nil, LayoutUnified)
	r := plainRenderer(70)

	if got := r.Row(doc, doc.RowOfHunk(0), RowState{}); strings.Contains(got, "worktree") {
		t.Errorf("hunk header = %q, want no half named where there is only one", got)
	}
}

// A run of code the diff left out is a row that says how much is there and
// which way pressing space carries the hunk.
func TestRenderExpandRowCountsWhatIsHiddenAndPointsAtIt(t *testing.T) {
	doc := Build(newSession(t, contextDiff), nil, nil, LayoutUnified, WithExpansion(expansionOf(nil)))
	r := plainRenderer(70)

	rows := map[ExpandDir]string{}
	for i, row := range doc.Rows {
		if row.Kind != RowExpand {
			continue
		}
		ref := doc.Expands[row.Expand]
		if ref.Hidden == 38 {
			rows[ref.Dir] = strings.TrimRight(r.Row(doc, i, RowState{}), " ")
		}
	}

	// Reading down from the hunk above points down; reading up from the one below
	// points up. Both name the same thirty-eight lines.
	if got, want := rows[ExpandDown], "       ▾ 38 lines hidden"; got != want {
		t.Errorf("row below the hunk = %q, want %q", got, want)
	}
	if got, want := rows[ExpandUp], "       ▴ 38 lines hidden"; got != want {
		t.Errorf("row above the hunk = %q, want %q", got, want)
	}
}

// A run short enough to read in one press has one row, and it points both ways
// because that press finishes it.
func TestRenderExpandRowOfAShortRunPointsBothWays(t *testing.T) {
	doc := Build(newSession(t, contextDiff), nil, nil, LayoutUnified,
		WithExpansion(expansionOf(map[ExpandKey]int{down(0): 30})))
	r := plainRenderer(70)

	var got string
	for i, row := range doc.Rows {
		if row.Kind == RowExpand && doc.Expands[row.Expand].Hidden == 8 {
			got = strings.TrimRight(r.Row(doc, i, RowState{}), " ")
		}
	}
	if want := "       ▴▾ 8 lines hidden"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}

// One line left is a line, not 1 lines.
func TestRenderExpandRowCountsOneLineAsOne(t *testing.T) {
	doc := Build(newSession(t, contextDiff), nil, nil, LayoutUnified, WithExpansion(expansionOf(nil)))
	r := plainRenderer(70)

	var got string
	for i, row := range doc.Rows {
		if row.Kind == RowExpand && doc.Expands[row.Expand].ExpandKey == up(0) {
			got = strings.TrimRight(r.Row(doc, i, RowState{}), " ")
		}
	}
	if want := "       ▴ 1 line hidden"; got != want {
		t.Errorf("row = %q, want %q", got, want)
	}
}

// A note in the split layout hangs under the half of the row that holds the line
// it was written on, so it sits below that code rather than beside it.
func TestRenderSplitHangsANoteUnderTheCodeItIsAbout(t *testing.T) {
	comments := []store.Comment{
		{ID: "arriving", File: "alpha.go", Line: 4, Side: store.SideNew, Body: "about the new line", Author: store.AuthorUser},
		{ID: "leaving", File: "alpha.go", Line: 3, Side: store.SideOld, Body: "about the line it replaced", Author: store.AuthorUser},
		{ID: "whole", File: "alpha.go", Body: "about the file", Author: store.AuthorUser},
	}
	doc := Build(newSession(t, twoFileDiff), comments, nil, LayoutSplit, WithPaneWidth(80))
	r := plainRenderer(80)

	for _, tc := range []struct {
		id   string
		want string
	}{
		{id: "arriving", want: "new"},
		{id: "leaving", want: "old"},
		// A note about the file as a whole is about neither side, and hangs under
		// the header it was written on, which rules across the pane.
		{id: "whole", want: "pane"},
	} {
		row := doc.RowOfComment(tc.id)
		if row < 0 {
			t.Fatalf("comment %s was not placed", tc.id)
		}
		if got := noteColumn(t, r.Row(doc, row, RowState{})); got != tc.want {
			t.Errorf("the note %s is drawn on the %s side, want the %s", tc.id, got, tc.want)
		}
	}
}

// noteColumn says where in a row a note's bar stands: left of the divider, right
// of it, or across a row that has no divider at all.
func noteColumn(t *testing.T, row string) string {
	t.Helper()
	bar := strings.Index(row, "┃")
	if bar < 0 {
		t.Fatalf("row has no comment bar: %q", row)
	}
	switch rule := strings.Index(row, "│"); {
	case rule < 0:
		return "pane"
	case bar < rule:
		return "old"
	default:
		return "new"
	}
}

// A note hung under one half has that half's room and no more, so a long one
// wraps inside its column instead of being cut off at the edge of it.
func TestRenderSplitWrapsANoteToTheHalfItHangsUnder(t *testing.T) {
	body := "this note is far too long to stand in one half of an eighty column pane, so it has to run on"
	comments := []store.Comment{
		{ID: "c1", File: "alpha.go", Line: 4, Side: store.SideNew, Body: body, Author: store.AuthorUser},
	}
	doc := Build(newSession(t, twoFileDiff), comments, nil, LayoutSplit, WithPaneWidth(80))
	r := plainRenderer(80)

	head := doc.RowOfComment("c1")
	if head < 0 {
		t.Fatal("comment was not placed")
	}
	rows := 0
	for i := head; i < len(doc.Rows) && doc.Rows[i].Kind == RowComment; i++ {
		rows++
		got := r.Row(doc, i, RowState{})
		if strings.Contains(got, "…") {
			t.Errorf("row %d ran past its half and was cut off: %q", i, got)
		}
		if noteColumn(t, got) != "new" {
			t.Errorf("row %d left the half the note hangs under: %q", i, got)
		}
	}
	if rows < 3 {
		t.Errorf("the note took %d rows, want it wrapped to the half across several", rows)
	}
}
