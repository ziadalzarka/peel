package forge

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/ziadalzarka/peel/internal/exec"
)

func newGitHub(runner exec.Runner) *GitHubProvider {
	return NewGitHub(runner, WithGHLookPath(func(string) bool { return true }))
}

func TestParseReferenceForms(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want Ref
	}{
		{"url", "https://github.com/cli/cli/pull/412", Ref{"cli", "cli", 412}},
		{"url with trailing path", "https://github.com/cli/cli/pull/412/files", Ref{"cli", "cli", 412}},
		{"enterprise url", "https://git.corp.example/team/svc/pull/7", Ref{"team", "svc", 7}},
		{"http url", "http://github.com/o/r/pull/9", Ref{"o", "r", 9}},
		{"slug with hash", "cli/cli#412", Ref{"cli", "cli", 412}},
		{"slug with slash", "cli/cli/412", Ref{"cli", "cli", 412}},
	}

	p := newGitHub(exec.NewFakeRunner())
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := p.Parse(context.Background(), "", tt.in)
			if err != nil {
				t.Fatalf("Parse(%q): %v", tt.in, err)
			}
			if got != tt.want {
				t.Errorf("Parse(%q) = %+v, want %+v", tt.in, got, tt.want)
			}
		})
	}
}

func TestParseBareNumberUsesCurrentRepo(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh repo view", "ziadalzarka/peel\n")
	p := newGitHub(runner)

	got, err := p.Parse(context.Background(), "/repo", "412")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if want := (Ref{"ziadalzarka", "peel", 412}); got != want {
		t.Errorf("Parse(412) = %+v, want %+v", got, want)
	}
	// The lookup must run in the repository being reviewed, not the cwd.
	if dir := runner.Calls()[0].Cmd.Dir; dir != "/repo" {
		t.Errorf("gh ran in %q, want /repo", dir)
	}
}

func TestParseBareNumberWithLeadingHash(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh repo view", "o/r\n")
	got, err := newGitHub(runner).Parse(context.Background(), "", "#7")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got.Number != 7 {
		t.Errorf("Number = %d, want 7", got.Number)
	}
}

func TestParseRejectsNonsense(t *testing.T) {
	p := newGitHub(exec.NewFakeRunner())
	for _, in := range []string{"", "   ", "not-a-pr", "owner/repo"} {
		t.Run(in, func(t *testing.T) {
			if _, err := p.Parse(context.Background(), "", in); err == nil {
				t.Fatalf("Parse(%q) succeeded, want an error", in)
			}
		})
	}
}

func TestParseSuggestsFallbackWhenRepoUnknown(t *testing.T) {
	runner := exec.NewFakeRunner().RespondErr("gh repo view", "no git remote found", 1)

	_, err := newGitHub(runner).Parse(context.Background(), "", "412")
	if err == nil {
		t.Fatal("Parse succeeded with no resolvable repository")
	}
	if !strings.Contains(err.Error(), "owner/repo#number") {
		t.Errorf("error = %v, want it to suggest the explicit form", err)
	}
}

const prJSON = `{
  "number": 412,
  "title": "Drop the document key",
  "body": "Removes the key from the model.",
  "author": {"login": "ziadalzarka"},
  "baseRefName": "main",
  "headRefName": "feature/drop-key",
  "headRefOid": "9f2c1ab0d4e5f60718293a4b5c6d7e8f90123456",
  "url": "https://github.com/cli/cli/pull/412",
  "state": "OPEN",
  "isDraft": true
}`

