package forge

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/ziadalzarka/peel/internal/exec"
)

// GitHubProvider reads pull requests through the `gh` CLI.
//
// Shelling out to `gh` rather than calling the REST API directly means peel
// owns no authentication code: whatever `gh auth` is already configured with
// is what peel uses, including enterprise hosts and SSO.
type GitHubProvider struct {
	runner   exec.Runner
	binary   string
	lookPath func(string) bool
}

// GitHubOption configures a GitHubProvider.
type GitHubOption func(*GitHubProvider)

// WithGHBinary overrides the executable name, for tests or a custom install.
func WithGHBinary(name string) GitHubOption {
	return func(p *GitHubProvider) { p.binary = name }
}

// WithGHLookPath overrides binary detection, for tests.
func WithGHLookPath(fn func(string) bool) GitHubOption {
	return func(p *GitHubProvider) { p.lookPath = fn }
}

// NewGitHub returns a provider backed by the `gh` CLI.
func NewGitHub(runner exec.Runner, opts ...GitHubOption) *GitHubProvider {
	p := &GitHubProvider{runner: runner, binary: "gh", lookPath: exec.LookPath}
	for _, opt := range opts {
		opt(p)
	}
	return p
}

// Name implements Provider.
func (p *GitHubProvider) Name() string { return "github" }

// Description implements Provider.
func (p *GitHubProvider) Description() string {
	return "reads pull requests through the `gh` CLI, using your existing gh auth"
}

// Available implements Provider.
func (p *GitHubProvider) Available(context.Context) bool { return p.lookPath(p.binary) }

// urlPattern matches a pull request URL on github.com or an enterprise host.
var urlPattern = regexp.MustCompile(`^https?://[^/]+/([^/]+)/([^/]+)/pull/(\d+)`)

// slugPattern matches "owner/repo#123" and "owner/repo/123".
var slugPattern = regexp.MustCompile(`^([^/\s]+)/([^/#\s]+)[#/](\d+)$`)

// Parse implements Provider.
func (p *GitHubProvider) Parse(ctx context.Context, dir, ref string) (Ref, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Ref{}, fmt.Errorf("no pull request given")
	}

	if m := urlPattern.FindStringSubmatch(ref); m != nil {
		n, err := strconv.Atoi(m[3])
		if err != nil {
			return Ref{}, fmt.Errorf("pull request %q: %w", ref, err)
		}
		return Ref{Owner: m[1], Repo: strings.TrimSuffix(m[2], ".git"), Number: n}, nil
	}

	if m := slugPattern.FindStringSubmatch(ref); m != nil {
		n, err := strconv.Atoi(m[3])
		if err != nil {
			return Ref{}, fmt.Errorf("pull request %q: %w", ref, err)
		}
		return Ref{Owner: m[1], Repo: m[2], Number: n}, nil
	}

	// A bare number resolves against whichever repository dir belongs to.
	number, err := strconv.Atoi(strings.TrimPrefix(ref, "#"))
	if err != nil {
		return Ref{}, fmt.Errorf("cannot read %q as a pull request; use a number, owner/repo#number, or a URL", ref)
	}
	owner, repo, err := p.currentRepo(ctx, dir)
	if err != nil {
		return Ref{}, err
	}
	return Ref{Owner: owner, Repo: repo, Number: number}, nil
}

// currentRepo asks gh which repository the directory belongs to.
func (p *GitHubProvider) currentRepo(ctx context.Context, dir string) (owner, repo string, err error) {
	res, err := p.runner.Run(ctx, exec.Command{
		Name: p.binary,
		Args: []string{"repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner"},
		Dir:  dir,
	})
	if err != nil {
		return "", "", fmt.Errorf("determine the current repository (pass owner/repo#number instead): %w", err)
	}

	slug := strings.TrimSpace(string(res.Stdout))
	owner, repo, ok := strings.Cut(slug, "/")
	if !ok || owner == "" || repo == "" {
		return "", "", fmt.Errorf("gh reported an unusable repository name %q", slug)
	}
	return owner, repo, nil
}

// ghPullRequest mirrors the subset of `gh pr view --json` peel consumes.
type ghPullRequest struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Author struct {
		Login string `json:"login"`
	} `json:"author"`
	BaseRefName string `json:"baseRefName"`
	HeadRefName string `json:"headRefName"`
	HeadRefOid  string `json:"headRefOid"`
	URL         string `json:"url"`
	State       string `json:"state"`
	IsDraft     bool   `json:"isDraft"`
}

// prFields are the fields requested from `gh pr view`.
var prFields = strings.Join([]string{
	"number", "title", "body", "author",
	"baseRefName", "headRefName", "headRefOid", "url", "state", "isDraft",
}, ",")

