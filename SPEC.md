# peel — build spec

A terminal diff reviewer that can also stage what you just reviewed.

**Status:** spec agreed, nothing built yet.
**Decided:** 2026-07-29.

---

## 1. What this is, from zero

You change some code. Before committing, you want to do two things:

1. **Read** the diff — check it over, notice the bits that are wrong.
2. **Stage** the parts that are good — `git add` the finished work, leave the rest.

Today those are two separate passes over the same diff. You read it in a viewer
(`hunk`, `difit`, GitHub), then you go back to the terminal and walk the *whole
thing again* in `git add -p`, re-deciding file by file what you already decided
five minutes ago.

`peel` is one pass. You read a change, and if it's good you press `s`: it is staged
and folded away, leaving what you have not dealt with yet. Same screen, same
keystroke flow.

```
   today                              with peel
   ─────                              ─────────
   hunk      → read the diff          peel  → read it, stage it, comment on it
   git add -p → decide again
   claude     → paste your notes      claude → peel comment list --json
```

The second thing it does: comments you leave while reading are stored where
Claude Code can read them. You review, you type notes into the diff, you quit,
you tell Claude "address my review comments" — and it pulls them itself. No
copy-paste.

---

## 2. Why build instead of install

Six existing tools were checked on 2026-07-29. Every one of them is read-only,
except the one that can't review properly.

| Tool | view diff | PRs | comments→agent | AI walkthrough | **stage hunks** | **stage files** | runtime |
|---|---|---|---|---|---|---|---|
| **hunk** 0.17 | ✅ | ❌ | ✅ session CLI | notes only | ❌ | ❌ | binary |
| **difit** | ✅ | ✅ `--pr` | ✅ copy-prompt + skill | via skill | ❌ | ❌ | Node ≥21 |
| **diffity** | ✅ | ✅ PR URL | ✅ `/diffity-resolve` | ✅ `/diffity-tour` | ❌ | ❌ | Node |
| **revdiff** | ✅ | ~ via stdin | ✅ annotations→stdout | ✅ CC plugin | ❌ | ❌ | Go binary |
| **codiff** | ✅ | ✅ `codiff pr 75` | ✅ | ✅ `-w` | ❌ | ✅ file only | Electron, macOS |
| **critique** | ✅ | ❌ | ❌ | ✅ | ✅ **by ID** | ✅ | Bun |

```
        review + agent hookup                staging
   ┌───────────────────────────────┐   ┌──────────────────┐
   │  hunk   difit   diffity       │   │                  │
   │  revdiff   codiff             │   │    critique      │
   └───────────────────────────────┘   └──────────────────┘
                        ↑                    ↑
                        └────── peel ────────┘
```

The one tool that writes to the git index (`critique`) is the weakest reviewer
and needs Bun. The good reviewers never touch the index. That gap is the entire
reason this exists — if a tool ships staging inside a review UI before this is
built, abandon the build and use that instead.

The **stage hunks** column is what the survey asked about, and peel deliberately
answers it with "no" — see the staging-granularity decision in §3.

---

## 3. Decisions

Settled 2026-07-29. Each of these was a real fork; recording the reasoning so
it doesn't get relitigated.

