package github_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func client(t *testing.T, address string, status int, headers http.Header, fixture string) *query.Client {
	t.Helper()
	config := github.QueryInput{
		Repository: github.Repository{Owner: "Kinirin", Repo: "PTSIP"},
		BaseURL:    "https://api.github.com", APIVersion: "2022-11-28",
	}
	observer, err := query.New(config, transportFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.String() != "https://api.github.com/repos/Kinirin/PTSIP"+address ||
			request.Header.Get("Authorization") != "" || request.Header.Get("X-GitHub-Api-Version") != config.APIVersion {
			t.Fatalf("unexpected GitHub observation request: %s %s", request.Method, request.URL)
		}
		return &http.Response{StatusCode: status, Header: headers, Body: io.NopCloser(strings.NewReader(fixture))}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return observer
}

func TestReleaseObservationDoesNotSupplyVerification(t *testing.T) {
	const response = `{"id":18,"tag_name":"release/v1","draft":false,"prerelease":true,"published_at":"2026-12-04T01:00:00Z"}`
	observed, err := client(t, "/releases/tags/release%2Fv1", 200, nil, response).
		ReleaseByTag(context.Background(), "release/v1")
	if err != nil || observed.ID != 18 || observed.PublishedAt == nil || observed.ObservedAt.IsZero() {
		t.Fatalf("missing observed release facts: %+v %v", observed, err)
	}
	run, err := client(t, "/actions/runs/32", 200, nil, `{"id":32,"workflow_id":6,"run_attempt":2,"head_sha":"`+strings.Repeat("a", 40)+`","status":"in_progress","conclusion":null}`).
		WorkflowRun(context.Background(), 32)
	if err != nil || run.Conclusion != nil || run.Status != "in_progress" || run.WorkflowID != 6 || run.Attempt != 2 {
		t.Fatalf("unknown verification became a conclusion: %+v %v", run, err)
	}
}

func TestWorkflowJobsRemainBoundToRequestedAttemptAndRun(t *testing.T) {
	ctx := context.Background()
	const endpoint = "/actions/runs/32/attempts/2/jobs?per_page=100&page=1"
	job := `{"jobs":[{"id":7,"run_id":32,"name":"Build (windows)","head_sha":"` + strings.Repeat("b", 40) + `","status":"in_progress","conclusion":null}]}`
	observed, err := client(t, endpoint, 200, nil, job).WorkflowJobs(ctx, 32, 2, 1)
	if err != nil || observed.Attempt != 2 || len(observed.Jobs) != 1 || observed.Jobs[0].Conclusion != nil {
		t.Fatalf("invalid workflow job observation: %+v %v", observed, err)
	}
	for _, fixture := range []string{`{}`, strings.Replace(job, `"run_id":32`, `"run_id":31`, 1)} {
		if _, err := client(t, endpoint, 200, nil, fixture).WorkflowJobs(ctx, 32, 2, 1); err == nil {
			t.Fatalf("accepted unbound job data: %s", fixture)
		}
	}
}

func TestAssetsRetainPaginationAndRejectMalformedDigest(t *testing.T) {
	ctx := context.Background()
	const selection = "/releases/18/assets?per_page=100&page=1"
	assets, err := client(t, selection, 200, http.Header{"Link": {`<https://api.github.com/repos/Kinirin/PTSIP/releases/18/assets?page=2>; rel="next"`}},
		`[{"id":10,"name":"native.zip","state":"uploaded","size":5},{"id":11,"name":"other.zip","state":"uploaded","size":5,"digest":"sha256:`+strings.Repeat("b", 64)+`"}]`).
		ReleaseAssets(ctx, 18, 1)
	if err != nil || len(assets.Assets) != 2 || !assets.HasNext || assets.Assets[0].Digest != nil || assets.Assets[1].Digest == nil {
		t.Fatalf("invalid page or digest observations: %+v %v", assets, err)
	}
	_, err = client(t, selection, 200, nil, `[{"id":1,"name":"native.zip","state":"uploaded","size":5,"digest":"unknown"}]`).
		ReleaseAssets(ctx, 18, 1)
	if err == nil {
		t.Fatal("accepted an invalid digest")
	}
}

func TestMissingReleaseAndRedirectStayQueryFailures(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusFound, http.StatusTooManyRequests} {
		headers := http.Header{"Location": {"https://example.test/unapproved"}}
		_, err := client(t, "/releases/tags/v1", status, headers, `{}`).ReleaseByTag(context.Background(), "v1")
		var response query.HTTPError
		if !errors.As(err, &response) || response.Status != status {
			t.Fatalf("expected observed HTTP %d, got %v", status, err)
		}
	}
}

func TestTagReferencePreservesTheObservedGitObjectType(t *testing.T) {
	hash := strings.Repeat("c", 40)
	tag, err := client(t, "/git/ref/tags/v1", 200, nil, `{"ref":"refs/tags/v1","object":{"type":"tag","sha":"`+hash+`"}}`).
		TagReference(context.Background(), "v1")
	if err != nil || tag.Object.Type != "tag" || tag.Object.SHA != hash {
		t.Fatalf("annotated tag observation changed: %+v %v", tag, err)
	}
	commit := strings.Repeat("d", 40)
	fixture := `{"sha":"` + hash + `","tag":"v1","object":{"type":"commit","sha":"` + commit + `"}}`
	object, err := client(t, "/git/tags/"+hash, 200, nil, fixture).AnnotatedTag(context.Background(), tag.Object.SHA)
	if err != nil || object.SHA != hash || object.Object.SHA != commit || object.Object.Type != "commit" {
		t.Fatalf("tag object does not preserve the target: %+v %v", object, err)
	}
	if _, err := client(t, "/git/tags/"+hash, 200, nil, strings.Replace(fixture, hash, commit, 1)).AnnotatedTag(context.Background(), hash); err == nil {
		t.Fatal("accepted a different tag object SHA")
	}
}