// Fetch implements Provider.
func (p *GitHubProvider) Fetch(ctx context.Context, ref Ref) (*PullRequest, error) {
	if !ref.Valid() {
		return nil, fmt.Errorf("incomplete pull request reference %+v", ref)
	}
	number := strconv.Itoa(ref.Number)

	res, err := p.runner.Run(ctx, exec.Command{
		Name: p.binary,
		Args: []string{"pr", "view", number, "--repo", ref.Slug(), "--json", prFields},
	})
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", ref, err)
	}

	var meta ghPullRequest
	if err := json.Unmarshal(res.Stdout, &meta); err != nil {
		return nil, fmt.Errorf("fetch %s: parse gh output: %w", ref, err)
	}

	diffRes, err := p.runner.Run(ctx, exec.Command{
		Name: p.binary,
		Args: []string{"pr", "diff", number, "--repo", ref.Slug()},
	})
	if err != nil {
		return nil, fmt.Errorf("fetch diff for %s: %w", ref, err)
	}

	return &PullRequest{
		Ref:     ref,
		Title:   meta.Title,
		Body:    meta.Body,
		Author:  meta.Author.Login,
		BaseRef: meta.BaseRefName,
		HeadRef: meta.HeadRefName,
		HeadSHA: meta.HeadRefOid,
		URL:     meta.URL,
		State:   meta.State,
		Draft:   meta.IsDraft,
		Diff:    string(diffRes.Stdout),
	}, nil
}

func (p *GitHubProvider) FileContent(ctx context.Context, ref Ref, rev, path string) (string, error) {
	if !ref.Valid() {
		return "", fmt.Errorf("incomplete pull request reference %+v", ref)
	}
	if rev == "" || path == "" {
		return "", fmt.Errorf("read a file of %s: a revision and a path are required", ref)
	}

	endpoint := fmt.Sprintf("repos/%s/%s/contents/%s?ref=%s",
		ref.Owner, ref.Repo, escapePath(path), url.QueryEscape(rev))
	res, err := p.runner.Run(ctx, exec.Command{
		Name: p.binary,
		Args: []string{"api", "-H", "Accept: application/vnd.github.raw", endpoint},
	})
	if err != nil {
		return "", fmt.Errorf("read %s at %s in %s: %w", path, rev, ref, err)
	}
	return string(res.Stdout), nil
}

func escapePath(path string) string {
	parts := strings.Split(path, "/")
	for i, part := range parts {
		parts[i] = url.PathEscape(part)
	}
	return strings.Join(parts, "/")
}

// reviewPayload is the request body for the create-review API.
type reviewPayload struct {
	Body     string                 `json:"body,omitempty"`
	Event    string                 `json:"event,omitempty"`
	Comments []reviewCommentPayload `json:"comments,omitempty"`
}

type reviewCommentPayload struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line,omitempty"`
	StartSide string `json:"start_side,omitempty"`
	Line      int    `json:"line"`
	Side      string `json:"side,omitempty"`
	Body      string `json:"body"`
}

type submitPayload struct {
	Body  string `json:"body,omitempty"`
	Event string `json:"event"`
}

type createdReview struct {
	ID     int64  `json:"id"`
	NodeID string `json:"node_id"`
}

const addFileThreadMutation = `mutation($review: ID!, $path: String!, $body: String!) {
  addPullRequestReviewThread(input: {pullRequestReviewId: $review, path: $path, body: $body, subjectType: FILE}) {
    thread { id }
  }
}`

// SubmitReview implements Provider.
//
// This is the only operation in peel that writes to a service outside the
// user's machine. Callers confirm with the user first; nothing here does.
func (p *GitHubProvider) SubmitReview(ctx context.Context, ref Ref, review Review) error {
	if !ref.Valid() {
		return fmt.Errorf("incomplete pull request reference %+v", ref)
	}
	if err := review.Validate(); err != nil {
		return err
	}

	var onLines, onFiles []ReviewComment
	for _, c := range review.Comments {
		if c.OnFile() {
			onFiles = append(onFiles, c)
		} else {
			onLines = append(onLines, c)
		}
	}

	if len(onFiles) == 0 {
		_, err := p.createReview(ctx, ref, reviewPayload{
			Body:     review.Body,
			Event:    string(review.Event),
			Comments: lineCommentPayloads(onLines),
		})
		if err != nil {
			return fmt.Errorf("submit review to %s: %w", ref, err)
		}
		return nil
	}

	pending, err := p.createReview(ctx, ref, reviewPayload{Comments: lineCommentPayloads(onLines)})
	if err != nil {
		return fmt.Errorf("start a review on %s: %w", ref, err)
	}
	if err := p.finishReview(ctx, ref, pending, review.Body, review.Event, onFiles); err != nil {
		if delErr := p.deletePendingReview(ctx, ref, pending); delErr != nil {
			return fmt.Errorf("submit review to %s: %w; deleting the pending review also failed: %v", ref, err, delErr)
		}
		return fmt.Errorf("submit review to %s: %w", ref, err)
	}
	return nil
}