| Decision | Choice | Why |
|---|---|---|
| **Name** | `peel` | Binary `peel`, module `github.com/ziadalzarka/peel`, store `.git/peel/` |
| **Form factor** | Terminal TUI | Stays in the terminal, works over ssh, ~30ms start. Browser UI was the alternative — rejected as a context switch |
| **Language** | Go + bubbletea/lipgloss | Go 1.26.4 already installed. One static ~10MB binary, no runtime. `revdiff` proves the shape works |
| **Diff layout** | Unified default, `\` toggles side-by-side | Unified matches `git diff` and fits a narrow terminal; side-by-side for spotting edits inside a long line |
| **A Markdown file is drawn to be read** | an added line in a `.md`, `.markdown`, `.mkd` or `.mdown` file gets a green `│` where the `+` goes and no green background; a removed line keeps its red. Headings and bold text are bold, italics italic, link text underlined with the address dimmed, a heading's own `#` marks and table pipes dimmed | Added 2026-09-15. A change to a doc is mostly whole paragraphs of new text, and a green background under every line of it made the words themselves hard to read. The bar still says the line is new, in the column the `+` used to, without colouring the text. Removed lines keep the red because a reader has to notice what was taken out. The styling comes from a small lexer of peel's own rather than chroma's Markdown one, which needs a newline at the end of the line and a space before emphasis, and a diff line gives it neither. A heading's `#` marks are dimmed apart from its words, which is as far as the six levels can be told apart: a terminal draws every cell at one size, and the VT100 double-height escapes that could change that are per-line and would change how many cells a line holds, which the pane widths and the split layout are measured in. It works one line at a time like the rest of the highlighting, so it styles only what fits on one line: a heading, emphasis, a link, a table row. Outside a drawn table it only adds colour and never adds or removes a character, since the diff has to show the file as it is |
| **Markdown tables are drawn, code blocks are coloured** | a run of table rows becomes `│ cell │ cell │` with every column padded to one width, the `---` row replaced by a `├───┼───┤` rule, and a `┌───┬───┐` and `└───┴───┘` closing it top and bottom; a line inside a ``` block is coloured as the language the block names, and Markdown styling stops at it | Added 2026-09-16. A pipe table is written to be parsed, not read: the cells of a column start at a different place on every row, so a reviewer counts pipes to find the one they want. Drawing it puts them in a column. The rewrite of a row is kept to the pipes and the padding — no cell loses or gains a character. The top and bottom rules are the one thing peel puts on screen that stands for no line of the file: `RowTableEdge`, which carries no line number, is never a cursor stop, and takes no comment. Every other row of a hunk body is still one line of the file, which is what the cursor, a note and a staged hunk are all addressed by. Both features need the lines around the one being drawn, which one-line-at-a-time highlighting cannot see, so the layout is worked out once per hunk when the document is built rather than per frame. The ``` lines are followed down the old side and the new side separately, so `-```sql` over `+```go` is two blocks and not one opened and closed; table columns are measured across both sides together, so a rewritten row lines up under the one it replaced, and in the split layout a table that only one side has is bordered only on that side. A run of rows with no `---` among it — a hunk that starts in the middle of a table — is left as it was written |
| **Staging granularity** | **one whole hunk, and whole files** | Revised 2026-09-04. Whole files only from 2026-07-30, after a patch engine that staged selected hunks *and selected lines* was built and removed. The line half is what carried the risk: a hunk rebuilt from a set of line indexes, unselected lines demoted to context or dropped depending on which side the tree was on, and all of it rebased onto a tree that had moved — to split a file the way `git add -p` already splits it. A whole hunk is none of that. It is what git printed, applied as git printed it, with nothing recomputed but the new side's start line, against an index that is the old side of the diff peel is already reading. The hunk is what the unshifted key stages, because it is the size a diff is read in: a file holding one change to keep and one to think about is otherwise a file left open to be read a second time. The file is a press of shift, or the same key twice. Below a hunk is still `git add -p` |
| **Staging mechanism** | `git add` / `git restore --staged` per path; `git apply --cached` for one hunk | Everything whole-file needs no patch at all, and gets a rename half, a binary file, a deletion and CRLF right because that is `git add`'s job. The hunk path generates exactly one patch — one hunk, forwards, into the index — and is the only place peel generates one. What that keeps out is as much as what it does: no line selection, no reverse apply (unstaging is whole-file), and no intent-to-add dance, since an untracked file is refused rather than escalated with `git add -N` behind a keypress that said nothing about it |
| **Staged files fold away** | staging the last of a file's work collapses it, moves to the next file with work still out of the index, in every mode; `space` reopens it | The list left open is the list still to review, so the diff shrinks as the pass goes on, and the one key that ends a file also starts the next. Collapsing is display only — `space` reads a staged file back without touching the index. Revised 2026-08-04, reversed 2026-08-20, put back 2026-10-01, and reversed again 2026-11-16: the move goes by the index again, in every mode — the working tree, `--rev` and a pull request, file or hunk. Going by the fold passed over files folded with work left in them, which left unstaged work behind the pass. The reviewer who wants the fold rule can have it — see the row below |
| **Where the cursor goes next is a setting** | `peel.afterStage` and `peel.afterFold`, each `next-unstaged`, `next-open` or `stay`; both default to `next-unstaged` | Added 2026-08-20. Reversing the 2026-08-04 rule is right for the pass peel is built around and wrong for at least two others — reviewing a branch somebody else has already staged in pieces, and reading a diff with no intention of staging at all — and neither of those is a reviewer peel should make choose a different tool. The two keys are set apart because they are not the same pass: `s` walks the index down, `space` only walks the diff. `stay` exists because the third answer to "where next" is "nowhere, I will say" — a review read out of order, where every jump peel makes is a jump back. It is git config, like `peel.open`, so it is set once for every repository; unlike `peel.open` it is read at startup rather than on the keypress, since `s` draws before it asks git anything and a config read there would be the one thing the press waited for. An unparseable value keeps the default and says which key it was, rather than costing a pass over a typo only fixable by leaving |
| **Folding is the same decision without the index** | `space` folds a file away and moves on exactly as staging it does, by its own setting | Not every file read is a file to stage — a working tree has files you have looked at and left alone. Folding is how a pass records what has been read, so it moves on the way staging does. Where there is no index to move by, `next-unstaged` reads as `next-open`. A `--rev` session or a pull request goes by what is marked viewed, which is its index — see the row below |
| **In a pull request, `s` marks the file viewed** | the same keys as staging — `s`, `S`, `u`, `a`, `U`, `z` — write a list of viewed hunks in the pull request's review file instead of the index; the screen reads it as the staged side, so a viewed file folds, gets a `✓` in the tree and counts toward `N/M viewed` in the header | Added 2026-09-23. A pull request was read-only, so the only record of a pass was the fold, and a fold is where a file is on screen, not whether it has been read: folding a file to get it out of the way marked it done, and reopening the pull request after a push showed nothing about which of the new changes had been read. GitHub's own "viewed" box is the reference, down to a push reopening what changed. Reusing staging rather than adding keys means the pass is the same pass in both modes — the fold, the move, hunk mode, the two halves, undo — and the only thing that changes is where the write goes and the words on screen. Each hunk is named by its file, its lines and how many identical hunks come before it in that file, not by its position, so a push that touches one hunk leaves the others viewed wherever they have moved to, and a hunk that was rewritten comes back to read. A file with no hunks — a binary, a rename, a mode change — is named by what the diff says about it. Both halves are the same pull request diff split in two, so a viewed hunk keeps its line numbers rather than being renumbered the way staging one renumbers the index. `space` stays display only: folding is a separate decision from marking viewed. A pull request opens with its viewed files folded, and a file viewed in part opens on what is left to view even if it was folded by hand, since a push may have brought that part back |
| **A pull request's description opens the review** | above the first file, under a `description` heading naming the base and head branches, drawn through the Markdown renderer; `space` on the heading folds it, and the fold is kept in the review's view | Added 2026-09-23. The description is where the author says what the change is for, and reading a diff without it means reading it twice. It is drawn the way a Markdown file in the diff is, so tables, code blocks and headings look the same in both. Template comments (`<!-- -->`) are dropped, carriage returns are removed, runs of blank lines are collapsed to one, and prose is wrapped to the pane, since a description is written for a browser rather than a terminal; code, tables and the ``` lines around a code block are left whole. It is not part of the diff, so it cannot be marked viewed or commented on, and a description that is nothing but template is not drawn |
| **Moving on scrolls only when it has to** | the cursor lands on the next file below the pass stops on, either way; the window moves only when that file is off screen, and then far enough to bring its first twelve rows in rather than its header to the first row | Revised 2026-08-05. Folding a file pulls everything under it up, so the file the pass carries on with is usually already in front of the reviewer — and opening the window on it anyway scrolled the diff around it away to show something that was on screen the whole time. Once the window does have to move, stopping at the top of the file is the same mistake in the other direction: the file fills the window, and what the reviewer had just read is gone. Twelve rows is a header and the start of the first hunk, which is enough to carry on reading with and leaves what came before still above it — where scrolling there by hand would have left it. The file jumps, `opt+↓`/`opt+↑`, still open the window on the file: there the jump is the whole point of the keypress, and nothing was being read around it |
| **A part-staged file reads as two halves** | a heading rules across the pane above each one — `staged · already in the index` and `unstaged · not in the index yet` — and the index's half opens folded, `space` on the heading showing it | Added 2026-08-05. git can put one file in both places at once, and peel drew the two changes as one run of hunks with the word `index` or `worktree` at the end of each hunk header. Fifty green `+` lines that are already staged, then four that are not, read as one change of fifty-four: the new work is at the bottom of something that looks reviewed, and nothing on screen says where the reviewed part stopped. The heading is a break rather than a label because that is the actual question — where does one change end — and the fold answers it by removing the reviewed half from the pass, which is the same rule `s` follows on a whole file. Only a file in both places at once is headed at all: a file whose changes are all in one place has one half, and a heading over the only change there is names nothing to tell it from — the `staged` rule over a file already marked `✓` was a line to read with nothing to read it for, and once its fold was remembered it could hide the file's whole diff behind itself. The file header carries the split too (`index +47 -0  worktree +4 -0`), since a folded file shows nothing else |
| **The code a hunk left out can be read in** | a `▴`/`▾` row at each end of every run of unchanged code the diff skipped, saying how much is hidden; `space` reads twenty more lines in, and they join the hunk rather than becoming one | Added 2026-08-05. Three lines of context is what `git diff` prints, not what a reviewer needs to answer the question a hunk raises — whether the early return above it already covers the case, what the signature it is inside actually takes, where the lock was taken twenty lines up. Every reviewer's workaround is to leave peel and open the file, which is the review leaving the tool. GitHub's expander is the reference, down to the arrow saying which way the code will arrive. The lines are merged into the hunk's own, head or tail, because everything that already works on a hunk's lines then keeps working on them unchanged — the cursor, a note and its anchor, the split layout's pairing, a marked run — where a row kind of their own would need every one of those again. The hunk's ID stays the four range numbers of the hunk git printed, so what the CLI and an agent address does not move because somebody pressed space. The code is read out of the file the diff was measured against rather than asked of git as a wider diff: `--unified=<n>` re-runs the diff and lets git re-split and re-number the hunks, which would change hunk IDs under a review in progress, and it still could not say how much code follows the last hunk — only the file itself knows where it ends. A part-staged file is read twice, the index's copy for the staged half and the disk's for the rest, for the same reason a note records which of the two it was written against. A pull request's files are not in this working tree — the local files those paths name are other files entirely — so they are read from the code host instead, one request per file for the file as the commit the pull request ends on has it, which is the copy its hunks are numbered against. Revised 2026-09-17: a pull request was not read at all, which left the one review where opening the file yourself is not an option with the three lines git printed. A file the pull request deletes is not there to read, a pull request whose head commit is unknown has nowhere to read any of them from, and a request that fails costs that one file its rows and nothing else. The requests go out behind the first frame and the answers are kept for as long as the review is open: the file at a commit is the same file every time. Twenty lines a press, and a run of twenty or fewer is one row that finishes it rather than two rows and two presses. What has been read in is recorded against the hunk it was read from and the direction it grew, not against the run's position among the others: peel re-reads the repository while the review is open, and counting the runs meant a change arriving anywhere above renumbered every run below it, so code opened at the bottom of a file reappeared around whichever run had taken its number. Naming the pair of hunks either side would lose it instead, since a change landing between them splits the run in two. Hanging it off the one hunk it was read towards survives both, and a hunk rewritten under it has a new ID, so what was read around it reads as closed rather than as another hunk's |
| **A note can be about a run of lines** | `shift+↓`/`shift+↑` mark a run of lines inside one hunk; `endLine` on the comment, which hangs under the last line of the run | Added 2026-08-05. Half of what a review has to say is about several lines at once — a loop and the condition above it, three lines that should have been one call — and a note left on the first of them is a note whose extent the reader has to guess. The run is marked with the same arrow that was already moving the cursor, so marking is the reading; and it is let go of by carrying on rather than dismissed, since every key except the one that writes the note is the reviewer moving on, and a run still marked behind them is a note about to land on lines they had stopped looking at. It stays inside one hunk because a range is a claim about the lines between its two ends, and between one hunk and the next those are lines the diff never put on screen. The note hangs off the last line of the run rather than the first, since a note in the middle of what it covers reads as a note about the one line above it. Both ends are numbered against one side of the diff — the code arriving or the code leaving, not both — and the side is the one the run reaches: a run that takes in an addition is a note about the code arriving however it started, because marking a removal and the lines that replaced it is reading a replacement. Every line of the run follows its code the way a single line does, not just its two ends, so a run whose far end was rewritten, or that has had code put into or taken out of the middle of it, reads as outdated rather than as a range over code nobody read |
| **A note can be rewritten** | `e` on a note of the reviewer's own opens the editor in that note's place, holding what it says; saving replaces the body and nothing else | Added 2026-08-05. Every other way of fixing a typo in a note is delete-and-write-again, which loses the note's anchor and its place in the review to change a word. The editor stands where the note stands rather than under it, since the old text and the new one on screen together is the same note twice with one of them already wrong, and it follows the note rather than the note's line number — an outdated note is drawn on its nearest line or under its file, and placing its editor by number would open it down in the diff against code the note was never about. Only the body is written: the blob, the line and the run are what the note is *about*, and re-freezing the file here would quietly move a note about reviewed code on to whatever that line holds now. An empty editor is not a delete — `D` names what it removes before removing it, where a note lost to ctrl+u would go without a word. And only the reviewer's own: anyone else's note is signed with their name, so a rewrite would put the reviewer's words behind that name, marked as theirs in what `C` hands over and inside the group `X` clears |
| **A note records which diff it is numbered against** | `origin`: `index` or `worktree`, on the comment | Added 2026-08-05. The two halves of a part-staged file are measured against different files, so both have a line 12 and they are not the same line. Anchoring on `file:line:side` alone put every note written on the working tree onto whatever the index happened to hold at that number — several lines away, in code the reviewer had not been reading. The old anchor is not narrowed, it is completed: a note with no origin is one written before the distinction existed, and still lands where it always did |
| **A note is anchored to the file, not to a number in it** | `blob`: the git object the note's line counts lines in, frozen when the note is written. Where that line is now is `git diff` between that blob and the file as it stands | Added 2026-08-05. peel reviews a working tree an editor and an agent both write to while the review is open, so the code under a note moves and the note does not: two lines added above line 42 left the note hanging on whatever slid into 42, silently, reading as a review of code nobody had reviewed. GitHub never loses a line because a review comment there is pinned to a commit — `original_commit_id` plus `original_line` — and re-found by diffing that commit against head. A working tree has no commit to name, so peel makes the missing half: `git hash-object -w` freezes the content, and the note's number becomes a number *in that*. Finding it again is then git's own diff rather than a search for something that looks similar, which is what makes it exact where a text search has to guess — twenty identical `}` included |
| **A note follows its file across the index** | `origin` is worked out on every read: a note whose half of the file the review no longer draws moves to the half it does, and is measured against that copy | Added 2026-09-01. Staging a file moves its change out of the working tree and into the index, and unstaging moves it back — neither rewrites a line. But a note is numbered against one of the two halves, and pressing `s` or `u` takes that half off the screen and puts the same code on the other one under different numbering. Left where it was written, the note was measured against a copy that no longer held it and came back **outdated** — the reviewer's own decision, on unchanged code, reading as "this was rewritten out from under you". What says a note has been carried across is that its half is no longer drawn while the other one is, which is exactly what staging a whole file does and what an edit never does: a line rewritten under a note leaves both halves on screen, and outdated is the right answer there. The content is asked only to stop a move that would lose the note — a half nobody drew, an agent naming the index on a file nobody staged, is not somewhere a note came from |
| **A note whose code is gone stays beside where its code was** | `outdated`, worked out on every read, with `nearestLine`: the line in the file as it is now closest to where that code was. The note is drawn on that line, still marked outdated and still saying the line it was written on; only a note whose nearest line is not in the diff is drawn under its file | Revised 2026-09-18. Drawing an outdated note under its file took it away from the code it was about, and the usual reason for code to be rewritten under a note is that someone acted on the note — so the notes most worth reading next to the change were the ones moved furthest from it, and an agent's answer, written on the new code, sat on a line while the note it answered sat at the bottom of the file. The nearest line comes from the same diff that says the note is outdated, so it is still git's answer and not a search for similar text: a line inside a rewritten block goes to the same place in the block that replaced it (or its last line, when the new block is shorter), a deleted line goes to the line just before the gap, and a run goes to where its last line is now. The number it was written on is kept and shown, and the note keeps saying `outdated`, so nothing reads it as a note about the new code. A note written from an outdated one goes on its nearest line, which is how an answer ends up next to what it answers. From 2026-08-05 to 2026-09-18 the note claimed no line and was drawn under its file, copying GitHub, which nulls `position` on a comment whose mapping fails and never moves it. What that got right is kept: the number is never moved, so `line` is still where the note was written, and the CLI still says `(outdated)` and sets `"outdated": true`, because what an agent does with a line number is go and edit that line. What changed is only which row the note is drawn under |
| **A resolved note folds to its first line** | `x` draws a resolved note as one row — its first line, struck through, with ` …` where there was more; `space` on any note folds or unfolds that note; `x` reopening it opens it again | Added 2026-09-15. A resolved note is done with, but it kept every line it was written with, so a file worked through with an agent filled with struck-through text that had to be scrolled past to reach what is still open. Folding keeps the note on its line — it is still what the thread is answering, and `C` still copies it — and takes back the room. `space` is the fold key everywhere else, and on a note row it acts on the note alone, never on the file the note is in: the cursor is on the note, so the question is about the note. What `space` chose lasts for the session and is not written down, and `x` drops it, so resolving or reopening always draws the note the way its new state is drawn |
| **Losing a note leaves the cursor beside it** | `D` puts the cursor back on the line the note was written on; a note that hangs off no line puts it on the note under it in the stack, then the one over it | Added 2026-08-20. A note with no line is drawn under its file, and the notes in that position stack one on the next with the end of the file's diff above them — so falling back to the row a note was drawn under sent the reviewer to the last line of a diff the note was never about. Deleting outdated notes is a list worked down, and after every press the next one was a scroll back up the file away. The stack is the anchor where the code is not: the note under it is the nearest thing it was next to, the one over it closes the other end, and a note alone under its file still falls back to the row it was drawn under, which is where the reviewer was looking anyway |
| **A note whose file has left the diff is still drawn** | a header of its own at the foot of the diff, `not in this change` where the counts go, with the notes under it | Added 2026-08-19. A file's changes can be committed, stashed or put back while a note on them is still in the review, and the note is then anchored to a file the session does not hold: no line to hang off, no hunk, not even a header to fall through to. It was drawn nowhere at all — while the store kept it, `C` handed it to an agent, and `x` and `D` act on a row, so the one note the reviewer could not see was also the one they could not resolve or delete; and it came back the moment the file changed again, onto whatever had taken its number. So the file is drawn anyway, with a header pointing at no diff, which is the thing being said: what the note was about is not in the change any more. There is nothing under it to stage, so `s` says that rather than reporting a staging that stages nothing, and the file pane leaves the counts off rather than showing `+0 -0`, which reads as a change that came to nothing. What `C` hands over carries the same warning in words, since which of committed, stashed or put back it was decides whether the line number still names the same code, and peel cannot tell those apart from here |
| **`C` copies a line's notes as one thread** | each commented line is named once, with every note hanging off it listed under it in the order written, each saying who wrote it; a thread is copied when it holds an open note of the reviewer's own, and then copied whole | Added 2026-09-15. One block per note named a line again for every note on it, and left the agent's notes out even where the reviewer had answered one, so the paste lost half of the conversation it was asking an agent to pick up. A thread is what the diff already draws together — the notes hanging off the same line of the same side and half — so a note on a run is in the thread of the run's last line, and the anchor covers the run. An open note of the reviewer's is what makes a thread work still to do: a thread only others wrote in, or one whose notes of the reviewer's are all resolved, stays behind. Inside a thread that is copied, a resolved note goes too, marked `(resolved)`, since it is what the open note is answering and an agent reading it unmarked would do it again |
| **A note is drawn under the code it is about** | side by side, a note hangs under the half of the row that holds its line — the new side, or the old side for a note on a line the change took away — and is wrapped to that half | Added 2026-08-05. Drawn across the pane, every note started in the old side's column, so a note about the code arriving read as a note about the code leaving: the column a note starts in is the one thing on screen saying which side it is about, and for almost every note it was saying the wrong one. Hanging it under the half that holds its line says it without a word, and it is the same rule the anchor already follows — the new side for an addition and for context, the old side for a removal, where the new side holds either the line that replaced it or nothing at all. A note about the file rather than about a line of it still rules across the pane, since the header it hangs off does. The editor opens in that half too, sized to it: the point of writing in the diff is that the note stands where it will be read, and an editor drawn across the pane would move on being saved. The text is wrapped to the half rather than to the pane, or every note long enough to wrap would be cut off at the divider instead |
| **peel's objects are held by refs, and let go with the note** | one `refs/peel/anchors/<blob>` per snapshot; the ref set is made equal to the blobs the stored notes name after every write | Added 2026-08-05. A blob nothing points at is what `git gc` exists to delete, so an unreferenced snapshot is an anchor that rots — the same bug arriving later and harder to explain. One ref per blob fixes that and is also the whole cleanup story, in the same mechanism: what peel costs the repository is one blob per file version somebody commented on, deduplicated by content, and removing the last note naming one drops the ref and hands the object straight back. peel never runs `gc` in someone else's repository; it only stops holding on. Reading a review writes nothing at all — the working tree is compared by streaming the blob to a temporary file, because follow mode re-reads continuously and hashing on every read would litter the repository being reviewed. The refs sit outside `refs/heads` and `refs/tags`, so `status`, `branch`, `tag`, `log --all` and a default `push` never see them |
| **A file changed after it was staged opens again** | a fold made by staging reopens on the reload that finds working-tree changes in it; a fold made by `space` does not | Added 2026-08-05. Staging says "done with this file" about the changes that went into the index and nothing about the ones that arrive afterwards — and a `✓` in the tree is the one place a change can hide from a pass, since the pass skips what is folded. What opens is the new work alone: the index's half stays folded, so the file shows exactly what arrived. A file put away with `space` was put away deliberately and stays that way, which is the difference between the two keys that otherwise do the same thing |
| **Folds persist** | JSON at `.git/peel/folds.json`, per target | A pass through a large diff rarely finishes in one sitting, and reopening to a diff that has forgotten every file already read starts the pass again. Folds of files no longer in the diff are dropped, so the next change to a file is not hidden by a fold left from the last one |
| **Changes are drawn before they are written** | optimistic, with rollback: the screen moves on the keypress, git is asked behind it | Added 2026-07-30. A stage is `git add` plus a full re-read — 50ms in a small repository, several hundred in a large one — and the answer is never in doubt, only slow. Waiting for it before redrawing makes a decision that has already been made look like peel thinking about it, and staging is a key pressed file after file. The guess is arithmetic on the two diffs — sides swapped for a whole file, one hunk moved across and everything it renumbers renumbered for a hunk — and never a patch: the re-read behind it stays authoritative, and a write that fails restores the screen it was drawn over. Two rules keep the guess from being seen: writes are queued, so peel's own git calls cannot race for the index lock, and a read-back landing while another write is out is dropped rather than undrawing it. `q` waits for the writes it has already reported |
| **The files behind the diff are re-read only where they moved** | a copy is named by the path and the diff standing between HEAD and it; a read-back hands back every copy it already holds under that name, reads the rest several at a time, and leaves the screen alone when it turned nothing up | Added 2026-08-27. Every change used to drop the copies and read them all again — a file read per side, a `git cat-file` per part-staged one, one after another — so staging one file among three hundred cost a pass over the whole repository, and every row offering to read more code, on every file, went off the screen and came back a third of a second later on each `s`. What a copy holds is decided by HEAD and the diff on top of it, so two reads with the same name are the same bytes and the second one is not made; it is what peel already assumes when it drops a reload whose fingerprint has not moved. A file staged whole keeps the copy read off the disk for it, since `git add` puts exactly the disk's content into the index. The copies are left up while the read goes out rather than taken down first, so the file that moved is the only one that can be a moment behind, and it is the file that has just been dealt with |
| **What `s` stages is a mode, not a second key** | `s` takes the whole file, `S` switches it to the hunk and back, and `peel.stageMode` is which one a review opens in; the file with nothing written | Added 2026-09-04, with hunk staging, as two settings naming a key each; replaced the same day by one key and a mode. Which size to stage in is not a fact about peel, it is which pass the reviewer is on — a review that reads whole files stages whole files, one that goes hunk by hunk goes hunk by hunk — and it is one decision about the pass rather than a decision at every file, which is what makes it a mode. Two keys said the same thing worse: the unshifted one had to be argued over, the other sat under a finger that never wanted it, and a reviewer who wanted them the other way round had to find a setting to say so. One key and a switch gives both passes the same key and costs one press to change your mind about a file. Nothing else in the keymap is a setting — the rest is the same review everywhere — and the footer and the help screen name what `s` takes now, since a mode nobody can see is a mode that stages the wrong thing. `s` twice inside 300ms, in the same file, still means the file: it is the whole file without leaving the mode the pass is in, and the window is short enough that reading a hunk between presses can never be one — nobody reads a hunk in a third of a second. A file whose work is one hunk is staged as the file, since that is what staging its only hunk comes to, and `git add` is what a deletion, a mode change, an untracked path and a missing trailing newline all need |
| **What `o` opens a file with** | git config: `peel.open` for everything, `peel.open.<extension>` to override it for one kind of file, the desktop opener when neither is set | Added 2026-07-31. The desktop opener is the right default and the wrong answer for source: a repository is mostly code, which belongs in the editor, and mostly-not-code — a screenshot, a PDF, a `.md` worth reading rendered — which belongs to whatever the desktop already sends it to. One command for the whole tree cannot be both, so the setting is per extension with a fallback under it. It lives in git config rather than a config file of peel's own because peel has no config file and does not want one: git config is already per-user with a per-repository override, already in the reviewer's dotfiles, and already something peel shells out to. Read on each `o` rather than at startup, so changing it lands in the session already open. Split on spaces, not run through a shell — `open -a Marked` works, `cmd && other` does not, and nothing in a config value reaches a shell |
| **Agent → index** | **Read-only. No flag, no escape hatch** | Claude Code can already run `git add` directly, so `peel hunks add` adds no capability — only a way for things to enter the index unreviewed |
| **Comment store** | JSON at `.git/peel/comments.json` for the working tree | Per-repo, survives restarts, invisible to `git status`, readable with no daemon running |
| **A review is filed by what it is about, not by where it was read** | the working tree's state stays in `.git/peel/`; a pull request's — notes, folds, view and cached narrative together — is one file at `$PEEL_STATE_DIR`/`$XDG_STATE_HOME/peel`/`~/.local/state/peel` + `reviews/<provider>/<owner>/<repo>/<number>.json` | Added 2026-08-06. A working tree is a property of the checkout and means nothing in another one, so `.git/peel` is exactly right for it. A pull request is the opposite: #412 is the same pull request from every worktree and every clone, and keeping its review inside whichever one happened to be open put the notes in the one place they could not be read back from anywhere else — a second worktree opened the same pull request with an empty review, and the pass started again. Filing it under the pull request is what makes the review portable, and the same fact is what lets peel review one with no repository around it at all. One file per review rather than one shared file keyed by target: a review is a thing you delete, inspect or copy as a unit, the path says which pull request it holds without opening it, and two reviews being read at once do not queue behind each other's lock. State rather than cache — these are notes nothing can regenerate — so it is the XDG state directory and not the cache directory the release check uses, and it is the same path on every platform so a review is findable without knowing which one wrote it. Notes stranded in a checkout by an older build are moved into the pull request's file the next time it is opened from that checkout, which is the one moment peel can see both |
| **Reviewing a pull request needs no repository** | `peel --pr owner/repo#412` runs anywhere; `Open` no longer fails without a git directory, and the sessions that need one say so when they are asked for | Added 2026-08-06. Nothing about reviewing a pull request is local: the diff is the host's, the review is filed under the pull request, anchors are off in that mode, and marking a file viewed writes the review file rather than an index. The requirement was `Open`'s alone, and holding it there meant a pull request could not be read from a scratch directory or from outside the clone. A bare number still resolves against the repository you are standing in, since that is what `gh` reads it against |
| **Every note is signed with a name** | a comment carries its author's name. The review UI signs with `peel.author` from git config, else the gh login — saved to the global `peel.author` once found — else `$USER`. The CLI signs with `--author`, and `unknown` without it. `A` hides every note not signed by the reviewer, `X` clears them, `peel comment clear --author <name>` clears one author's from the CLI | Added 2026-07-30 as two fixed authors, `user` and `agent`. Revised 2026-09-15: two fixed labels could not say which agent or which person wrote a note. The split `A` and `X` act on is the reviewer against everyone else rather than a list of kinds, because what matters is whether a note is the reviewer's to lose. Only the reviewer's notes are irreplaceable. Nothing anyone else writes can overwrite one — `add` only ever appends — so deleting is the only way to lose one, and everyone else's notes are removable as a group without a key that can reach a note the reviewer wrote. A note signed `user` from before names is still the reviewer's; one signed `agent` is someone else's. The CLI does not guess: an agent that leaves out `--author` signs `unknown`, which is still not the reviewer's, rather than putting the reviewer's name on words they did not write. The gh login is written to git config the first time it is found, so gh is asked once rather than on every review |
| **A pull request's own comments come in when it is opened** | opening a pull request reads its review threads through `gh api graphql` and keeps them in its review as notes signed with each reviewer's login and marked `remote`; a thread resolved there comes in resolved, and an outdated one does not come in | Added 2026-09-15. A review of a pull request other people had already commented on started with no sight of what they said, so the same point got made twice. The comments are copied into the review rather than read live, so everything that works on a note works on them — `A` hides them with everyone else's, `X` deletes them, `x` resolves them, `space` folds them — and they are read again on every open. The review file records which comments it has taken in and whether each was resolved, so a comment deleted here does not come back, a resolve made here is not undone by a pull request that has not changed, and a thread resolved there since the last open comes in resolved. A comment that has gone from the pull request, or become outdated there, is taken out. They are never posted back: `P` sends only notes written here, `e` does not rewrite them, and a note `P` already posted is recognised by its file, line and text and not taken in a second time. A read that fails is reported and the review opens anyway, since the notes already written matter more than the ones that could not be fetched. Nothing is written to the pull request |
| **Hiding everyone else's notes persists** | JSON at `.git/peel/view.json`, per target | Added 2026-08-05. `A` is a decision about what is worth looking at, and folds already establish that such a decision outlives the process: a diff read without the agent's notes had them back on the next run, which is the same startle as a pass that has forgotten every file already read. It is kept out of `folds.json` because it is not the same kind of record — a fold says what has been read and is dropped when the file leaves the diff, a view says what the diff is filtered down to and has nothing to go stale against. A review with no notes but the reviewer's in it opens plain whatever is written down: there is nothing to take out, and `A` says as much rather than lifting a filter, so honouring one would leave a header claiming notes are hidden and no key to disagree with it. Follow mode lifts the filter for the same reason once a re-read finds nobody else's notes left. Revised 2026-09-15 to cover every note not signed by the reviewer; the key is still `agentCommentsHidden`, so a view file written before reads the same |
| **Agent hookup** | CLI + `SKILL.md` | Agent pulls on demand. Deliberately *not* hunk's live-daemon model — see §6 |
| **Walkthrough** | pluggable CLI providers: `claude -p` or `codex exec` | Reuses existing Claude Code or Codex auth. Claude stays the default; `--provider` selects explicitly |
| **Walkthrough shape** | grouped, numbered steps in reading order | A reviewer wants to be walked through the changed code, not handed a summary of the changeset they can already see |
| **Walkthrough is parsed, not printed** | steps → files → explanation, parsed out of the markdown | A wall of markdown is something you read *about* the change. Parsing markdown rather than demanding JSON keeps `peel walkthrough` useful as prose |
| **Walkthrough is the diff, not a pane** | the steps reorder the files and each explanation sits above the files it covers | A separate pane is a map you read and then leave; the same notes inside the diff are read *with* the code they describe, and there is one thing to navigate instead of two |
| **Every changed file lands in a group** | leftovers collected under "Not grouped" | The order is the reviewer's map of the change. A file the model forgot to mention would otherwise be a file the reviewer never learns to read |
| **The file pane is a tree** | directories with their files under them, drawn only — no key enters it, folds it, or moves in it | Added 2026-08-03. A flat list of paths answers "what changed" and not "where", and it answers it badly: at 14 to 30 columns every path is shortened from the left, so a screen of `…tui/model.go` spends its width on the directories and truncates the one segment that identifies the file. The tree spends the width once per directory instead of once per file, which is what leaves room for whole file names. Rows stay in the document's order, so the pane still reads top to bottom with the diff and a walkthrough's ordering survives; a directory takes the position of the first file inside it. A directory with one way down is joined onto what is below it — `internal/tui`, not two rows and an indent — since a level that only ever leads to one place costs a row and says nothing. It stays display-only for the same reason the pane has never been enterable: the cursor lives in the diff, and a second place to be would double every navigation key. A directory carries the state of the files under it, `✓` once every one of them is staged, which is the one thing a tree can say that a list cannot — drawn dim, and part-way as `·` rather than the file's `●`, since a tree is mostly directories and the state colours belong to the rows that are actually staged or half-staged (revised 2026-08-05) |
| **Long lines** | **scroll sideways, never wrap** | Added 2026-07-30. Every row renders to exactly one terminal line, and the cursor, the window and the file pane beside it all count in rows — wrapping would make one document row several screen rows and put that arithmetic wrong everywhere. A horizontal offset leaves it untouched: the same rows are on screen, further along. `h`/`l` slide the code, `0`/`$` reach the ends |
| **The gutter does not scroll** | line numbers and the `+`/`-` origin stay pinned; only the code slides | What a row scrolled out to column 90 still has to say is which line it is and whether it was added. A row that has lost both is unreadable long before its tail is worth reaching |
| **Follow mode** | on by default; `f` toggles, `--no-watch` opts out; a check is applied when the diff or the notes on it have changed | The common case is reviewing while an agent or editor is still changing the working tree. Revised 2026-09-15: a check whose diff had not changed was dropped even when the notes had, so a note an agent left with `peel comment add` — which writes the store and no file — did not appear until the code next changed or `r` was pressed. The notes were already read on every check; now they are compared as well |
| **Review base** | `--rev <ref>` moves the base, never the far side | Added 2026-07-30. "Everything since HEAD~2" is one diff of the last two commits plus the uncommitted work on top, not a commit range: the side being reviewed is the working tree in every mode peel has. The base is resolved to a hash once, so a commit landing mid-session cannot move it |
| **`--rev` marks viewed instead of staging** | any base behind HEAD writes viewed hunks to `.git/peel/viewed.json`, the way a pull request writes them to its review file | Changed 2026-11-16; it was read-only before. HEAD is the only base staging means anything against: a file whose change is part committed cannot be `git add`ed into the shape on screen. But a pass through a long branch still needs a record of what has been read, and the pull request's viewed list is exactly that record without the index. Hunks are named by their content, as in a pull request, so the list is shared across bases: a hunk viewed under `--rev main` is still viewed under `--rev HEAD~3` if it is the same change, and an edit brings it back to read. `--rev HEAD` resolves to the working-tree session, which stages as usual |
| **`--rev` comments target the working tree** | same scope as a plain `peel` | Moving the base changes how far back the diff reaches, not which code the notes are about. Scoping them to the base would hide them from `peel comment list` and from the agent that has to address them |
| **PR mode** | shell out to `gh` | No auth code to own |
| **PR comments** | Local store + explicit `peel pr submit`, or `P` in the UI | Reviewing a PR never writes to GitHub. Posting is a separate, confirmed operation |
| **Posting from the UI** | `P`: a summary, then `a`/`r`/`c` for what the review does, and that choice sends it | Revised 2026-11-18: a note on a whole file is posted as a GitHub file comment instead of being left behind. A request for changes whose only note was on a file was refused as empty. GitHub's create-review call takes only notes on lines, so a review with a file note is created pending, each file note is added with GraphQL's `addPullRequestReviewThread` and `subjectType: FILE`, and the review is then submitted. If any step after the first fails, the pending review is deleted, so nothing half-made is left on the pull request. A review with only line notes still goes in one call. A note on a run of lines is posted on the whole range, with `start_line` and `line`, where it used to be posted on its first line only. Revised 2026-11-06: an approval can go with no summary and no notes. GitHub does not ask for text on an approval, and a reviewer who has read the change and has nothing to add should not have to type something to say so. Request changes and comment with nothing in them are still refused at the choice, since GitHub requires a body for those. Revised 2026-09-23: a last question naming the count and the pull request followed the choice, and only `y` sent it. Choosing approve, request changes or comment is already a deliberate answer to "post this as what?", so the question after it asked the same thing twice; the panel's prompt is drawn in its own colour rather than the green of something done, since it is a question. `esc` still backs out at either step, and a review with nothing to post is still refused at the choice. Added 2026-08-06. Posting had to be `peel pr submit` from another terminal, which meant quitting a review to send it and retyping what was already on screen. The reason it lived on the command line was the confirmation, not the command: this is the one thing peel does that anyone else can see. So the confirmation moved rather than the rule — three deliberate steps, each of them a way out, and the last one a yes to a sentence that says how many notes are about to go where. The payload itself is not shown a second time the way `pr submit` shows it: the notes are already on screen, since they are what the reviewer has been reading. What the question adds is the part that is not — the count, the destination and the verdict. The payload is built at the choice rather than at the yes, so a review with nothing postable in it is refused while it can still be added to. Posting resolves the notes it carried: a note the other side can now read has left the reviewer's own list |
| **Scope** | All 6 phases (§7) | Line-level staging shipped in phase 6 and was then removed — see the granularity decision above |
| **Distribution** | Homebrew tap, prebuilt binaries, skill in the keg | Added 2026-07-30. A tag builds four archives — darwin and linux, both architectures — and rewrites a formula in `ziadalzarka/homebrew-tap`, so installing is one command and needs no Go toolchain. A formula rather than a cask: a cask is macOS-only, and an unsigned one has to strip `com.apple.quarantine` in a post-install hook to run at all, which is a Gatekeeper bypass Apple can close whenever it likes. GoReleaser dropped formula support in v2.16, so the formula is generated by `.github/scripts/formula.sh` and the whole release is `make dist` — the same command locally as in CI, which is what makes it checkable before it is tagged. A formula cannot write into `~/.claude/skills`, so the skill ships at `libexec/skills/peel-review` and the caveats give the one `ln -s` that hooks it up |

