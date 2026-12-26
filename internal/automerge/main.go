// Command automerge approves CI for pull requests that only change lexer rules,
// style entries or lexer test data, and merges those that have passed CI.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"testing/fstest"
	"time"

	"github.com/alecthomas/chroma/v3"
	"github.com/alecthomas/repr"
)

const (
	bot           = "github-actions[bot]"
	goTestsMarker = "<!-- auto-merge:go-tests -->"
	queuedMarker  = "<!-- auto-merge:queued -->"
	queuedLabel   = "automerge"
	queuedComment = "This PR is eligible to be merged automatically once CI passes. " +
		"PRs like this are merged once a day. " +
		"Each user is limited to one open PR at a time, so combine similar changes into a single PR."
	conflictComment = "This PR conflicts with `master`, so it can't be merged automatically. " +
		"Resolve the conflicts and push, and it will be merged once CI passes."
)

var (
	lexerPath    = regexp.MustCompile(`^lexers/embedded/[^/]+\.xml$`)
	stylePath    = regexp.MustCompile(`^styles/[^/]+\.xml$`)
	testdataPath = regexp.MustCompile(`^lexers/testdata/.+\.(actual|expected)$`)
)

type pullRequest struct {
	repo         string
	number       string
	base         string
	head         string
	changedFiles int
	mergeBase    string
	content      func(ctx context.Context, path, ref string) (string, error)
}

func newPullRequest(repo, number, base, head string, changedFiles int) *pullRequest {
	pr := &pullRequest{repo: repo, number: number, base: base, head: head, changedFiles: changedFiles}
	pr.content = pr.fetchContent
	return pr
}

func main() {
	log.SetFlags(0)
	log.SetPrefix("automerge: ")
	if len(os.Args) != 2 {
		log.Fatal("usage: automerge approve|merge")
	}
	ctx := context.Background()
	var err error
	switch os.Args[1] {
	case "approve":
		err = approve(ctx)
	case "merge":
		err = merge(ctx)
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		log.Fatal(err)
	}
}

func approve(ctx context.Context) error {
	changedFiles, err := strconv.Atoi(mustEnv("CHANGED_FILES"))
	if err != nil {
		return fmt.Errorf("CHANGED_FILES: %w", err)
	}
	pr := newPullRequest(mustEnv("REPO"), mustEnv("PR"), mustEnv("BASE_SHA"), mustEnv("HEAD_SHA"), changedFiles)
	reasons, err := pr.ineligibleReasons(ctx)
	if err != nil {
		return err
	}
	if len(reasons) > 0 {
		fmt.Printf("Not eligible: %s\n", strings.Join(reasons, "; "))
		return nil
	}

	fmt.Println("Eligible: approving CI and queueing for the daily merge")
	if err := pr.approveCIRuns(ctx); err != nil {
		return err
	}
	if err := pr.label(ctx, queuedLabel); err != nil {
		return err
	}
	return pr.commentOnce(ctx, queuedMarker, queuedComment)
}

func merge(ctx context.Context) error {
	repo := mustEnv("REPO")
	prs, err := queuedPullRequests(ctx, repo)
	if err != nil {
		return err
	}
	if mergeAll(ctx, prs, (*pullRequest).merge) == 0 {
		return nil
	}
	// GitHub does not run push workflows for merges made with the workflow's own token.
	if _, err := gh(ctx, "workflow", "run", "ci.yml", "--repo", repo, "--ref", "master"); err != nil {
		return fmt.Errorf("starting CI on master: %w", err)
	}
	fmt.Println("Started CI on master")
	return nil
}

// mergeAll merges each pull request in order, skipping any that cannot be merged,
// and returns the number merged.
func mergeAll(ctx context.Context, prs []*pullRequest, merge func(*pullRequest, context.Context) error) int {
	merged := 0
	for _, pr := range prs {
		if err := merge(pr, ctx); err != nil {
			fmt.Printf("Skipping #%s: %s\n", pr.number, err)
			continue
		}
		fmt.Printf("Merged #%s\n", pr.number)
		merged++
	}
	fmt.Printf("Merged %d pull requests\n", merged)
	return merged
}

// queuedPullRequests returns labelled, non-draft pull requests against master, oldest first.
func queuedPullRequests(ctx context.Context, repo string) ([]*pullRequest, error) {
	out, err := gh(ctx, "pr", "list", "--repo", repo, "--base", "master", "--limit", "1000",
		"--search", "draft:false sort:created-asc label:"+queuedLabel, "--json", "number,baseRefOid,headRefOid,changedFiles")
	if err != nil {
		return nil, err
	}
	var listed []struct {
		Number       int    `json:"number"`
		BaseRefOid   string `json:"baseRefOid"`
		HeadRefOid   string `json:"headRefOid"`
		ChangedFiles int    `json:"changedFiles"`
	}
	if err := json.Unmarshal([]byte(out), &listed); err != nil {
		return nil, fmt.Errorf("decoding pull requests: %w", err)
	}
	prs := make([]*pullRequest, 0, len(listed))
	for _, pr := range listed {
		prs = append(prs, newPullRequest(repo, strconv.Itoa(pr.Number), pr.BaseRefOid, pr.HeadRefOid, pr.ChangedFiles))
	}
	return prs, nil
}