func lineCommentPayloads(comments []ReviewComment) []reviewCommentPayload {
	var out []reviewCommentPayload
	for _, c := range comments {
		side := c.Side
		if side == "" {
			side = "RIGHT"
		}
		payload := reviewCommentPayload{Path: c.Path, Line: c.Line, Side: side, Body: c.Body}
		if c.EndLine > c.Line {
			payload.StartLine, payload.StartSide, payload.Line = c.Line, side, c.EndLine
		}
		out = append(out, payload)
	}
	return out
}

func (p *GitHubProvider) reviewsEndpoint(ref Ref) string {
	return fmt.Sprintf("repos/%s/%s/pulls/%d/reviews", ref.Owner, ref.Repo, ref.Number)
}

func (p *GitHubProvider) createReview(ctx context.Context, ref Ref, payload reviewPayload) (createdReview, error) {
	body, err := json.Marshal(payload)
	if err != nil {
		return createdReview{}, fmt.Errorf("encode review: %w", err)
	}
	res, err := p.runner.Run(ctx, exec.Command{
		Name:  p.binary,
		Args:  []string{"api", "--method", "POST", p.reviewsEndpoint(ref), "--input", "-"},
		Stdin: strings.NewReader(string(body)),
	})
	if err != nil {
		return createdReview{}, apiFailure(res, err)
	}
	var created createdReview
	if payload.Event == "" {
		if err := json.Unmarshal(res.Stdout, &created); err != nil || created.ID == 0 || created.NodeID == "" {
			return createdReview{}, fmt.Errorf("read the pending review gh created: %q", strings.TrimSpace(string(res.Stdout)))
		}
	}
	return created, nil
}

func (p *GitHubProvider) finishReview(ctx context.Context, ref Ref, pending createdReview, body string, event ReviewEvent, onFiles []ReviewComment) error {
	for _, c := range onFiles {
		_, err := p.runner.Run(ctx, exec.Command{
			Name: p.binary,
			Args: []string{"api", "graphql", "-f", "query=" + addFileThreadMutation,
				"-f", "review=" + pending.NodeID, "-f", "path=" + c.Path, "-f", "body=" + c.Body},
		})
		if err != nil {
			return fmt.Errorf("add the note on %s: %w", c.Path, err)
		}
	}

	payload, err := json.Marshal(submitPayload{Body: body, Event: string(event)})
	if err != nil {
		return fmt.Errorf("encode review: %w", err)
	}
	res, err := p.runner.Run(ctx, exec.Command{
		Name:  p.binary,
		Args:  []string{"api", "--method", "POST", fmt.Sprintf("%s/%d/events", p.reviewsEndpoint(ref), pending.ID), "--input", "-"},
		Stdin: strings.NewReader(string(payload)),
	})
	if err != nil {
		return apiFailure(res, err)
	}
	return nil
}

func (p *GitHubProvider) deletePendingReview(ctx context.Context, ref Ref, pending createdReview) error {
	res, err := p.runner.Run(ctx, exec.Command{
		Name: p.binary,
		Args: []string{"api", "--method", "DELETE", fmt.Sprintf("%s/%d", p.reviewsEndpoint(ref), pending.ID)},
	})
	if err != nil {
		return apiFailure(res, err)
	}
	return nil
}

type gitHubError struct {
	message string
	status  string
	details []string
	err     error
}

func (e *gitHubError) Error() string {
	msg := "GitHub said " + e.message
	if e.status != "" {
		msg += " (HTTP " + e.status + ")"
	}
	if len(e.details) > 0 {
		msg += ": " + strings.Join(e.details, "; ")
	}
	return msg
}

func (e *gitHubError) Unwrap() error { return e.err }

func apiFailure(res exec.Result, err error) error {
	var body struct {
		Message string            `json:"message"`
		Status  string            `json:"status"`
		Errors  []json.RawMessage `json:"errors"`
	}
	if json.Unmarshal(res.Stdout, &body) != nil || body.Message == "" {
		return err
	}
	out := &gitHubError{message: body.Message, status: body.Status, err: err}
	for _, raw := range body.Errors {
		if detail := errorDetail(raw); detail != "" {
			out.details = append(out.details, detail)
		}
	}
	return out
}