func TestFetch(t *testing.T) {
	const diff = "diff --git a/f.go b/f.go\n--- a/f.go\n+++ b/f.go\n@@ -1 +1 @@\n-a\n+b\n"
	runner := exec.NewFakeRunner().
		Respond("gh pr view 412 --repo cli/cli --json", prJSON).
		Respond("gh pr diff 412 --repo cli/cli", diff)

	got, err := newGitHub(runner).Fetch(context.Background(), Ref{"cli", "cli", 412})
	if err != nil {
		t.Fatalf("Fetch: %v", err)
	}

	if got.Title != "Drop the document key" {
		t.Errorf("Title = %q", got.Title)
	}
	if got.Author != "ziadalzarka" {
		t.Errorf("Author = %q", got.Author)
	}
	if got.BaseRef != "main" || got.HeadRef != "feature/drop-key" {
		t.Errorf("refs = %q..%q", got.BaseRef, got.HeadRef)
	}
	if got.HeadSHA != "9f2c1ab0d4e5f60718293a4b5c6d7e8f90123456" {
		t.Errorf("HeadSHA = %q", got.HeadSHA)
	}
	if !got.Draft {
		t.Error("Draft = false, want true")
	}
	if got.Diff != diff {
		t.Errorf("Diff = %q", got.Diff)
	}
}

func TestFetchRejectsIncompleteRef(t *testing.T) {
	p := newGitHub(exec.NewFakeRunner())
	for _, ref := range []Ref{{}, {Owner: "o"}, {Owner: "o", Repo: "r"}} {
		if _, err := p.Fetch(context.Background(), ref); err == nil {
			t.Errorf("Fetch(%+v) succeeded, want an error", ref)
		}
	}
}

func TestFetchSurfacesGHError(t *testing.T) {
	runner := exec.NewFakeRunner().RespondErr("gh pr view", "could not resolve to a PullRequest", 1)

	_, err := newGitHub(runner).Fetch(context.Background(), Ref{"cli", "cli", 999})
	if err == nil {
		t.Fatal("Fetch succeeded despite a gh failure")
	}
	if !strings.Contains(err.Error(), "could not resolve") {
		t.Errorf("error = %v, want gh's stderr surfaced", err)
	}
}

func TestFetchRejectsMalformedJSON(t *testing.T) {
	runner := exec.NewFakeRunner().
		Respond("gh pr view", "{not json").
		Respond("gh pr diff", "")

	if _, err := newGitHub(runner).Fetch(context.Background(), Ref{"o", "r", 1}); err == nil {
		t.Fatal("Fetch accepted malformed JSON")
	}
}

func TestFileContentReadsTheHostAtTheHeadCommit(t *testing.T) {
	const file = "package main\n\nfunc main() {}\n"
	runner := exec.NewFakeRunner().Respond("gh api", file)

	got, err := newGitHub(runner).FileContent(context.Background(), Ref{"cli", "cli", 412}, "deadbeef", "cmd/gh/main.go")
	if err != nil {
		t.Fatalf("FileContent: %v", err)
	}
	if got != file {
		t.Errorf("FileContent = %q, want %q", got, file)
	}

	args := strings.Join(runner.Calls()[0].Cmd.Args, " ")
	if want := "repos/cli/cli/contents/cmd/gh/main.go?ref=deadbeef"; !strings.Contains(args, want) {
		t.Errorf("gh args = %q, want the endpoint %q", args, want)
	}
	if !strings.Contains(args, "Accept: application/vnd.github.raw") {
		t.Errorf("gh args = %q, want the raw media type", args)
	}
}

func TestFileContentEscapesThePath(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh api", "")

	if _, err := newGitHub(runner).FileContent(context.Background(), Ref{"o", "r", 1}, "abc123", "docs/a b#c.md"); err != nil {
		t.Fatalf("FileContent: %v", err)
	}

	args := strings.Join(runner.Calls()[0].Cmd.Args, " ")
	if want := "repos/o/r/contents/docs/a%20b%23c.md?ref=abc123"; !strings.Contains(args, want) {
		t.Errorf("gh args = %q, want the endpoint %q", args, want)
	}
}

func TestFileContentRejectsWhatItCannotRead(t *testing.T) {
	p := newGitHub(exec.NewFakeRunner())
	if _, err := p.FileContent(context.Background(), Ref{Owner: "o"}, "abc", "main.go"); err == nil {
		t.Error("FileContent accepted an incomplete reference")
	}
	if _, err := p.FileContent(context.Background(), Ref{"o", "r", 1}, "", "main.go"); err == nil {
		t.Error("FileContent accepted an empty revision")
	}
	if _, err := p.FileContent(context.Background(), Ref{"o", "r", 1}, "abc", ""); err == nil {
		t.Error("FileContent accepted an empty path")
	}
}

