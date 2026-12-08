package app

import (
	"context"
	"fmt"
	"strings"

	"github.com/ziadalzarka/peel/internal/forge"
	"github.com/ziadalzarka/peel/internal/git"
	"github.com/ziadalzarka/peel/internal/store"
)

// Session is one thing being reviewed: the working tree, the work since some
// commit, or a pull request.
type Session struct {
	// Target scopes comments to this review. Empty means the working tree.
	Target string
	// Title describes the session for display.
	Title string
	// Base is the commit the changes are measured from, as a resolved hash.
	// Empty means HEAD, which is the working tree session.
	Base   string
	Branch string
	// Files is what changed, in path order.
	Files []git.FileEntry
	// DiffText is the raw unified diff, used to generate a walkthrough.
	DiffText string
	// Stageable reports whether `s` has somewhere to put what the reviewer is
	// done with: git's index for the working tree, and the list of what has been
	// marked viewed for a pull request or a review measured from an older commit.
	Stageable bool
	// PR is set when reviewing a pull request.
	PR          *forge.PullRequest
	CommentsErr error
}

func (s *Session) MarksViewed() bool { return s.PR != nil || s.Base != "" }

// IsEmpty reports whether there is nothing to review.
func (s *Session) IsEmpty() bool { return len(s.Files) == 0 }

// NotStageable explains why staging does not apply to this session, or is nil
// when it does. The UI asks before it stages anything, so a read-only session
// says so on the keypress rather than showing a stage and taking it back.
func (s *Session) NotStageable() error {
	if s.Stageable {
		return nil
	}
	return fmt.Errorf("%s is not in this working tree — nothing to stage", s.Title)
}

// Entry returns the file entry for path.
func (s *Session) Entry(path string) (git.FileEntry, bool) {
	for _, f := range s.Files {
		if f.Path == path {
			return f, true
		}
	}
	return git.FileEntry{}, false
}

// Paths lists every changed path, in order.
func (s *Session) Paths() []string {
	out := make([]string, 0, len(s.Files))
	for _, f := range s.Files {
		out = append(out, f.Path)
	}
	return out
}

// Stats sums additions and removals across the session.
func (s *Session) Stats() (added, removed int) {
	for _, f := range s.Files {
		a, r := f.Stats()
		added += a
		removed += r
	}
	return added, removed
}

// CommentFilter returns the filter selecting this session's comments.
func (s *Session) CommentFilter() store.Filter {
	return store.Filter{Target: s.Target, MatchTarget: true}
}

func (s *Session) ShowsLines(c store.Comment) bool {
	if c.Line <= 0 {
		return true
	}
	e, ok := s.Entry(c.File)
	if !ok {
		return false
	}
	last := max(c.Line, c.EndLine)
	for _, d := range []*git.FileDiff{e.Staged, e.Unstaged} {
		if d == nil {
			continue
		}
		for _, h := range d.Hunks {
			if hunkShows(h, c.Side, c.Line) && hunkShows(h, c.Side, last) {
				return true
			}
		}
	}
	return false
}

func hunkShows(h git.Hunk, side store.Side, line int) bool {
	for _, l := range h.Lines {
		at := l.NewLine
		if side == store.SideOld {
			at = l.OldLine
		}
		if at == line {
			return true
		}
	}
	return false
}

// LoadWorkingTree reads the current state of the repository.
func (a *App) LoadWorkingTree(ctx context.Context) (*Session, error) {
	if err := a.needRepo(); err != nil {
		return nil, err
	}
	status, err := a.Repo.LoadStatus(ctx)
	if err != nil {
		return nil, err
	}
	diffText, err := a.Repo.AllChangesText(ctx)
	if err != nil {
		return nil, err
	}
	branch, err := a.Repo.Branch(ctx)
	if err != nil {
		return nil, err
	}

	return &Session{
		Target:    "",
		Title:     "working tree",
		Branch:    branch,
		Files:     status.Files,
		DiffText:  diffText,
		Stageable: true,
	}, nil
}

// LoadRevision reviews everything that changed since ref: the commits made
// since then and the uncommitted work on top of them. An empty ref means the
// working tree.
//
// The base is resolved once and held as a hash, so a session opened on HEAD~1
// keeps the commit it started from when another one lands underneath it.
//
// Comments are scoped to the working tree rather than to the base, because the
// side being reviewed is the working tree either way — moving the base changes
// how far back the diff reaches, not which code the notes are about.
func (a *App) LoadRevision(ctx context.Context, ref string) (*Session, error) {
	if ref == "" {
		return a.LoadWorkingTree(ctx)
	}
	if err := a.needRepo(); err != nil {
		return nil, err
	}
	base, err := a.Repo.ResolveCommit(ctx, ref)
	if err != nil {
		return nil, err
	}
	// HEAD is the working-tree session's base already, and HEAD is the only
	// base staging can mean anything against, so keep the richer session
	// rather than hand back a copy that only marks hunks viewed.
	if head, err := a.Repo.ResolveCommit(ctx, "HEAD"); err == nil && head == base {
		return a.LoadWorkingTree(ctx)
	}
	return a.LoadSince(ctx, ref, base)
}