| **peel says when it is out of date** | one line on the way out — the release and `brew upgrade ziadalzarka/tap/peel` — checked at most once a day, off with `PEEL_NO_UPDATE_CHECK` | Added 2026-08-05. Brew only upgrades what someone asks it to, so a reviewer who installed peel once stays on that version until they think to check, and nothing in a local tool ever prompts the thought. The cost has to be nothing: the request goes out while the review is open and is spoken about only after peel has quit, so it is never between the reviewer and the diff, and quitting waits a fraction of a second for it at most. It is the only thing peel sends anywhere without being asked, which is why it is one unauthenticated GET to the releases API, cached in the user's cache directory for a day — failures cached too, so a machine with no network asks once a day rather than every run — and silent about everything except a version newer than the running one. A build from a checkout is never checked: its version does not parse as a release, and whoever built it does not need telling about brew |

| **Go to a file by name** | `cmd+p`, in the terminals that report the key, over the files already in the diff | Added 2026-08-05. A review knows which file it is about to look at more often than it knows how far down the diff that file is, and the tree on the left is a map to scroll against rather than a list to ask. So the search names what is under review and nothing else — not the repository — and goes to the file the way `opt+↓` does, leaving a folded one folded: the fold is what says a file was dealt with, and opening one quietly would put a diff back on screen that had been read. It draws over the foot of the diff rather than on a screen of its own, so what is being searched is still in front of the reviewer. `ctrl+p` opened it too at first, as the binding that arrives whatever the terminal does — revised 2026-08-06 to `cmd+p` alone. It is the key an editor uses, which is the whole reason the search is worth having under a chord rather than a letter, and the hand goes to it without being told; a second key for the same thing is another row of the help screen saying what the first one said, and the one nobody presses. The cost is the same one `cmd`+`↑`/`↓` already pay: a terminal that keeps `cmd` to itself is a terminal with no way to open the search, where before there was one |
| **Review mode works on a pull request** | `peel --pr <ref> fold` keeps runs in the pull request's review file, stamped with the head commit. A run stops hiding when the head moves | Added 2026-11-05. There is no local copy to snapshot and follow, and nothing that can show a line is unchanged once the author pushes, so stopping is the safe answer. Whatever wrote the folds writes new ones for the new commit |
| **`P` posts only your own notes** | a note signed with another name stays local; `unknown` and notes from before names were kept still post | Added 2026-11-05. An agent can now write on a pull request's review as part of reading it. Posting that under the reviewer's own GitHub name would say something they did not say |
| **Something else can move the cursor** | `peel goto F:N` writes a small file beside the review, and a running review checks it every 200 ms and goes there, opening a folded file or a run hiding the line. A review opening within 30 seconds takes it too | Added 2026-11-05. A panel listing findings next to the diff has to be able to point at one. The file is read off the UI thread and only wakes the UI when it changes, so an idle review stays idle |
| **Review mode collapses lines an agent marked** | `peel fold add` stores a run of lines, or a whole file, in `.git/peel/hidden.json`. With `A` on, hidden lines collapse to one row between visible lines; with `A` off the diff is complete, with no comments from others | Added 2026-11-05. An agent reviewing a change often knows which lines are not worth reading, such as a test's bodies under its case names or a generated file, and hiding them is more useful than saying so in a note. peel takes line numbers and understands no language. Runs are stored the same way as notes, with a frozen copy of the file, so they follow their code. Anything that cannot be shown to be unchanged stops hiding: a rewrite inside the run, an insertion in the middle, a missing copy, a git failure, a changed file under a whole-file run. A commented line and a merge conflict are never hidden. `s` is unchanged and stages the whole hunk, so the row sits inside its hunk and the status line counts the hidden lines. Numbering always means the file on disk, so a part-staged file only collapses its unstaged half, and a pull request has no runs. Which runs are open is not saved: a new session starts collapsed. Chosen over CLI staging and a record of who staged what, because reading less is what was wanted, and the decision to stage stays with the person reading. Revised the same day: a real review drew up to five rows between two visible lines (a run, a gap row, a hunk header, another gap row and another run), which was more to read than the code it replaced. Hidden lines next to each other now share a row even across hunks, a hunk that starts hidden draws no header, and a gap next to hidden lines draws no row, all of which come back when the row opens. The row gives the count, adding the author and label only under the cursor. `j` and `k` stop on a row that replaced a header, and `s` on a row over several hunks stages the first, so the key still means one hunk |
| **Colours follow the terminal** | Light or dark colours, syntax highlighting included, picked from the terminal's background when peel starts and switched when the terminal reports a change (mode 2031); `peel.theme` set to `light` or `dark` overrides it, `auto` is the default | Added 2026-12-04. Syntax highlighting was always `github-dark`, whose default text colour is near white, so on a light terminal most code could not be read. The terminal is the one place that knows which it is showing, and Herdr and Ghostty both answer the background query and report light/dark switches. The setting is for terminals that do not answer, such as tmux, where peel otherwise assumes dark |