func TestFileContentSurfacesGHError(t *testing.T) {
	runner := exec.NewFakeRunner().RespondErr("gh api", "gh: Not Found (HTTP 404)", 1)

	_, err := newGitHub(runner).FileContent(context.Background(), Ref{"o", "r", 1}, "abc", "gone.go")
	if err == nil {
		t.Fatal("FileContent succeeded despite a gh failure")
	}
	if !strings.Contains(err.Error(), "Not Found") {
		t.Errorf("error = %v, want gh's stderr surfaced", err)
	}
}

func TestSubmitReviewPayload(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh api", "{}")

	review := Review{
		Body:  "A couple of things",
		Event: EventRequestChanges,
		Comments: []ReviewComment{
			{Path: "src/main.go", Line: 42, Body: "this leaks the tx"},
			{Path: "src/auth.go", Line: 7, Side: "LEFT", Body: "why was this removed?"},
		},
	}
	if err := newGitHub(runner).SubmitReview(context.Background(), Ref{"cli", "cli", 412}, review); err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}

	call := runner.Calls()[0]
	if got := call.Cmd.String(); !strings.Contains(got, "repos/cli/cli/pulls/412/reviews") {
		t.Errorf("endpoint = %q", got)
	}
	if !strings.Contains(call.Cmd.String(), "--method POST") {
		t.Errorf("command = %q, want a POST", call.Cmd.String())
	}

	var payload reviewPayload
	if err := json.Unmarshal([]byte(call.Stdin), &payload); err != nil {
		t.Fatalf("payload is not valid JSON: %v\n%s", err, call.Stdin)
	}
	if payload.Event != "REQUEST_CHANGES" {
		t.Errorf("Event = %q", payload.Event)
	}
	if payload.Body != "A couple of things" {
		t.Errorf("Body = %q", payload.Body)
	}
	if len(payload.Comments) != 2 {
		t.Fatalf("got %d comments, want 2", len(payload.Comments))
	}
	// An unset side must default to the changed file, not be omitted.
	if payload.Comments[0].Side != "RIGHT" {
		t.Errorf("comment 0 Side = %q, want RIGHT by default", payload.Comments[0].Side)
	}
	if payload.Comments[1].Side != "LEFT" {
		t.Errorf("comment 1 Side = %q, want LEFT preserved", payload.Comments[1].Side)
	}
}

func TestSubmitReviewBodyOnly(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh api", "{}")

	err := newGitHub(runner).SubmitReview(context.Background(), Ref{"o", "r", 1},
		Review{Body: "looks good", Event: EventApprove})
	if err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}

	var payload reviewPayload
	if err := json.Unmarshal([]byte(runner.LastStdin()), &payload); err != nil {
		t.Fatalf("payload: %v", err)
	}
	if len(payload.Comments) != 0 {
		t.Errorf("Comments = %v, want none", payload.Comments)
	}
}

func TestSubmitReviewApprovalNeedsNoBody(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh api", "{}")

	err := newGitHub(runner).SubmitReview(context.Background(), Ref{"o", "r", 1},
		Review{Event: EventApprove})
	if err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}

	if got, want := runner.LastStdin(), `{"event":"APPROVE"}`; got != want {
		t.Errorf("payload = %s, want %s", got, want)
	}
}