func (pr *pullRequest) merge(ctx context.Context) error {
	// The label outlives later pushes, so the current head must be checked again.
	reasons, err := pr.ineligibleReasons(ctx)
	if err != nil {
		return err
	}
	if len(reasons) > 0 {
		return fmt.Errorf("not eligible: %s", strings.Join(reasons, "; "))
	}
	conflicts, err := pr.hasConflicts(ctx)
	if err != nil {
		return err
	}
	if conflicts {
		// Keyed on the head so that a push which still conflicts is flagged again.
		marker := fmt.Sprintf("<!-- auto-merge:conflict:%s -->", pr.head)
		if err := pr.commentOnce(ctx, marker, conflictComment); err != nil {
			return err
		}
		return errors.New("conflicts with master")
	}
	if _, err := gh(ctx, "pr", "checks", pr.number, "--repo", pr.repo, "--required"); err != nil {
		return fmt.Errorf("CI has not passed: %w", err)
	}
	_, err = gh(ctx, "pr", "merge", pr.number, "--repo", pr.repo, "--squash", "--match-head-commit", pr.head)
	return err
}

func (pr *pullRequest) hasConflicts(ctx context.Context) (bool, error) {
	// GitHub recomputes mergeability in the background after each push to master, and reports null until it is done.
	for range 12 {
		mergeable, err := gh(ctx, "api", fmt.Sprintf("repos/%s/pulls/%s", pr.repo, pr.number), "--jq", ".mergeable")
		if err != nil {
			return false, err
		}
		switch strings.TrimSpace(mergeable) {
		case "true":
			return false, nil
		case "false":
			return true, nil
		}
		time.Sleep(5 * time.Second)
	}
	return false, errors.New("GitHub has not determined whether it conflicts")
}

func mustEnv(name string) string {
	value := os.Getenv(name)
	if value == "" {
		log.Fatalf("%s is not set", name)
	}
	return value
}

func gh(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gh %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

func (pr *pullRequest) fetchContent(ctx context.Context, path, ref string) (string, error) {
	segments := strings.Split(path, "/")
	for i, segment := range segments {
		segments[i] = url.PathEscape(segment)
	}
	endpoint := fmt.Sprintf("repos/%s/contents/%s?ref=%s", pr.repo, strings.Join(segments, "/"), url.QueryEscape(ref))
	return gh(ctx, "api", "--allow-escape-sequences", "-H", "Accept: application/vnd.github.raw", endpoint)
}

func (pr *pullRequest) ineligibleReasons(ctx context.Context) ([]string, error) {
	mergeBase, err := gh(ctx, "api", fmt.Sprintf("repos/%s/compare/%s...%s", pr.repo, pr.base, pr.head), "--jq", ".merge_base_commit.sha")
	if err != nil {
		return nil, err
	}
	pr.mergeBase = strings.TrimSpace(mergeBase)

	files, err := pr.files(ctx)
	if err != nil {
		return nil, err
	}
	// The files API silently truncates at 3000 entries.
	if len(files) != pr.changedFiles {
		return []string{fmt.Sprintf("only %d of %d changed files could be listed", len(files), pr.changedFiles)}, nil
	}
	reasons, goTests, err := pr.review(ctx, files)
	if err != nil {
		return nil, err
	}
	if len(goTests) > 0 {
		if err := pr.commentOnGoTests(ctx, goTests); err != nil {
			return nil, err
		}
	}
	return reasons, nil
}

// review returns why files are ineligible, and the Go tests to flag if a lexer's syntax also changed.
func (pr *pullRequest) review(ctx context.Context, files []changedFile) (reasons, goTests []string, err error) {
	syntaxChanged := false
	for _, file := range files {
		reason, err := pr.fileReason(ctx, file.Status, file.Filename)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			reasons = append(reasons, reason)
		}
		switch {
		case strings.HasSuffix(file.Filename, "_test.go") && file.Status != "removed":
			goTests = append(goTests, file.Filename)
		case lexerPath.MatchString(file.Filename) && reason == "":
			syntaxChanged = true
		}
	}
	if !syntaxChanged {
		goTests = nil
	}
	return reasons, goTests, nil
}

type changedFile struct {
	Status   string `json:"status"`
	Filename string `json:"filename"`
}

func (pr *pullRequest) files(ctx context.Context) ([]changedFile, error) {
	out, err := gh(ctx, "api", "--paginate", fmt.Sprintf("repos/%s/pulls/%s/files", pr.repo, pr.number), "--jq", ".[] | {status, filename}")
	if err != nil {
		return nil, err
	}
	var files []changedFile
	dec := json.NewDecoder(strings.NewReader(out))
	for {
		var file changedFile
		err := dec.Decode(&file)
		if errors.Is(err, io.EOF) {
			return files, nil
		}
		if err != nil {
			return nil, fmt.Errorf("decoding files: %w", err)
		}
		files = append(files, file)
	}
}