func (a *App) LoadSince(ctx context.Context, ref, base string) (*Session, error) {
	status, err := a.Repo.LoadStatusSince(ctx, base)
	if err != nil {
		return nil, err
	}
	diffText, err := a.Repo.ChangesSinceText(ctx, base)
	if err != nil {
		return nil, err
	}
	branch, err := a.Repo.Branch(ctx)
	if err != nil {
		return nil, err
	}

	return &Session{
		Target:    "",
		Title:     ref + "..working tree",
		Base:      base,
		Branch:    branch,
		Files:     status.Files,
		DiffText:  diffText,
		Stageable: true,
	}, nil
}

// LoadPullRequest fetches a pull request for review. providerName may be empty
// to use the first available forge.
//
// This is the one session that does not need a repository around it: the
// changes are the host's and the review is filed under the pull request, so a
// pull request can be read from any directory.
func (a *App) LoadPullRequest(ctx context.Context, providerName, ref string) (*Session, error) {
	provider, err := a.Forges.Resolve(ctx, providerName)
	if err != nil {
		return nil, err
	}

	parsed, err := provider.Parse(ctx, a.Root, ref)
	if err != nil {
		return nil, err
	}
	pr, err := provider.Fetch(ctx, parsed)
	if err != nil {
		return nil, err
	}

	files, err := filesFromDiff(pr.Diff)
	if err != nil {
		return nil, fmt.Errorf("parse diff for %s: %w", parsed, err)
	}

	target := parsed.Target(provider.Name())
	if err := a.adoptLocalReview(target); err != nil {
		return nil, err
	}

	session := &Session{
		Target:    target,
		Title:     pr.Describe(),
		Files:     files,
		DiffText:  pr.Diff,
		Stageable: true,
		PR:        pr,
	}
	session.CommentsErr = a.importComments(ctx, provider, parsed, target)
	return session, nil
}

func (a *App) PullRequestLines(ctx context.Context, s *Session, path string) ([]string, error) {
	if s == nil || s.PR == nil {
		return nil, fmt.Errorf("no pull request to read %s from", path)
	}
	if s.PR.HeadSHA == "" {
		return nil, fmt.Errorf("%s does not say which commit it ends on, so %s cannot be read", s.PR.Ref, path)
	}
	name, _, _ := forge.ParseTarget(s.Target)
	provider, err := a.Forges.Resolve(ctx, name)
	if err != nil {
		return nil, err
	}
	content, err := provider.FileContent(ctx, s.PR.Ref, s.PR.HeadSHA, path)
	if err != nil {
		return nil, err
	}
	return git.SplitLines(content), nil
}

// needRepo reports the session that cannot be loaded because peel is not in a
// repository. A pull request is reviewable from anywhere; a working tree is the
// repository, so there is nothing to fall back to.
func (a *App) needRepo() error {
	if a.HasRepo() {
		return nil
	}
	return fmt.Errorf("peel must run inside a git repository to review a working tree; "+
		"%s is not in one — review a pull request with --pr instead", a.Root)
}

// filesFromDiff converts a raw diff into file entries for display.
//
// The changes land on the working-tree side because that is the side the UI
// renders; the review UI moves the hunks already marked viewed to the other side
// through the pull request's Viewer.
func filesFromDiff(diff string) ([]git.FileEntry, error) {
	parsed, err := git.ParseDiff(diff)
	if err != nil {
		return nil, err
	}

	entries := make([]git.FileEntry, 0, len(parsed.Files))
	for i := range parsed.Files {
		f := parsed.Files[i]
		entries = append(entries, git.FileEntry{Path: f.Path(), Unstaged: &f})
	}
	return entries, nil
}

// WalkthroughRequest asks for a narrative of a session.
type WalkthroughRequest struct {
	// Provider names the AI provider, or is empty for the first available.
	Provider string
	// Regenerate ignores any cached narrative.
	Regenerate bool
	// Instruction optionally replaces the default prompt.
	Instruction string
}

// Walkthrough returns a narrative of the session, generating one only when the
// cache is missing or describes a different changeset.
func (a *App) Walkthrough(ctx context.Context, s *Session, req WalkthroughRequest) (store.Walkthrough, error) {
	if !req.Regenerate {
		saved, err := a.SavedWalkthrough(s, req.Provider)
		if err != nil {
			return store.Walkthrough{}, err
		}
		if saved != nil {
			return *saved, nil
		}
	}
	if strings.TrimSpace(s.DiffText) == "" {
		return store.Walkthrough{}, fmt.Errorf("nothing to summarise: %s has no changes", s.Title)
	}
	provider, err := a.AI.Resolve(ctx, req.Provider)
	if err != nil {
		return store.Walkthrough{}, err
	}

	body, err := provider.Walkthrough(ctx, aiRequest(s, req.Instruction))
	if err != nil {
		return store.Walkthrough{}, err
	}

	result := store.Walkthrough{
		Target:      s.Target,
		Fingerprint: store.Fingerprint(s.DiffText),
		Provider:    provider.Name(),
		Body:        body,
	}
	if err := a.StateFor(s).Walkthroughs.Save(result); err != nil {
		return store.Walkthrough{}, err
	}
	return result, nil
}