Deferred, not rejected: jj/Sapling support; web frontend (keep `internal/git`
UI-agnostic so it stays possible).

---

## 4. Architecture

```
peel/
  main.go              CLI entry — TUI by default, subcommands for the agent
  internal/git/        diff parse, hunk model, status, staging   ← UI-agnostic
  internal/tui/        bubbletea models and views
  internal/store/      comments.json, folds.json, view.json + walkthrough cache;
                       one review.json per pull request under the state directory
  refs/peel/anchors/   one ref per commented-on file version, so gc keeps it
  internal/gh/         PR fetch and review submit, via `gh`
  internal/ai/         walkthrough via `claude -p`
  internal/update/     is a newer release out — the one thing that leaves the machine unasked
  skills/peel-review/SKILL.md
```

`internal/git` must not import anything from `internal/tui`. It's the part
worth getting right, and the part a future web frontend would reuse.

---

## 5. Staging

Staging is whole-file, with one whole hunk beside it. It was not always: a patch
engine that staged selected hunks *and selected lines* was built, passed the
corpus below, and was then removed on 2026-07-30 — see the granularity decision
in §3. What came back on 2026-09-04 is the half of it that was never the risk.

### The two diffs

Git has three states, and two diffs between them:

```
   HEAD  ──────────────►  index  ──────────────►  worktree
         git diff --cached        git diff
         "staged changes"         "unstaged changes"
```