func (pr *pullRequest) fileReason(ctx context.Context, status, path string) (string, error) {
	switch {
	case testdataPath.MatchString(path):
		if status != "added" && status != "modified" {
			return fmt.Sprintf("%s is %s", path, status), nil
		}
		return "", nil
	case lexerPath.MatchString(path):
		return pr.metadataReason(ctx, status, path, "lexer", "changes lexer config")
	case stylePath.MatchString(path):
		return pr.metadataReason(ctx, status, path, "style", "changes style attributes")
	default:
		return path + " is not a lexer, style or testdata file", nil
	}
}

func (pr *pullRequest) metadataReason(ctx context.Context, status, path, kind, change string) (string, error) {
	if status != "modified" {
		return fmt.Sprintf("%s is %s", path, status), nil
	}
	var loaded [2]string
	for i, ref := range []string{pr.mergeBase, pr.head} {
		content, err := pr.content(ctx, path, ref)
		if err != nil {
			return "", err
		}
		loaded[i], err = metadata(kind, content)
		if err != nil {
			return "", fmt.Errorf("%s at %s: %w", path, ref, err)
		}
	}
	if loaded[0] != loaded[1] {
		return fmt.Sprintf("%s %s", path, change), nil
	}
	return "", nil
}

// metadata uses Chroma's own parsers so the check cannot diverge from what Chroma loads.
func metadata(kind, content string) (string, error) {
	switch kind {
	case "lexer":
		lexer, err := chroma.NewXMLLexer(fstest.MapFS{"lexer.xml": {Data: []byte(content)}}, "lexer.xml")
		if err != nil {
			return "", fmt.Errorf("lexer: %w", err)
		}
		return repr.String(*lexer.Config()), nil
	case "style":
		style, err := chroma.NewXMLStyle(strings.NewReader(content))
		if err != nil {
			return "", fmt.Errorf("style: %w", err)
		}
		return repr.String([]string{style.Name, style.Counterpart}), nil
	default:
		return "", fmt.Errorf("unknown kind %q", kind)
	}
}

func (pr *pullRequest) label(ctx context.Context, name string) error {
	_, err := gh(ctx, "api", "-X", "POST", fmt.Sprintf("repos/%s/issues/%s/labels", pr.repo, pr.number), "-f", "labels[]="+name)
	return err
}

func (pr *pullRequest) commentOnGoTests(ctx context.Context, paths []string) error {
	body := &strings.Builder{}
	body.WriteString("If the lexer change is syntax only, test it with the data-driven `lexers/testdata` files, not Go tests. " +
		"Add a `.actual` input, generate its `.expected` output with " +
		"`RECORD=true go test ./lexers`, and remove the changes to:\n\n")
	for _, path := range paths {
		fmt.Fprintf(body, "- `%s`\n", path)
	}
	return pr.commentOnce(ctx, goTestsMarker, body.String())
}

func (pr *pullRequest) commentOnce(ctx context.Context, marker, body string) error {
	exists, err := pr.hasComment(ctx, marker)
	if err != nil || exists {
		return err
	}
	_, err = gh(ctx, "pr", "comment", pr.number, "--repo", pr.repo, "--body", marker+"\n"+body)
	return err
}

func (pr *pullRequest) hasComment(ctx context.Context, marker string) (bool, error) {
	jq := fmt.Sprintf(".[] | select(.user.login == %q) | .body", bot)
	comments, err := gh(ctx, "api", "--paginate", fmt.Sprintf("repos/%s/issues/%s/comments", pr.repo, pr.number), "--jq", jq)
	if err != nil {
		return false, err
	}
	return strings.Contains(comments, marker), nil
}

func (pr *pullRequest) approveCIRuns(ctx context.Context) error {
	endpoint := fmt.Sprintf("repos/%s/actions/runs?event=pull_request&head_sha=%s", pr.repo, pr.head)
	var runs string
	// CI runs for this push are created alongside this one, so may not be listed yet.
	for range 12 {
		var err error
		runs, err = gh(ctx, "api", endpoint, "--jq", ".workflow_runs[] | [.id, .conclusion] | @tsv")
		if err != nil {
			return err
		}
		if runs != "" {
			break
		}
		time.Sleep(5 * time.Second)
	}
	for line := range strings.Lines(runs) {
		// Runs awaiting approval report status "completed" with conclusion "action_required".
		id, conclusion, _ := strings.Cut(strings.TrimSpace(line), "\t")
		if conclusion != "action_required" {
			continue
		}
		fmt.Printf("Approving CI run %s\n", id)
		if _, err := gh(ctx, "api", "-X", "POST", fmt.Sprintf("repos/%s/actions/runs/%s/approve", pr.repo, id)); err != nil {
			return err
		}
	}
	return nil
}