func TestSubmitReviewSendsARunOfLinesAsARange(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh api", "{}")

	review := Review{
		Event: EventComment,
		Comments: []ReviewComment{
			{Path: "a.go", Line: 10, EndLine: 14, Side: "LEFT", Body: "this block"},
			{Path: "a.go", Line: 20, EndLine: 20, Body: "one line"},
		},
	}
	if err := newGitHub(runner).SubmitReview(context.Background(), Ref{"o", "r", 1}, review); err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}

	var payload reviewPayload
	if err := json.Unmarshal([]byte(runner.LastStdin()), &payload); err != nil {
		t.Fatalf("payload: %v", err)
	}
	want := []reviewCommentPayload{
		{Path: "a.go", StartLine: 10, StartSide: "LEFT", Line: 14, Side: "LEFT", Body: "this block"},
		{Path: "a.go", Line: 20, Side: "RIGHT", Body: "one line"},
	}
	if !reflect.DeepEqual(payload.Comments, want) {
		t.Errorf("comments = %+v, want %+v", payload.Comments, want)
	}
}

func fileReviewRunner(failOn string) *exec.FakeRunner {
	return exec.NewFakeRunner().RespondFunc("gh api", func(_ context.Context, cmd exec.Command) (exec.Result, error) {
		line := cmd.String()
		if failOn != "" && strings.Contains(line, failOn) {
			return exec.Result{}, errors.New("HTTP 422")
		}
		if strings.HasSuffix(line, "pulls/412/reviews --input -") {
			return exec.Result{Stdout: []byte(`{"id":77,"node_id":"PRR_77","state":"PENDING"}`)}, nil
		}
		return exec.Result{Stdout: []byte("{}")}, nil
	})
}

func TestSubmitReviewWithAFileCommentGoesThroughAPendingReview(t *testing.T) {
	runner := fileReviewRunner("")

	review := Review{
		Event: EventRequestChanges,
		Comments: []ReviewComment{
			{Path: "src/main.go", Line: 42, Body: "this leaks the tx"},
			{Path: "db/V1__init.sql", Body: "split this migration"},
		},
	}
	if err := newGitHub(runner).SubmitReview(context.Background(), Ref{"cli", "cli", 412}, review); err != nil {
		t.Fatalf("SubmitReview: %v", err)
	}

	calls := runner.Calls()
	if len(calls) != 3 {
		t.Fatalf("got %d gh calls, want 3: %v", len(calls), calls)
	}

	var pending reviewPayload
	if err := json.Unmarshal([]byte(calls[0].Stdin), &pending); err != nil {
		t.Fatalf("pending payload: %v\n%s", err, calls[0].Stdin)
	}
	if pending.Event != "" {
		t.Errorf("pending review Event = %q, want none so it stays pending", pending.Event)
	}
	if len(pending.Comments) != 1 || pending.Comments[0].Path != "src/main.go" {
		t.Errorf("pending review comments = %+v, want only the line comment", pending.Comments)
	}

	thread := calls[1].Cmd.String()
	for _, want := range []string{"api graphql", "subjectType: FILE", "review=PRR_77", "path=db/V1__init.sql", "body=split this migration"} {
		if !strings.Contains(thread, want) {
			t.Errorf("thread call = %q, want %q in it", thread, want)
		}
	}

	submit := calls[2]
	if got := submit.Cmd.String(); !strings.Contains(got, "--method POST repos/cli/cli/pulls/412/reviews/77/events") {
		t.Errorf("submit call = %q", got)
	}
	if got, want := submit.Stdin, `{"event":"REQUEST_CHANGES"}`; got != want {
		t.Errorf("submit payload = %s, want %s", got, want)
	}
}

func TestSubmitReviewDeletesThePendingReviewWhenAFileCommentFails(t *testing.T) {
	runner := fileReviewRunner("api graphql")

	review := Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", Body: "x"}}}
	err := newGitHub(runner).SubmitReview(context.Background(), Ref{"o", "r", 412}, review)
	if err == nil || !strings.Contains(err.Error(), "422") {
		t.Fatalf("err = %v, want the failure", err)
	}

	calls := runner.Calls()
	last := calls[len(calls)-1].Cmd.String()
	if !strings.Contains(last, "--method DELETE repos/o/r/pulls/412/reviews/77") {
		t.Errorf("last call = %q, want the pending review deleted", last)
	}
	for _, c := range calls {
		if strings.Contains(c.Cmd.String(), "/events") {
			t.Errorf("the review was submitted despite the failure: %q", c.Cmd.String())
		}
	}
}