peel reads both, per file, and merges them into one entry — which is what lets a
file report `●` partial when git has it in both places at once.

`--rev` reads one diff rather than two: `git diff <base>` spans the index in a
single step, and a change committed since the base is neither staged nor
unstaged. Every file there carries one side, so the tri-state indicator has
nothing to report — which is consistent, since that session cannot stage anyway.

### The third state: a merge conflict

A merge leaves a path with two or three versions in the index at once, and the
diagram above stops describing it — there is no single index copy for either
arrow to point at. Git says so in two different ways, and neither of them used to
be read: the first ended the review with a parse error, the second dropped the
file from it without a word.

| Diff | What it prints for an unmerged path |
|---|---|
| `git diff --cached` | `* Unmerged path <path>`, interleaved with the files in path order — so it falls inside the hunk body of whichever file sorts before it |
| `git diff` | A combined diff: `diff --cc <path>`, `@@@` headers, and a body with one origin column per parent |
| `git diff HEAD` | An ordinary two-way diff of the merge git wrote into the working tree, markers and all |

The parser reads the first two as boundaries rather than content, and hands both
back as `Diff.Unmerged` instead of a `FileDiff`. A combined body is skipped
whole: it cannot be applied, and one of its lines can look like a file header
(`++<<<<<<<` is two origin columns, and `++++ b/x` is a line of code).

What peel then shows is the third row. The working copy *is* the merge, so HEAD
is the tree it is a change from, the markers read as additions, and everything
built on a plain diff — the renderer, comments, anchors, context expansion —
works on it unchanged.

