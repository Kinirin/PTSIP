package router_test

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

	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	publisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
)

type ghOperationalTransport func(*http.Request) (*http.Response, error)

func (f ghOperationalTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func ghOperationalResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func TestGitHubOperationalAssetTransfer(t *testing.T) {
	const source = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const tag = "ptsip-release-" + source
	data := []byte("checked native ZIP fixture")
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	cfg := github.QueryInput{Repository: github.Repository{Owner: "Kinirin", Repo: "PTSIP"}, BaseURL: "https://api.github.com", APIVersion: "2022-11-28"}
	p := github.NativePackage{FileName: "ptsip-0.3.8-linux-amd64.zip", Target: github.NativeTarget{OS: "linux", Architecture: "amd64"}, ArchiveFormat: "zip", SourceRevision: source, Version: "0.3.8", SHA256: digest}
	prepared := github.ReleasePreparation{Repository: cfg.Repository, Package: p, BuildVerified: true, PublicationAction: "not_executed"}
	cases := []struct {
		name                                                                                                                string
		existing, duplicate, conflict, published, wrongTag, wrongResponse, missingAfter, wrongBytes, crossSource            bool
		prerelease, listingAbsent, listingMismatch, interveningExact, interveningConflict, draftLookup404, fallbackWrongTag bool
		wantUploads                                                                                                         int
		fail                                                                                                                bool
	}{
		{name: "draft upload and exact readback", wantUploads: 1},
		{name: "sequential identical retry", existing: true},
		{name: "published identical reuse", existing: true, published: true},
		{name: "conflicting digest", existing: true, conflict: true, fail: true},
		{name: "duplicate filename", existing: true, duplicate: true, fail: true},
		{name: "wrong source tag", wrongTag: true, fail: true},
		{name: "prerelease carrier refused", prerelease: true, fail: true},
		{name: "draft tag endpoint absent resolved by stable ID", draftLookup404: true, wantUploads: 1},
		{name: "draft fallback mismatched tag", draftLookup404: true, fallbackWrongTag: true, fail: true},
		{name: "source carrier omitted from listing", listingAbsent: true, fail: true},
		{name: "source carrier listing mismatched identity", listingMismatch: true, fail: true},
		{name: "intervening exact asset reused", interveningExact: true},
		{name: "intervening conflicting asset refused", interveningConflict: true, fail: true},
		{name: "renamed different source native version carrier", crossSource: true, fail: true},
		{name: "no new unreviewed published asset", published: true, fail: true},
		{name: "bad response identity", wrongResponse: true, wantUploads: 1, fail: true},
		{name: "missing after transfer", missingAfter: true, wantUploads: 1, fail: true},
		{name: "wrong captured bytes even on no-op", existing: true, wrongBytes: true, fail: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			uploaded := 0
			stored := tc.existing
			reads := 0
			asset := func(id int) map[string]any {
				d := digest
				if tc.conflict || (tc.interveningConflict && reads >= 2) {
					d = strings.Repeat("0", 64)
				}
				return map[string]any{"id": id, "name": p.FileName, "state": "uploaded", "size": len(data), "digest": "sha256:" + d}
			}
			observer := ghOperationalTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api.github.com" || r.Method != "GET" {
					t.Fatalf("unexpected query: %s %s", r.Method, r.URL)
				}
				switch {
				case strings.Contains(r.URL.Path, "/git/ref/tags/"):
					sha := source
					if tc.wrongTag {
						sha = strings.Repeat("b", 40)
					}
					return ghOperationalResponse(r, 200, fmt.Sprintf(`{"ref":"refs/tags/%s","object":{"type":"commit","sha":"%s"}}`, tag, sha)), nil
				case strings.Contains(r.URL.Path, "/releases/tags/"):
					if tc.draftLookup404 {
						return ghOperationalResponse(r, 404, "{}"), nil
					}
					return ghOperationalResponse(r, 200, fmt.Sprintf(`{"id":42,"tag_name":"%s","draft":%t,"prerelease":%t}`, tag, !tc.published, tc.prerelease)), nil
				case strings.HasSuffix(r.URL.Path, "/releases/42"):
					observedTag := tag
					if tc.fallbackWrongTag {
						observedTag = "ptsip-release-" + strings.Repeat("b", 40)
					}
					return ghOperationalResponse(r, 200, fmt.Sprintf(`{"id":42,"tag_name":"%s","draft":true,"prerelease":false}`, observedTag)), nil
				case strings.HasSuffix(r.URL.Path, "/releases"):
					rows := []map[string]any{{"id": 42, "tag_name": tag, "name": "renamed current", "draft": !tc.published}}
					if tc.listingAbsent {
						rows = []map[string]any{}
					} else if tc.listingMismatch {
						rows[0]["id"] = 99
					}
					if tc.crossSource {
						rows = append(rows, map[string]any{"id": 43, "tag_name": "ptsip-release-" + strings.Repeat("b", 40), "name": "changed presentation", "draft": false})
					}
					b, _ := json.Marshal(rows)
					return ghOperationalResponse(r, 200, string(b)), nil
				case strings.HasSuffix(r.URL.Path, "/releases/43/assets"):
					row := asset(3)
					row["name"] = "ptsip-0.3.8-windows-amd64.zip"
					b, _ := json.Marshal([]map[string]any{row})
					return ghOperationalResponse(r, 200, string(b)), nil
				case strings.HasSuffix(r.URL.Path, "/releases/42/assets"):
					reads++
					rows := []map[string]any{}
					if stored || ((tc.interveningExact || tc.interveningConflict) && reads >= 2) {
						rows = append(rows, asset(1))
						if tc.duplicate {
							rows = append(rows, asset(2))
						}
					}
					b, _ := json.Marshal(rows)
					return ghOperationalResponse(r, 200, string(b)), nil
				default:
					t.Fatalf("unexpected API %s", r.URL)
					return nil, fmt.Errorf("unexpected API")
				}
			})
			uploader := ghOperationalTransport(func(r *http.Request) (*http.Response, error) {
				uploaded++
				if r.Method != "POST" || r.URL.Host != "uploads.github.com" || r.URL.Query().Get("name") != p.FileName {
					t.Fatalf("invalid upload %s %s", r.Method, r.URL)
				}
				raw, _ := io.ReadAll(r.Body)
				if !bytes.Equal(raw, data) {
					t.Fatal("uploaded bytes differ")
				}
				if !tc.missingAfter {
					stored = true
				}
				row := asset(1)
				if tc.wrongResponse {
					row["name"] = "other.zip"
				}
				b, _ := json.Marshal(row)
				return ghOperationalResponse(r, 201, string(b)), nil
			})
			binding, err := publisher.NewOperationalBinding(context.Background(), cfg, tag, observer, uploader, int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			if reads != 0 || uploaded != 0 {
				t.Fatal("binding constructed with I/O")
			}
			content := data
			if tc.wrongBytes {
				content = bytes.Repeat([]byte("x"), len(data))
			}
			out, err := binding.Publish(prepared, bytes.NewReader(content))
			if (err != nil) != tc.fail || uploaded != tc.wantUploads {
				t.Fatalf("err=%v uploads=%d want=%d", err, uploaded, tc.wantUploads)
			}
			if !tc.fail && (out.Package != p || !out.BuildVerified || out.PublicationAction == "not_executed") {
				t.Fatalf("result=%+v", out)
			}
		})
	}
}