func TestSubmitReviewValidation(t *testing.T) {
	tests := []struct {
		name   string
		review Review
	}{
		{"unknown event", Review{Body: "x", Event: "MAYBE"}},
		{"empty review", Review{Event: EventComment}},
		{"empty request for changes", Review{Event: EventRequestChanges}},
		{"approval with a comment with no body", Review{Event: EventApprove, Comments: []ReviewComment{{Path: "f.go", Line: 1}}}},
		{"comment with no path", Review{Event: EventComment, Comments: []ReviewComment{{Line: 1, Body: "x"}}}},
		{"comment with no body", Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", Line: 1}}}},
		{"comment with a negative line", Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", Line: -1, Body: "x"}}}},
		{"comment ending before it starts", Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", Line: 5, EndLine: 4, Body: "x"}}}},
		{"comment with an end line and no line", Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", EndLine: 4, Body: "x"}}}},
		{"comment with bad side", Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", Line: 1, Body: "x", Side: "MIDDLE"}}}},
	}

	// A failed validation must not reach the network.
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runner := exec.NewFakeRunner()
			err := newGitHub(runner).SubmitReview(context.Background(), Ref{"o", "r", 1}, tt.review)
			if err == nil {
				t.Fatal("SubmitReview succeeded, want a validation error")
			}
			if len(runner.Calls()) != 0 {
				t.Errorf("an invalid review still called gh: %v", runner.Calls())
			}
		})
	}
}

func TestSubmitReviewSurfacesGHError(t *testing.T) {
	runner := exec.NewFakeRunner().RespondErr("gh api", "HTTP 422: line must be part of the diff", 1)

	err := newGitHub(runner).SubmitReview(context.Background(), Ref{"o", "r", 1},
		Review{Body: "x", Event: EventComment})
	if err == nil {
		t.Fatal("SubmitReview succeeded despite an API failure")
	}
	if !strings.Contains(err.Error(), "422") {
		t.Errorf("error = %v, want the API error surfaced", err)
	}
}

func refusingRunner(body string) *exec.FakeRunner {
	return exec.NewFakeRunner().RespondFunc("gh api", func(_ context.Context, cmd exec.Command) (exec.Result, error) {
		stderr := "gh: Unprocessable Entity (HTTP 422)"
		return exec.Result{Stdout: []byte(body), Stderr: []byte(stderr), ExitCode: 1},
			&exec.ExitError{Cmd: cmd, ExitCode: 1, Stderr: stderr}
	})
}

func TestSubmitReviewSaysWhatGitHubRefused(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{
			"errors as text",
			`{"message":"Unprocessable Entity","errors":["Line could not be resolved"],"status":"422"}`,
			"submit review to o/r#1: GitHub said Unprocessable Entity (HTTP 422): Line could not be resolved",
		},
		{
			"errors as fields",
			`{"message":"Validation Failed","errors":[{"resource":"PullRequestReviewComment","field":"line","code":"invalid"}],"status":"422"}`,
			"submit review to o/r#1: GitHub said Validation Failed (HTTP 422): line invalid",
		},
		{
			"no status or details",
			`{"message":"Not Found"}`,
			"submit review to o/r#1: GitHub said Not Found",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			review := Review{Event: EventComment, Comments: []ReviewComment{{Path: "f.go", Line: 59, Body: "x"}}}
			err := newGitHub(refusingRunner(tt.body)).SubmitReview(context.Background(), Ref{"o", "r", 1}, review)
			if err == nil || err.Error() != tt.want {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) {
				t.Error("the gh exit error is no longer reachable through the error")
			}
		})
	}
}

func TestSubmitReviewKeepsGHErrorWhenTheBodyIsNotGitHubs(t *testing.T) {
	err := newGitHub(refusingRunner("not json")).SubmitReview(context.Background(), Ref{"o", "r", 1},
		Review{Body: "x", Event: EventComment})
	if err == nil || !strings.Contains(err.Error(), "gh: Unprocessable Entity (HTTP 422)") {
		t.Fatalf("err = %v, want gh's own message", err)
	}
}

