package github_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
)

type artifactTransport func(*http.Request) (*http.Response, error)

func (f artifactTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// These bytes exercise the service archive transport only. Report ZIP shape
// and measurement consistency belong to the PyPI History supplier tests.
func TestActionsArtifactArchiveTransport(t *testing.T) {
	ctx := context.Background()
	raw := []byte("fixture evidence archive bytes")
	const storageURL = "https://productionresultssa12.blob.core.windows.net/actions-results/fixture/artifacts/evidence.zip?sig=fixture"
	const revision = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, mode := range []string{
		"valid", "digest mismatch", "size mismatch", "expired", "missing digest",
		"wrong redirect", "storage failure", "second redirect", "duplicate JSON keys",
		"duplicate artifact IDs", "wrong run membership", "malformed digest",
	} {
		t.Run(mode, func(t *testing.T) {
			digest := fmt.Sprintf("sha256:%x", sha256.Sum256(raw))
			expired := false
			a := query.WorkflowArtifact{
				ID: 303, Name: "fixture", Size: int64(len(raw)), Digest: &digest,
				Expired: &expired, ExpiresAt: time.Now().Add(time.Hour),
				Run: query.ArtifactRun{ID: 101, RepositoryID: 4, HeadRepositoryID: 4, HeadSHA: revision},
			}
			switch mode {
			case "digest mismatch":
				digest = "sha256:" + strings.Repeat("0", 64)
			case "size mismatch":
				a.Size++
			case "expired":
				expired = true
			case "missing digest":
				a.Digest = nil
			case "wrong run membership":
				a.Run.ID = 102
			case "malformed digest":
				digest = "unknown"
			}
			location := storageURL
			if mode == "wrong redirect" {
				location = "https://example.test/evidence.zip?sig=fixture"
			}
			apiCalls, storageCalls := 0, 0
			api := artifactTransport(func(r *http.Request) (*http.Response, error) {
				apiCalls++
				if r.URL.Host != "api.github.com" || r.Method != http.MethodGet {
					t.Fatal("API client escaped API origin")
				}
				if r.URL.Path == "/repos/Kinirin/PTSIP/actions/runs/101/artifacts" {
					items := []query.WorkflowArtifact{a}
					if mode == "duplicate artifact IDs" {
						items = append(items, a)
					}
					data, err := json.Marshal(map[string]any{"total_count": len(items), "artifacts": items})
					if err != nil {
						return nil, err
					}
					if mode == "duplicate JSON keys" {
						data = append([]byte(`{"total_count":2,`), data[1:]...)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(data))}, nil
				}
				if r.URL.Path != "/repos/Kinirin/PTSIP/actions/artifacts/303/zip" {
					t.Fatalf("unexpected API path: %s", r.URL.Path)
				}
				// Model an authenticated API request. The separate storage
				// client must never receive this header or API version.
				r.Header.Set("Authorization", "Bearer fixture-only")
				return &http.Response{StatusCode: 302, Header: http.Header{"Location": {location}},
					Body: io.NopCloser(strings.NewReader(""))}, nil
			})
			client, err := query.New(github.QueryInput{
				Repository: github.Repository{Owner: "Kinirin", Repo: "PTSIP"},
				BaseURL: "https://api.github.com", APIVersion: "2022-11-28",
			}, api)
			if err != nil {
				t.Fatal(err)
			}
			page, err := client.WorkflowArtifacts(ctx, 101, 1)
			switch mode {
			case "duplicate JSON keys", "duplicate artifact IDs", "wrong run membership", "malformed digest":
				if err == nil || apiCalls != 1 {
					t.Fatalf("invalid archive list accepted: %+v %v", page, err)
				}
				return
			}
			if err != nil || len(page.Artifacts) != 1 || page.TotalCount != 1 || page.HasNext {
				t.Fatalf("archive list: %+v %v", page, err)
			}
			storage := artifactTransport(func(r *http.Request) (*http.Response, error) {
				storageCalls++
				if r.URL.String() != storageURL || r.Header.Get("Authorization") != "" ||
					r.Header.Get("X-GitHub-Api-Version") != "" || r.Header.Get("Cookie") != "" {
					t.Fatal("API authentication reached storage or unapproved redirect was followed")
				}
				status := 200
				header := http.Header{}
				if mode == "storage failure" {
					status = 503
				}
				if mode == "second redirect" {
					status = 302
					header.Set("Location", "https://example.test/next")
				}
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(bytes.NewReader(raw))}, nil
			})
			got, err := client.DownloadWorkflowArtifact(ctx, page.Artifacts[0], storage)
			if mode == "valid" {
				if err != nil || !bytes.Equal(got, raw) || apiCalls != 2 || storageCalls != 1 {
					t.Fatalf("valid archive not received: %v", err)
				}
				return
			}
			if err == nil || got != nil || strings.Contains(err.Error(), "sig=fixture") {
				t.Fatalf("invalid archive accepted or signed URL leaked: %v", err)
			}
			switch mode {
			case "expired", "missing digest":
				if apiCalls != 1 || storageCalls != 0 {
					t.Fatal("unavailable evidence was downloaded")
				}
			case "wrong redirect":
				if storageCalls != 0 {
					t.Fatal("unapproved storage was contacted")
				}
			default:
				if storageCalls != 1 {
					t.Fatalf("unexpected storage calls: %d", storageCalls)
				}
			}
		})
	}
}