| | Handling |
|---|---|
| **Which side** | The working-tree side, always. There is no staged half: whatever `git diff --cached` would have said about the path, it is not a change anything can take back |
| **The file list** | Marked `conflicted` in the header, with a note over the diff so the markers are not read as code somebody wrote |
| **Order** | Conflicted files come first in the diff, ahead of everything else, each group in path order. A walkthrough keeps its own order |
| **The file pane** | Split in two while a merge is unresolved: `conflicts` at the very top, `the rest` under a second heading, each group its own tree. A conflict needs a decision rather than a read, and a review of two hundred files gives no sign there is one waiting somewhere down the list. With nothing conflicted the pane is one tree, as it always was |
| **`s`** | `git add` is how a merge is marked resolved, so `s` is the right key — but it is refused while `<<<<<<<` or `>>>>>>>` is still in the file, and names the line. Only a path git reports unmerged is checked, so a fixture or a page about merging stages like anything else |
| **`S`** | Refused. The index holds every version of the path at once, so there is no hunk to move into it |
| **Ours kept, theirs deleted** | No diff at all — the working copy is HEAD's. The file is still listed, and the note says the conflict is over whether it stays |
| **`--rev`** | `git diff <base>` measures the working tree against a tree of its own, so it prints the conflict as an ordinary change. It is labelled from `git ls-files --unmerged`, and that session cannot stage anyway |
| **`u`** | Says there is nothing staged, because there is: an unmerged path has no index side to take back |
| **`A` and `U`** | Plain git, unguarded. `git add --all` marks every conflict resolved as it stands, markers included; `git restore --staged .` resolves every conflict in the index to HEAD and leaves the markers on disk. Both are what those keys have always meant, and peel now reaches a tree where they mean this |
| **Taking a press back** | Not offered mid-merge. `git write-tree` refuses an index with any unmerged path in it, and that is what records where a press can be taken back to, so a stage goes through with no undo behind it rather than not going through |

### Core operation

```
1. move the file's side in the in-memory model, draw it   (the guess)
2. git add -- <path>              (stage)
   git restore --staged -- <path> (unstage)
   git apply --cached < patch     (stage one hunk)
3. re-run git diff / git diff --cached, rebuild state from scratch   (the truth)
```

Step 3 is not optional, and step 1 never survives it. The model is moved ahead of
the write because a whole-file stage is predictable — that is the only reason it
can be drawn before git has been asked — but the guess is never allowed to stand:
what the reviewer ends up looking at came from git, and a write that fails puts
back the screen it was drawn over. See the optimistic-updates decision in §3.

A hunk is drawn ahead of its write like everything else. Moving one across
renumbers the hunks under it in *both* of git's diffs — the working tree's loses
it and is measured from an index that has just changed size, the index's gains it
moved back by whatever is staged above it — and that is arithmetic rather than a
question for git, so peel does it and draws the answer. Being wrong there costs a
redraw and never an index: the patch that is actually applied is built from the
diff git printed, not from the guess. `FileEntry.WithHunkStaged` is the guess, and
it is checked against real git for every shape in the corpus below.

### The one patch

Staging a hunk generates a patch. Nothing else does, and it is deliberately the
smallest patch there is:

| Rule | Why |
|---|---|
| **One hunk, never a line selection** | The body goes out as git printed it: nothing demoted to context, nothing dropped, no hunk rebuilt out of line indexes |
| **Forwards only** | It comes from `git diff`, whose old side *is* the index. Unstaging is whole-file, so nothing is ever applied in reverse |
| **The new side's start is recomputed** | A header numbers the new side as though the hunks above it had landed, and staging one hunk lands none of them |
| **Declared counts are checked against the body** | A hunk that disagrees with itself is refused before it reaches git, rather than applied as however many lines git counts |
| **`\ No newline at end of file` goes through verbatim** | Otherwise the index gets a newline nobody typed |
| **Untracked files are refused** | `git apply --cached` cannot write a path the index has never heard of, and the `git add -N` that would let it is a change to the index the keypress did not ask for. The UI never sends one: an untracked file is all one addition, so `s` stages it as the file |
| **`--unidiff-zero` is not passed** | It turns off git's overlap checks, and is only needed for zero-context patches, which `--unified=3` rules out |

The hunk is named by ID and looked up again, inside the stager, against a diff
read there and then — never taken from the caller. An ID is line offsets, so
anything that has touched the file since the screen was drawn leaves it naming a
hunk that is no longer there, and finding that out is a refusal in words instead
of `git apply` failing against a file it cannot match.

That read is `git diff -- <path>`, not a status of the whole tree: a keypress
costs the file the reviewer is in, and the tree is read once behind it by the
reload every change already ends in.

### What still has to behave

| Case | Handling |
|---|---|
| **Renames** | Read with `--no-renames`, so a rename is a delete plus an add: two files, staged separately, which reproduces the rename in the index |
| **Untracked files** | Have no diff. Synthesize one with `git diff --no-index /dev/null <path>` for display only, so the contents are reviewable before the index is touched |
| **Binary files** | No diff to show. The row says so, and staging works like any other file |
| **Merge conflicts** | An unmerged path has no one version in the index, so neither of the two diffs can print a change for it — see below |
| **Partial-stage same file** | The hunk key creates it, and so can git. One file can be simultaneously staged *and* unstaged, so the file list needs a tri-state indicator (`●` partial), not a checkbox — and the file key on it stages the working-tree half without disturbing the index half. In the diff the two halves are drawn under their own headings, the index's folded away, and a note left on either records which one it was numbered against — see §3 |
| **Paths with a space** | Git ends the `---`/`+++` line with a tab where the name alone would be ambiguous. It is not part of the name and is dropped; a name holding a real tab is quoted instead, with its tab written `\t` inside the quotes |
| **Re-read after every write** | Hunk IDs, line offsets and stage state are all invalidated by any change to the tree, including peel's own writes |

### Hunk IDs

Hunks are read, addressed, and staged one at a time: the IDs are how `peel hunks
list` stays scriptable, how the UI puts the cursor back after a reload, and how a
keypress names the hunk it is staging.

Format borrowed from `critique` — makes the CLI scriptable:

```
src/main.go:@-10,6+10,7
```

IDs shift whenever the tree changes. Recompute after every write; never cache
across operations.

### Test corpus

A fixture repo containing:

1. a rename
2. a binary file
3. an untracked file
4. a file with no trailing newline
5. a file that is both partially staged *and* partially modified
6. a merge left mid-conflict, both with a diff and without one

All five still have to behave, and `internal/git/stage_test.go` still covers
them — they are the shapes a working tree actually contains, whatever the staging
granularity is. The hunk path is tested against the same repository rather than a
mock, since a corrupt patch, a rejected apply and a mangled line ending only
appear when git itself reads what was generated.

---

## 6. Agent contract

The CLI is the source of truth; `SKILL.md` just teaches Claude Code to use it.

```bash
peel comment list [--json] [--file F]        # read your review notes
peel comment add --author claude --file F --line N --summary "..."   # agent leaves its own
peel comment rm <id>
peel comment clear [--author claude]                # its own review, not the user's
peel hunks list [--json]                     # read-only: what's staged / not
peel fold add --author claude --file F [--line N --end-line M] [--label "..."]   # collapse in review mode
peel fold list [--json] [--author claude]    # where each run is now, and which stopped hiding
peel fold rm <id>
peel fold clear --author claude              # its own runs, not the user's
peel replace --author claude < notes.json    # its whole set of comments and folds in one call
peel walkthrough [--regen]                   # cached markdown narrative
peel --rev <ref> <any of the above>          # measured from an older base
```

**No `peel hunks add`.** Read-only by design — see §3.

The flow this is built for:

```
you (TUI):  c → "this leaks the tx"      s → stage the good files
you (CC):   "address my review comments"
agent:      peel comment list --json  →  fixes  →  peel comment rm <id>
```

### Line numbers an agent can act on

That loop edits the file it is reading notes about, which is the loop that used
to break the notes: every fix shifts the lines under every note below it, and the
next `comment list` handed out numbers measured against a file that no longer
existed. So `list` reports where the code *is*, not where it was written:

```
  a1b2c3d4   internal/db/tx.go:58         this leaks the tx      ← written at :42
  e5f6a7b8   internal/db/tx.go:9 (outdated, nearest line now 11)   drop this import   ← that line is gone
```

```json
{ "line": 58, "movedFrom": 42 }
{ "line": 9,  "outdated": true, "nearestLine": 11 }
```

`movedFrom` is present only when the note moved, and `outdated` only when the
code it was written on has been rewritten or deleted — where `line` is then where
it *was*, and there is nothing at that number to go and fix. `nearestLine` comes
with `outdated`: the line in the file now closest to where that code was, which
is where the TUI draws the note and where an answer to it belongs. An agent that
treats `outdated` as "re-read this file before acting" and everything else as a
live line number is doing the right thing in both cases.

### The paste path

An agent in the repository reads the store. An agent in a browser tab, or on
another machine, has no store to read — so `C` renders the same notes as text and
puts them on the system clipboard:

```
Review comments copied from peel. Review them one by one.

internal/tui/model.go:412
  ziadalzarka (resolved): this leaks the tx
  claude: closed it in the defer
  ziadalzarka: the retry still hides it
```

Written to be pasted into a conversation, not parsed: one block per thread — the
notes hanging off the same line of the same side and half, which is what the
diff draws together — with the anchor named once in the `file:line` form every
tool prints, the side named only when it is the old one, each note saying who
wrote it, and no IDs or timestamps — they mean nothing to a reader that cannot
look them up. A thread is copied when it holds an open note of the reviewer's
own, and then copied whole: everyone else's notes in it are the other side of that
conversation, and the resolved ones are what the open note is answering, marked
`(resolved)` so they are read as done rather than done again. A thread with no
open note of the reviewer's is left out, on screen or not: one only others
wrote in is a review already given, not one to hand back out, and one whose notes
of the reviewer's are all resolved is finished. The reviewer's resolved notes
left out that way are counted in the footer.

Reaching the clipboard means shelling out, the way `o` does — `pbcopy`, `wl-copy`,
`xclip`, `xsel` or `clip.exe`, whichever is on `PATH` first. Not OSC 52: the
terminal is bubbletea's while peel is running, and writing an escape sequence
around its renderer to save a subprocess is not a trade worth making.