func TestSubmitReviewWithAFileCommentSaysWhatGitHubRefused(t *testing.T) {
	review := Review{Event: EventComment, Comments: []ReviewComment{
		{Path: "f.go", Line: 59, Body: "x"},
		{Path: "g.go", Body: "y"},
	}}
	err := newGitHub(refusingRunner(`{"message":"Unprocessable Entity","errors":["Line could not be resolved"],"status":"422"}`)).
		SubmitReview(context.Background(), Ref{"o", "r", 1}, review)
	want := "start a review on o/r#1: GitHub said Unprocessable Entity (HTTP 422): Line could not be resolved"
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
}

func TestAvailability(t *testing.T) {
	present := NewGitHub(exec.NewFakeRunner(), WithGHLookPath(func(string) bool { return true }))
	if !present.Available(context.Background()) {
		t.Error("Available() = false with gh on PATH")
	}
	absent := NewGitHub(exec.NewFakeRunner(), WithGHLookPath(func(string) bool { return false }))
	if absent.Available(context.Background()) {
		t.Error("Available() = true without gh")
	}
}

func TestCustomBinary(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh-next repo view", "o/r\n")
	p := NewGitHub(runner,
		WithGHBinary("gh-next"),
		WithGHLookPath(func(string) bool { return true }),
	)

	if _, err := p.Parse(context.Background(), "", "1"); err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got := runner.Calls()[0].Cmd.Name; got != "gh-next" {
		t.Errorf("binary = %q", got)
	}
}

func TestRefRendering(t *testing.T) {
	r := Ref{Owner: "cli", Repo: "cli", Number: 412}
	if got := r.Slug(); got != "cli/cli" {
		t.Errorf("Slug() = %q", got)
	}
	if got := r.String(); got != "cli/cli#412" {
		t.Errorf("String() = %q", got)
	}
	if got := r.Target("github"); got != "github:cli/cli#412" {
		t.Errorf("Target() = %q", got)
	}
	if !r.Valid() {
		t.Error("Valid() = false for a complete ref")
	}
	if (Ref{Owner: "cli", Repo: "cli"}).Valid() {
		t.Error("Valid() = true for a ref with no number")
	}
}