func errorDetail(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return text
	}
	var field struct {
		Message string `json:"message"`
		Field   string `json:"field"`
		Code    string `json:"code"`
	}
	if json.Unmarshal(raw, &field) != nil {
		return string(raw)
	}
	if field.Message != "" {
		return field.Message
	}
	return strings.TrimSpace(field.Field + " " + field.Code)
}

func (p *GitHubProvider) Login(ctx context.Context) (string, error) {
	res, err := p.runner.Run(ctx, exec.Command{
		Name: p.binary,
		Args: []string{"api", "user", "--jq", ".login"},
	})
	if err != nil {
		return "", fmt.Errorf("read the gh login: %w", err)
	}
	return strings.TrimSpace(string(res.Stdout)), nil
}

const reviewThreadsQuery = `query($owner: String!, $repo: String!, $number: Int!, $cursor: String) {
  repository(owner: $owner, name: $repo) {
    pullRequest(number: $number) {
      reviewThreads(first: 100, after: $cursor) {
        pageInfo { hasNextPage endCursor }
        nodes {
          isResolved isOutdated path line startLine diffSide subjectType
          comments(first: 100) {
            nodes { fullDatabaseId body createdAt author { login } }
          }
        }
      }
    }
  }
}`

type ghReviewThreads struct {
	Data struct {
		Repository struct {
			PullRequest struct {
				ReviewThreads struct {
					PageInfo struct {
						HasNextPage bool   `json:"hasNextPage"`
						EndCursor   string `json:"endCursor"`
					} `json:"pageInfo"`
					Nodes []ghReviewThread `json:"nodes"`
				} `json:"reviewThreads"`
			} `json:"pullRequest"`
		} `json:"repository"`
	} `json:"data"`
}

type ghReviewThread struct {
	IsResolved  bool   `json:"isResolved"`
	IsOutdated  bool   `json:"isOutdated"`
	Path        string `json:"path"`
	Line        *int   `json:"line"`
	StartLine   *int   `json:"startLine"`
	DiffSide    string `json:"diffSide"`
	SubjectType string `json:"subjectType"`
	Comments    struct {
		Nodes []struct {
			FullDatabaseID string    `json:"fullDatabaseId"`
			Body           string    `json:"body"`
			CreatedAt      time.Time `json:"createdAt"`
			Author         *struct {
				Login string `json:"login"`
			} `json:"author"`
		} `json:"nodes"`
	} `json:"comments"`
}

func (p *GitHubProvider) Comments(ctx context.Context, ref Ref) ([]RemoteComment, error) {
	if !ref.Valid() {
		return nil, fmt.Errorf("incomplete pull request reference %+v", ref)
	}
	var out []RemoteComment
	cursor := ""
	for {
		args := []string{"api", "graphql", "-f", "query=" + reviewThreadsQuery,
			"-f", "owner=" + ref.Owner, "-f", "repo=" + ref.Repo, "-F", "number=" + strconv.Itoa(ref.Number)}
		if cursor != "" {
			args = append(args, "-f", "cursor="+cursor)
		}
		res, err := p.runner.Run(ctx, exec.Command{Name: p.binary, Args: args})
		if err != nil {
			return nil, fmt.Errorf("read review comments on %s: %w", ref, err)
		}
		var page ghReviewThreads
		if err := json.Unmarshal(res.Stdout, &page); err != nil {
			return nil, fmt.Errorf("read review comments on %s: parse gh output: %w", ref, err)
		}
		threads := page.Data.Repository.PullRequest.ReviewThreads
		for _, thread := range threads.Nodes {
			out = append(out, thread.remoteComments()...)
		}
		if !threads.PageInfo.HasNextPage || threads.PageInfo.EndCursor == "" {
			return out, nil
		}
		cursor = threads.PageInfo.EndCursor
	}
}

func (t ghReviewThread) remoteComments() []RemoteComment {
	if t.IsOutdated {
		return nil
	}
	line, endLine := 0, 0
	switch {
	case t.Line != nil:
		line = *t.Line
		if t.StartLine != nil && *t.StartLine < line {
			line, endLine = *t.StartLine, *t.Line
		}
	case t.SubjectType != "FILE":
		return nil
	}
	out := make([]RemoteComment, 0, len(t.Comments.Nodes))
	for _, c := range t.Comments.Nodes {
		author := "ghost"
		if c.Author != nil && c.Author.Login != "" {
			author = c.Author.Login
		}
		out = append(out, RemoteComment{
			ID:        c.FullDatabaseID,
			Path:      t.Path,
			Line:      line,
			EndLine:   endLine,
			Side:      t.DiffSide,
			Body:      c.Body,
			Author:    author,
			CreatedAt: c.CreatedAt,
			Resolved:  t.IsResolved,
		})
	}
	return out
}