### Why not hunk's daemon model

`hunk` exposes a live session over a local daemon (`hunk session comment add
--repo .`), so the agent talks to a *running TUI*. `peel` writes through to the
review's own file on every mutation instead — `.git/peel/comments.json` for the
working tree — so:

- comments survive quitting the TUI — review, quit, *then* ask Claude
- no daemon, no session IDs, no "ask the user to launch it first"
- the agent reads a file, which it is already good at

Cost: the TUI and the agent can both write the store concurrently. The TUI
re-reads before every write and reloads on external change.

Read `/opt/homebrew/opt/hunk/libexec/skills/hunk-review/SKILL.md` before writing
`skills/peel-review/SKILL.md` — the command surface is a good model even though
the session/daemon split doesn't apply.

---

## 7. Build order

Each phase is independently useful — the tool is worth running after phase 2.

| Phase | Deliverable | Notes |
|---|---|---|
| **1** | `git diff` parse → file/hunk/line model; file-list + diff-pane TUI | Read-only. Validates the UI before touching the index |
| **2** | **Stage/unstage file** | The differentiator. Not done until the §5 test corpus passes. Shipped as hunk, line *and* file staging; narrowed to files on 2026-07-30 |
| **3** | Comment store, `comment list --json`, `SKILL.md` | Now it beats `hunk` for the daily loop |
| **4** | `walkthrough` via `claude -p`, cached to `.git/peel/` | Grouped into the diff itself |
| **5** | PR mode: `gh pr diff` to read, `peel pr submit` to post | Staging is meaningless for a PR — read-only there. Revised 2026-09-23: `s` marks a file viewed there instead |
| **6** | Line-level staging, side-by-side toggle, watch mode, syntax highlighting (chroma) | Line-level staging shipped here and was removed again — the risk it carried was not worth the granularity |

---

## 8. Keybindings

Vim-ish, close enough to `hunk` and `lazygit` to not need learning.

There is one cursor and it rests anywhere: file headers, hunk headers, comments
and every line of a diff body, changed or not. There is no mode to enter first —
`s` from anywhere inside a file stages that file — or, after `S`, the one hunk the
cursor is in — and `c` anywhere means a note there, including on the untouched
code a change breaks. Only the blank between
files and the continuation lines of a multi-line comment are skipped.

The file tree on the left is a map, not a pane you move into — but it is on
screen by default and scrolls on its own window, so a long tree can be read past
without moving the diff. It lays the changed files out under the directories
they live in, so a name in it comes with where that name is. Its mark follows
the diff window rather than the cursor: it names the file the window opens on,
which is the file being read, and the directories above that file are undimmed
so the mark reads as a place in the tree. `b` hands its width to the diff and
takes it back, for a change whose lines are longer than the pane leaves room
for.

`↓`/`↑` step the cursor a line at a time and the window follows; `j`/`k` jump it
between whole things — the next hunk, file or comment. The wheel scrolls the
window and drags the cursor with it, so the cursor never addresses a row that has
left the screen. Mouse reporting is on, so the wheel arrives as a wheel event
rather than as whatever arrow keys the terminal would emulate.

`]`/`[` go ten lines at once, for reading down a long hunk faster than a line a
press. It is counted in rows the cursor can rest on, which is ten presses of the
arrow — the blank between two files and the rows a long comment runs on to are
passed over rather than counted, since the cursor never lands on one either way.

Ten is the most it moves rather than always what it moves. Anything that heads
what comes under it stops the jump there instead — a file, one of the two halves
of a part-staged file, a walkthrough group — and so does a note already on the
diff, and a row standing where the diff left code out. They are the places the
reading changes, and arriving at one is worth more than the rest of the ten. Ten
lines from the fourth line of a file is the next file's header, not six lines
into a file whose name went by on the way; `[` from the fifth line of a file is
that file's own header, not a row of the file above it. Landing under a heading
the jump crossed is where a review goes wrong quietly — the index's half of a
file read as the working tree's is a line number pointing at the wrong line — a
run of hidden code crossed without stopping is code nothing on screen says was
skipped, and a note crossed is the one thing on the screen that is not the code
scrolled past unread. The next press carries on past whichever stopped it, so a
leap held down still walks the whole review — it just breaks where something
happens.

Either edge of a run of changed lines stops it too. A jump that crossed one went
from code nobody touched, over the change, and back out into code nobody touched
— the reviewer reading the context either side of a change and not the change
itself. Stopping on the edges walks the diff change by change: `]` from the
unchanged code above a run lands on its first line, and the next press lands on
its last. Inside a run longer than ten lines there is no edge to stop on and the
ten are ten, so the rule shortens a jump at the edges of a change and nowhere
else.

The one place it goes further than where it stopped — the ten it counted, or the
edge of a change it ran into — is the last line of a run a note was already
written about. Ending there is ending on the code with the note the very next row
— the reviewer looking at the lines and not at what was said about them — so the
stop is given up for that one row and `]` carries on onto the note.

That one row is as far as it goes. A note can cover fifty lines, and a jump that
stopped part way down a run that long has the rest of it still to read: taking
the note from there would cross every one of those lines unread, which is the
thing the count is there to stop. The bar down the side of the run says a note is
coming, and the note stops a jump of its own accord, so the next presses walk the
rest of the run and arrive at it. It reaches for the note ahead only: `[` out of
a note walks up into the run it was written about rather than being pulled back
down onto it.

`opt`+`↓`/`↑` move a whole file at a time and `cmd`+`↓`/`↑` reach the ends of the
diff, so the modifier held says how far the arrow goes, the way it does in an
editor. Whether they arrive at all is the terminal's to decide — `cmd` is often
kept for scrollback, and a terminal that says nothing about which modifier was
held sends a bare arrow no program can tell from `↓`. Where `cmd` does arrive the
sequence has no name in bubbletea: the raw bytes are read, the same way
`shift+enter` is.

`cmd+p` asks for a file by name instead of scrolling to it, in the terminals that
report the key — the sequence has no name in bubbletea, so it is read out of the
raw bytes the way `cmd`+`↑`/`↓` and `shift+enter` are, and where `cmd` never
arrives neither does the search. The letters typed have to turn up in the path
in order but not next to each other, so `tuivw` reaches `internal/tui/view.go`;
a letter counts for more where it starts a directory or a name, and for more
again where it follows the letter before it, so a query that reads like the name
of a file beats the same letters scattered through a path that holds them. The
list is drawn over the foot of the diff rather than on a screen of its own, and
opens on the file being read with every other file under it, so a search opened
and dismissed leaves the reviewer exactly where they were. `enter` goes to the
file chosen, opening the window on it the way a file jump does. One folded away
is gone to and left folded, with the footer saying which key opens it: the fold
is what says that file was dealt with.

A line wider than the pane is scrolled to rather than wrapped. `h`/`l` slide the
code sideways by one indent a press, `0` and `$` reach the first column and the
end of the longest line in the diff, and the header names the column while the
window is away from the first one — a screen of short lines scrolled past their
ends otherwise reads as a diff that has lost its code. The line numbers and the
`+`/`-` do not move: they are what a row still has to say when its text has gone.
The offset belongs to the window rather than the cursor, so it survives moving
between files and, unlike the wheel, sliding it drags nothing — the same rows are
on screen either way. A horizontal wheel does the same thing in the terminals
that report one; `h`/`l` are the path that always works.