func TestPullRequestDescribe(t *testing.T) {
	tests := []struct {
		name string
		pr   PullRequest
		want string
	}{
		{
			name: "full",
			pr:   PullRequest{Ref: Ref{Number: 412}, Title: "Drop key", Author: "ziad", Draft: true},
			want: "#412 Drop key · ziad · draft",
		},
		{
			name: "no author",
			pr:   PullRequest{Ref: Ref{Number: 7}, Title: "Fix"},
			want: "#7 Fix",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.pr.Describe(); got != tt.want {
				t.Errorf("Describe() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestReviewEventValid(t *testing.T) {
	for _, e := range []ReviewEvent{EventComment, EventApprove, EventRequestChanges} {
		if !e.Valid() {
			t.Errorf("%q.Valid() = false", e)
		}
	}
	if ReviewEvent("MERGE").Valid() {
		t.Error("MERGE reported as a valid review event")
	}
}

var _ Provider = (*GitHubProvider)(nil)

func TestLoginAsksGhWhoIsSignedIn(t *testing.T) {
	runner := exec.NewFakeRunner().Respond("gh api user", "octocat\n")

	got, err := newGitHub(runner).Login(context.Background())
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if got != "octocat" {
		t.Errorf("Login = %q, want octocat", got)
	}
}

func TestLoginReportsAGhThatIsNotSignedIn(t *testing.T) {
	runner := exec.NewFakeRunner().RespondErr("gh api user", "gh auth login", 4)

	if _, err := newGitHub(runner).Login(context.Background()); err == nil {
		t.Fatal("Login succeeded with gh signed out")
	}
}

const reviewThreadsFirstPage = `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":true,"endCursor":"next"},"nodes":[
{"isResolved":true,"isOutdated":false,"path":"go.mod","line":21,"startLine":21,"diffSide":"RIGHT","subjectType":"LINE","comments":{"nodes":[
  {"fullDatabaseId":"11","body":"pin this","createdAt":"2026-09-15T12:03:40Z","author":{"login":"octocat"}},
  {"fullDatabaseId":"12","body":"pinned","createdAt":"2026-09-15T12:05:00Z","author":{"login":"hubot"}}]}},
{"isResolved":false,"isOutdated":true,"path":"main.go","line":null,"startLine":null,"diffSide":"RIGHT","subjectType":"LINE","comments":{"nodes":[
  {"fullDatabaseId":"13","body":"gone","createdAt":"2026-09-15T12:06:00Z","author":{"login":"octocat"}}]}},
{"isResolved":false,"isOutdated":false,"path":"old.go","line":6,"startLine":4,"diffSide":"LEFT","subjectType":"LINE","comments":{"nodes":[
  {"fullDatabaseId":"14","body":"these three","createdAt":"2026-09-15T12:07:00Z","author":null}]}}
]}}}}}`

const reviewThreadsSecondPage = `{"data":{"repository":{"pullRequest":{"reviewThreads":{"pageInfo":{"hasNextPage":false,"endCursor":"end"},"nodes":[
{"isResolved":false,"isOutdated":false,"path":"README.md","line":null,"startLine":null,"diffSide":"RIGHT","subjectType":"FILE","comments":{"nodes":[
  {"fullDatabaseId":"15","body":"whole file","createdAt":"2026-09-15T12:08:00Z","author":{"login":"octocat"}}]}}
]}}}}}`

func TestCommentsReadsEveryThreadThatIsNotOutdated(t *testing.T) {
	runner := exec.NewFakeRunner().RespondFunc("gh api graphql", func(_ context.Context, cmd exec.Command) (exec.Result, error) {
		if strings.Contains(strings.Join(cmd.Args, " "), "cursor=next") {
			return exec.Result{Stdout: []byte(reviewThreadsSecondPage)}, nil
		}
		return exec.Result{Stdout: []byte(reviewThreadsFirstPage)}, nil
	})

	got, err := newGitHub(runner).Comments(context.Background(), Ref{"cli", "cli", 412})
	if err != nil {
		t.Fatalf("Comments: %v", err)
	}

	want := []RemoteComment{
		{ID: "11", Path: "go.mod", Line: 21, Side: "RIGHT", Body: "pin this", Author: "octocat", Resolved: true},
		{ID: "12", Path: "go.mod", Line: 21, Side: "RIGHT", Body: "pinned", Author: "hubot", Resolved: true},
		{ID: "14", Path: "old.go", Line: 4, EndLine: 6, Side: "LEFT", Body: "these three", Author: "ghost"},
		{ID: "15", Path: "README.md", Side: "RIGHT", Body: "whole file", Author: "octocat"},
	}
	if len(got) != len(want) {
		t.Fatalf("got %d comments, want %d: %+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i].CreatedAt.IsZero() {
			t.Errorf("comment %s has no creation time", got[i].ID)
		}
		g := got[i]
		g.CreatedAt = want[i].CreatedAt
		if g != want[i] {
			t.Errorf("comment %d = %+v, want %+v", i, g, want[i])
		}
	}

	calls := runner.Calls()
	if len(calls) != 2 {
		t.Fatalf("gh ran %d times, want one per page", len(calls))
	}
	first := strings.Join(calls[0].Cmd.Args, " ")
	if !strings.Contains(first, "-f owner=cli") || !strings.Contains(first, "-F number=412") {
		t.Errorf("first call = %q, want the owner as a string and the number as a number", first)
	}
}

func TestCommentsReportsAFailedRead(t *testing.T) {
	runner := exec.NewFakeRunner().RespondErr("gh api graphql", "HTTP 502", 1)

	if _, err := newGitHub(runner).Comments(context.Background(), Ref{"cli", "cli", 412}); err == nil {
		t.Fatal("Comments succeeded with gh failing")
	}
}
