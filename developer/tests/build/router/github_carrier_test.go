package router_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	pub "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
)

func TestGitHubStableCarrierLifecycle(t *testing.T) {
	source := strings.Repeat("a", 40)
	tag := "ptsip-release-" + source
	title := "PTSIP_Package 0.3.8"
	spec := pub.CarrierSpec{Source: source, Version: "0.3.8", Body: "exact approved note (controlled fixture)", Assets: []pub.CarrierAsset{{Name: "ptsip-0.3.8-windows-amd64.zip", SHA256: strings.Repeat("1", 64), Size: 123}, {Name: "ptsip-0.3.8-linux-amd64.zip", SHA256: strings.Repeat("2", 64), Size: 456}, {Name: "ptsip-0.3.8-linux-arm64.zip", SHA256: strings.Repeat("3", 64), Size: 789}}}
	cfg := github.QueryInput{Repository: github.Repository{Owner: "Kinirin", Repo: "PTSIP"}, BaseURL: "https://api.github.com", APIVersion: "2022-11-28"}
	for _, tc := range []string{"new", "exact_tag_only", "partial_retry", "published_exact_retry", "missing_asset", "wrong_existing_tag", "cross_source_conflict", "asset_digest_conflict", "unexpected_asset", "wrong_presentation", "prerelease", "ambiguous_tag_write", "ambiguous_draft_write", "ambiguous_finalize_write", "unobserved_finalize"} {
		t.Run(tc, func(t *testing.T) {
			tagExists := tc != "new" && tc != "ambiguous_tag_write" && tc != "ambiguous_draft_write"
			carrierExists := !strings.HasPrefix(tc, "ambiguous_") && tc != "new" && tc != "exact_tag_only" && tc != "cross_source_conflict"
			if tc == "ambiguous_finalize_write" {
				carrierExists = true
			}
			draft := tc != "published_exact_retry"
			assetCount := 0
			if carrierExists {
				assetCount = 3
			}
			if tc == "partial_retry" || tc == "missing_asset" {
				assetCount = 1
			}
			tagWrites, draftWrites, finalWrites := 0, 0, 0
			carrier := func() map[string]any {
				body := spec.Body
				if tc == "wrong_presentation" {
					body = "other"
				}
				row := map[string]any{"id": 42, "tag_name": tag, "name": title, "body": body, "draft": draft, "prerelease": tc == "prerelease"}
				if !draft {
					row["published_at"] = "2026-12-26T12:00:00Z"
				}
				return row
			}
			releaseAssets := func() []map[string]any {
				rows := []map[string]any{}
				for i, a := range spec.Assets[:assetCount] {
					digest := a.SHA256
					if tc == "asset_digest_conflict" && i == 0 {
						digest = strings.Repeat("0", 64)
					}
					rows = append(rows, map[string]any{"id": i + 1, "name": a.Name, "size": a.Size, "state": "uploaded", "digest": "sha256:" + digest})
				}
				if tc == "unexpected_asset" {
					rows = append(rows, map[string]any{"id": 99, "name": "other.zip", "size": 1, "state": "uploaded", "digest": "sha256:" + strings.Repeat("0", 64)})
				}
				return rows
			}
			transport := ghOperationalTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host != "api.github.com" || r.URL.Scheme != "https" {
					t.Fatalf("unexpected endpoint %s", r.URL)
				}
				path := strings.TrimPrefix(r.URL.Path, "/repos/Kinirin/PTSIP")
				if r.Method == http.MethodGet {
					var result any
					switch {
					case strings.HasPrefix(path, "/git/ref/tags/"):
						if !tagExists {
							return ghOperationalResponse(r, 404, "{}"), nil
						}
						sha := source
						if tc == "wrong_existing_tag" {
							sha = strings.Repeat("b", 40)
						}
						result = map[string]any{"ref": "refs/tags/" + tag, "object": map[string]string{"type": "commit", "sha": sha}}
					case path == "/releases":
						rows := []map[string]any{}
						if carrierExists {
							rows = append(rows, carrier())
						}
						if tc == "cross_source_conflict" {
							rows = append(rows, map[string]any{"id": 43, "tag_name": "ptsip-release-" + strings.Repeat("b", 40), "name": "renamed", "draft": false, "prerelease": false})
						}
						result = rows
					case path == "/releases/43/assets":
						result = []map[string]any{{"id": 6, "name": spec.Assets[0].Name, "state": "uploaded", "size": 123, "digest": "sha256:" + strings.Repeat("f", 64)}}
					case path == "/releases/42":
						if !carrierExists {
							t.Fatal("queried absent release")
						}
						result = carrier()
					case path == "/releases/42/assets":
						result = releaseAssets()
					default:
						t.Fatalf("unknown query: %s", path)
					}
					body, _ := json.Marshal(result)
					return ghOperationalResponse(r, 200, string(body)), nil
				}
				var payload map[string]any
				if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
					t.Fatal(err)
				}
				switch {
				case r.Method == http.MethodPost && path == "/git/refs":
					tagWrites++
					if payload["sha"] != source || payload["ref"] != "refs/tags/"+tag {
						t.Fatal("tag request differs")
					}
					tagExists = true
					if tc == "ambiguous_tag_write" {
						return nil, fmt.Errorf("ambiguous result")
					}
					return ghOperationalResponse(r, 201, fmt.Sprintf(`{"ref":"refs/tags/%s","object":{"type":"commit","sha":"%s"}}`, tag, source)), nil
				case r.Method == http.MethodPost && path == "/releases":
					draftWrites++
					if payload["draft"] != true || payload["prerelease"] != false || payload["tag_name"] != tag || payload["body"] != spec.Body || !tagExists {
						t.Fatalf("invalid stable draft payload: %+v", payload)
					}
					carrierExists = true
					if tc == "ambiguous_draft_write" {
						return nil, fmt.Errorf("ambiguous result")
					}
					body, _ := json.Marshal(carrier())
					return ghOperationalResponse(r, 201, string(body)), nil
				case r.Method == http.MethodPatch && path == "/releases/42":
					finalWrites++
					if payload["draft"] != false || payload["prerelease"] != false || assetCount != len(spec.Assets) {
						t.Fatalf("invalid finalization payload: %+v", payload)
					}
					draft = false
					if tc == "ambiguous_finalize_write" {
						return nil, fmt.Errorf("ambiguous result")
					}
					body, _ := json.Marshal(carrier())
					if tc == "unobserved_finalize" {
						draft = true
					}
					return ghOperationalResponse(r, 200, string(body)), nil
				default:
					t.Fatalf("unexpected mutation: %s %s", r.Method, path)
				}
				return nil, fmt.Errorf("unexpected request")
			})
			current, err := pub.EnsureDraftCarrier(context.Background(), cfg, spec, transport)
			switch tc {
			case "wrong_existing_tag", "cross_source_conflict", "asset_digest_conflict", "unexpected_asset", "wrong_presentation", "prerelease":
				if err == nil || tagWrites+draftWrites+finalWrites != 0 {
					t.Fatalf("conflict accepted: %+v %v writes=%d", current, err, tagWrites+draftWrites+finalWrites)
				}
				return
			case "ambiguous_tag_write":
				if err == nil || tagWrites != 1 || draftWrites+finalWrites != 0 {
					t.Fatalf("ambiguous tag replay: %+v %v", current, err)
				}
				return
			case "ambiguous_draft_write":
				if err == nil || tagWrites != 1 || draftWrites != 1 || finalWrites != 0 {
					t.Fatalf("ambiguous draft replay: %+v %v", current, err)
				}
				return
			}
			if err != nil || current.ID != 42 {
				t.Fatalf("valid carrier not observed: %+v %v", current, err)
			}
			if tc == "missing_asset" {
				if _, err := pub.FinalizeCarrier(context.Background(), cfg, spec, transport); err == nil || finalWrites != 0 {
					t.Fatal("incomplete carrier finalized")
				}
				return
			}
			// Controlled test simulates exactly the remaining verified transfer.
			// Real asset transport tests separately measure actual callback bytes.
			assetCount = 3
			final, err := pub.FinalizeCarrier(context.Background(), cfg, spec, transport)
			if tc == "ambiguous_finalize_write" || tc == "unobserved_finalize" {
				if err == nil || finalWrites != 1 {
					t.Fatalf("unconfirmed publication accepted: %+v %v", final, err)
				}
				return
			}
			wantTag, wantDraft, wantFinal := 0, 0, 1
			if tc == "new" {
				wantTag, wantDraft = 1, 1
			}
			if tc == "exact_tag_only" {
				wantDraft = 1
			}
			if tc == "published_exact_retry" {
				wantFinal = 0
			}
			if err != nil || final.Draft == nil || *final.Draft || final.PublishedAt == nil || tagWrites != wantTag || draftWrites != wantDraft || finalWrites != wantFinal {
				t.Fatalf("final result=%+v %v writes %d/%d/%d expected %d/%d/%d", final, err, tagWrites, draftWrites, finalWrites, wantTag, wantDraft, wantFinal)
			}
			if _, err := pub.FinalizeCarrier(context.Background(), cfg, spec, transport); err != nil || finalWrites != wantFinal {
				t.Fatal("successful retry mutated again")
			}
		})
	}
}