| Key | Action |
|---|---|
| `↓` / `↑` | move the cursor one line, diff body included |
| `]` / `[` | move the cursor up to ten lines, stopping short at any heading, run of hidden code, or edge of a run of changed lines |
| `cmd+↓` / `cmd+↑` | last / first row, in the terminals that report the key |
| `j` / `k` | next / previous hunk, file or comment |
| wheel | scroll the diff, dragging the cursor along |
| `opt+↓` / `opt+↑` | next / previous file — from inside a file, to its header first; the window opens on the file |
| `cmd+p` | go to a file by name, over the paths already in the diff, in the terminals that report the key |
| `}` / `{`, wheel over the pane | scroll the file tree |
| `h` / `l`, horizontal wheel | scroll the code sideways, one indent per press |
| `0` / `$` | back to the first column / out to the longest line's end |
| `b` | hide or show the file tree, giving the diff the whole width |
| `g` / `G` | first / last row |
| `ctrl+d` / `ctrl+u` | half a page down / up |
| `space` | fold the file away and move on to the next, or expand it again — on a `▴`/`▾` row, read in twenty more lines of the code the diff left out; on a comment, fold or unfold that comment alone; on a pull request's description, fold or unfold it |
| `s` | stage the file the cursor is in, folding it away and moving to the next |
| `S` | switch what `s` stages: the whole file, or the hunk the cursor is in |
| `s` by hunk | stage that hunk, moving to the next one still out of the index |
| `s` `s` by hunk | the same key twice over: stage the whole file |
| `u` | unstage that file, opening it again |
| `a` / `U` | stage everything, folding it all away / unstage everything, opening it all |
| `s` `S` `u` `a` `U` in a pull request | the same, marking and unmarking what has been viewed instead of staging |
| `o` | open the file the cursor is in, outside peel — with `peel.open.<extension>`, `peel.open`, or the desktop opener |
| `shift+↓` / `shift+↑` | mark a run of lines to write one note about; any other key lets it go |
| `c` | comment at the cursor, or on the run of lines marked |
| `enter` / `alt+enter` | in the editor: save the comment / write another line |
| `e` | edit the reviewer's own comment at the cursor, in its own place |
| `x` | resolve or reopen the comment at the cursor; resolving folds it to its first line |
| `D` | delete the comment at the cursor |
| `C` | copy the threads you have an open comment in as text, to paste into an agent |
| `A` | switch review mode: the comments anyone else left and the collapsed runs, or the full diff with neither. The reviewer's own comments stay |
| `X` | delete every comment anyone else left, after asking |
| `\` | toggle unified ↔ side-by-side |
| `w` | walkthrough on / off |
| `W` | regenerate the walkthrough |
| `z` / `Z` | take back the last staging, comment or fold / put it again — `cmd+z` and `cmd+shift+z` where the terminal sends them |
| `r` | reload from git |
| `?` | help |
| `q` | quit |

### Taking a press back

`z` takes back the last press that changed something, and `Z` puts it again.
`cmd+z` and `cmd+shift+z` do the same where the terminal reports them; several
keep `cmd` to themselves, which is why the plain letters are bound as well.

What they cover is what a press writes down: staging — a file, a hunk, `a` and
`U`, or in a pull request the same keys marking what is viewed — a comment
written, edited, resolved, deleted or cleared with `X`, and a fold. What they do not cover is everything that only changes what is on screen:
the cursor, `b`, `\`, `A`, `w`, `f`, the `▴`/`▾` rows that read more of a file
in, and `P`, which has left the machine and cannot be called back.

A press is taken back the way it was made: the screen moves on the keypress and
the write goes behind it. The two halves are recorded separately, because only
the write knows how to reverse itself — staging records the index as a tree
object either side of the change and puts the first one back, and a note records
what it did to the store.

Nothing is taken back over somebody else's work. The index is only put back when
it still reads as the tree the press left, and a note's words are only put back
when the note still says what the edit left it saying; either way the press is
refused in words rather than applied over the top. A repository being written to
by an agent while the review is open is the ordinary case, not the exception, so
undo asks first and does nothing when the answer has changed.

Folds are the one thing here that writes nothing git can see, so taking one back
is only the screen. Staging is never lost either way: nothing undone touches the
working tree, so the worst an undo can do is move a change back between the index
and the file on disk.

`?` lists all of them. There are more keys than rows on a short terminal, so the
list scrolls — `↓`/`↑` read on, any other key closes it — since a list cut off at
the bottom is a key that does not exist as far as anyone reading it knows.

The walkthrough is not a screen of its own. It is the same diff, with the files
in the order the narrative reads them and each step's explanation sitting above
the files it covers — so the thing the reviewer scrolls through is the code, with
the notes in place. `j`/`k` stop on a note the way they stop on a hunk, `opt+↓`/`opt+↑`
land on the note that introduces the next file rather than skipping past it,
`space` folds a note away once it has been read, and `w` again puts the diff back
in git's order. Staging keeps the notes; when the code itself moves on under them
the header says `stale` and `W` writes new ones.

Staging folds and moves on. `s` stages the file the cursor is in, collapses it and
puts the cursor on the next file with work still out of the index — so what is
left to stage is what is left to review, the diff shrinks as the pass goes on, and one key both ends a
file and starts the next. The window follows only when it has
to. Folding a file pulls what is below it up, so the file the pass carries on with
is usually already on screen, and scrolling it to the first row would throw away
the diff around it to show something the reviewer can already see. When the next
file is off screen the window moves just far enough to bring its first dozen rows
in, leaving what came before it above — the way it would have arrived had the
reviewer scrolled there. A file the index already holds is passed over, whoever
staged it, and one folded away with work still out of it is a stop like any
other. Only when
nothing below is left does the cursor stay where it is, on the file just dealt
with rather than on an arbitrary one — a file left over above does not pull it
back, since the pass runs down the diff and what is behind the cursor was left
that way on purpose. The fold is display only:
`space` reads a staged file back, and `u` opens it again on its way out of the
index. A stage that fails leaves the file open and the cursor on it, because it
still has to be dealt with.

`S` moves `s` onto the hunk, which is the same decision at the size the diff is
read in, and it ends in the same place by a different route: what it stages
moves into the file's index half, which opens folded, so the press leaves
exactly the work still out of the index on screen, and the cursor carries on to
the first changed line of the next hunk still out of it — the rule the file
follows between files, inside one, landing where the diff starts again rather
than on a header with context under it. From a file's header — where finishing
the file above leaves the cursor — it takes the change at the top of what that
file has left, since a key that only worked from inside a hunk would stop the
pass at every file one press short of the change it was about to make. A file
whose work is one hunk is staged as the file instead: that is what staging its
only hunk comes to, and it puts an untracked path, a deletion, a mode change and
a missing trailing newline through `git add`, which is what all of them need.
What is left for the patch is refused where it cannot be applied rather than
half-applied: a binary file has no hunks at all, and a hunk that has moved since
the screen was drawn is named by an ID that no longer resolves.

Two presses of it inside 300ms, in the same file, mean the file. It is the same
index the file mode leaves, without the pass having to leave the mode it is in,
and the window is short because a pass that reads each hunk before deciding about
it never presses twice that fast — nobody reads a hunk in a third of a second. The
file has to be the same one: the cursor moves on by itself once a file is
finished, and a press that lands in the next file is a first decision about a file
nobody has read.

Which size `s` takes is a mode rather than a key each, because it is which pass
the reviewer is on rather than a fact about peel, and it is one decision about the
pass rather than one at every file. `S` switches it either way, `peel.stageMode` is
which one a review opens in — `file` or `hunk` — and the switch is a press rather
than a setting to have got right beforehand. Nothing else in the keymap is a
setting: the rest is the same review everywhere, and the footer and the help
screen name what `s` takes now rather than a fixed line about a mode the reviewer
may have left.

Where the cursor lands after either key is `peel.afterStage` and `peel.afterFold`,
one git config setting each: `next-unstaged` is the rule above and the default
for both, `next-open` is the next file below still open whatever the index
holds, and `stay` does not move the cursor at all. The two are set apart because
they are not the same pass — staging walks the index down and `space` only walks
the diff. A `--rev` session and a pull request go by what is marked viewed. Both are read when the review opens rather than
on the keypress: staging draws before it asks git anything, and a config read there
would be the one thing the press waited for. A value peel cannot read keeps its
default and names the key in the footer, which costs a line of the screen rather
than the pass.

All of that happens on the keypress, before git has been asked anything. Staging
a file, unstaging one, writing a note or resolving one is never in doubt — only
slow — so the screen is moved to what the change is about to make true, the write
goes on behind it, and the re-read that follows only confirms what is already
there. Nothing shows a banner for it, because there is nothing to wait for. What
fails comes back: the file opens again, the note leaves the diff, and the footer
says why. `q` pressed straight after a change waits for that change to be
written rather than taking the process down with it in flight.

A hunk header and a diff line are still cursor stops and still addressable — they
are what `j`/`k` step between and what a comment anchors to. They are just not
staging units: the file key on either one stages the file around it. A side-by-side row
can hold a removal beside the addition that replaced it; a comment on it lands on
the new side.

The heading over each half of a part-staged file is a stop and a mark too, and
`space` on the index's one shows what is already staged or puts it away again.
`space` on the working tree's half is refused and says why: that half is what is
left to review, and folding it would leave a file that says it changed and shows
nothing.

Between one hunk and the next is code the diff never printed, and a row says so:
`▾ 38 lines hidden` under the hunk above it, `▴ 38 lines hidden` over the hunk
below. `space` on either reads twenty of them in, from that end, and the arrow
counts down until the run is gone and the code is continuous. What is read in is
part of the hunk it arrived at — numbered on both sides, commentable, paired the
same way in side-by-side — so the only thing that changes is how much of the file
is on screen. A run of twenty or fewer is a single `▴▾` row that one press
finishes. Hunk headers keep the numbers git gave them however much has been read
in, since that is what a comment and the CLI address. The rows appear once the
files behind the diff have been read, which happens as the review opens and again
after every reload; a file peel cannot read — a deleted one, a binary — simply
offers nothing, and a pull request offers nothing anywhere, since its files are
not the ones in this working tree. Code read in stays read in while the
repository changes underneath it: what is recorded is how much was read from a
given hunk and which way, so a change arriving elsewhere in the file leaves it
alone. Only a hunk rewritten under what was read around it closes again — the
hunk that code was read towards is not there any more.

Commenting is not a screen of its own either. `c` opens the editor in the diff,
at the anchor the comment will attach to — under the line, the hunk header or the
file header the cursor was on — so the code being commented on stays in front of
the reviewer writing about it. The editor opens three rows tall and grows a row
per line written. `enter` saves, since most notes are one line and reaching for a
chord to finish one is the wrong default; `alt+enter` writes another line and
`esc` cancels. Either way the cursor is left on what it was on: a note written is
not progress through the diff, and neither is resolving one with `x`.

`e` opens that same editor on a note already written, holding what it says. It
stands in the note's place rather than under it — the note being rewritten and
the note as it was would otherwise be on screen together, one of them already
wrong — and the cursor is back on the note when the editor closes, saved or not.
What is stored is the body alone: where the note points is untouched, since the
reviewer was correcting the words and not aiming it somewhere else. Emptying the
editor leaves the note as it was, because `D` is the key that deletes and it says
what it is about to remove first. Only the reviewer's own notes: anyone else's is
signed with their name, and rewriting one would put the reviewer's words behind
that name, where `C` marks them as theirs in the review it hands over and `X`
clears them with the rest.

A note can be about more than the line under the cursor. `shift` with `↓` or `↑`
takes the next line into a run and moves the cursor with it, so what is marked is
what has been read over, and reversing the arrow gives a line back. The run is
drawn as a bar down the left edge in the comment's own colour, `c` writes one
note about all of it, and the note records both ends — `alpha.go:12-16` in the
footer, `endLine` in the store. The editor opens under the last line of the run,
which is where the note itself lands: a note sitting partway down the run it is
about reads as a note about the line above it, with the rest of the run below an
argument nobody has made about it yet. The run is counted on the side it reaches
— the new one as soon as it takes in a line that is arriving, so marking a
removal and the lines that replaced it is a note about the replacement, and the
old one when all it holds of the change is code leaving. It is held rather than
entered: there is nothing to cancel, because every key that is not extending the
run or writing its note lets it go. It stops at the ends of the hunk, since a
range is a claim about the lines between its two numbers and between one hunk and
the next those are lines the diff never showed.

---

## 9. Prior art

| Repo | What to take |
|---|---|
| `remorses/critique` | Hunk-ID scheme; and the `git apply --cached` engine, of which one hunk's worth is back |
| `umputun/revdiff` | Go TUI structure, annotation→stdout contract, Homebrew/deb/rpm packaging |
| `modem-dev/hunk` | Agent CLI surface; skill file is on disk locally |
| `nilbuild/diffity` | Comment-resolution UX and tour format |
| `jesseduffield/lazygit` | Battle-tested line-level staging in Go — the reference if staging below a hunk is ever wanted |

---

## 10. Still open

- Does `peel pr submit` post as a single GitHub review, or as individual comments?
- Watch mode (phase 6): poll, or fsnotify?
