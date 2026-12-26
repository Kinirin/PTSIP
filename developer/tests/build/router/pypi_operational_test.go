package router_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pub "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher"
)

type pypiOperationalTransport func(*http.Request) (*http.Response, error)

func (f pypiOperationalTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func pypiOperationalResponse(status int, raw []byte) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(raw)), ContentLength: int64(len(raw))}
}

func TestPyPIOperational(t *testing.T) {
	for _, tc := range []struct {
		name, before, after string
		code                int
		wantUpload, wantErr bool
		retry               bool
	}{
		{"create", "absent", "exact", 200, true, false, false},
		{"partial-release", "other-wheel", "exact", 200, true, false, false},
		{"exact-no-op", "exact", "", 0, false, false, false},
		{"conflicting-digest", "conflict", "", 0, false, true, false},
		{"missing-digest", "unknown", "", 0, false, true, false},
		{"conflicting-size", "size", "", 0, false, true, false},
		{"yanked", "yanked", "", 0, false, true, false},
		{"lookup-forbidden", "denied", "", 0, false, true, false},
		{"invalid-download", "corrupt", "", 0, false, true, false},
		{"provider-rejected", "absent", "", 400, false, true, false},
		{"redirect-denied", "absent", "", 307, false, true, false},
		{"success-not-observed", "absent", "absent", 200, false, true, false},
		{"success-conflicting-observation", "absent", "conflict", 200, false, true, false},
		{"ambiguous-write-retry-no-op", "absent", "exact", 0, false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := pypiWheelFixture(t, "PTSIP")
			digest := fmt.Sprintf("%x", sha256.Sum256(raw))
			candidate := pypi.WheelFile{Filename: "ptsip-0.3.8-py3-none-win_amd64.whl", Version: "0.3.8", BytesSHA256: digest}
			preview := pypi.UploadPreview{Index: "pypi", Candidate: candidate, Verification: "own-build-verified"}
			state := tc.before
			writes, reads, downloads := 0, 0, 0
			lookup := pypiOperationalTransport(func(r *http.Request) (*http.Response, error) {
				reads++
				if r.Method != "GET" || r.Header.Get("Cache-Control") != "no-cache" || r.Header.Get("Authorization") != "" {
					t.Fatalf("invalid lookup request: %s", r.URL)
				}
				switch r.URL.Host {
				case "pypi.org":
					if r.URL.Path != "/pypi/ptsip/0.3.8/json" {
						t.Fatal(r.URL)
					}
					if state == "absent" {
						return pypiOperationalResponse(404, nil), nil
					}
					if state == "denied" {
						return pypiOperationalResponse(403, nil), nil
					}
					file := map[string]any{"filename": candidate.Filename, "packagetype": "bdist_wheel", "size": len(raw), "url": "https://files.pythonhosted.org/packages/test/" + candidate.Filename, "yanked": false, "digests": map[string]string{"sha256": digest}}
					switch state {
					case "other-wheel":
						file["filename"] = "other.whl"
					case "conflict":
						file["digests"] = map[string]string{"sha256": strings.Repeat("0", 64)}
					case "unknown":
						file["digests"] = map[string]string{}
					case "size":
						file["size"] = len(raw) + 1
					case "yanked":
						file["yanked"] = true
					}
					doc, e := json.Marshal(map[string]any{"info": map[string]string{"name": "PTSIP", "version": "0.3.8"}, "urls": []any{file}})
					if e != nil {
						t.Fatal(e)
					}
					return pypiOperationalResponse(200, doc), nil
				case "files.pythonhosted.org":
					downloads++
					if state == "corrupt" {
						return pypiOperationalResponse(200, bytes.Repeat([]byte{0}, len(raw))), nil
					}
					return pypiOperationalResponse(200, raw), nil
				default:
					t.Fatalf("unexpected lookup host: %s", r.URL)
					return nil, errors.New("unexpected request")
				}
			})
			upload := pypiOperationalTransport(func(r *http.Request) (*http.Response, error) {
				writes++
				if r.Method != "POST" || r.URL.String() != "https://upload.pypi.org/legacy/" || r.Header.Get("Authorization") != "" {
					t.Fatalf("invalid upload request: %s", r.URL)
				}
				body, e := io.ReadAll(r.Body)
				if e != nil || !bytes.Contains(body, raw) {
					t.Fatal("upload bytes differ")
				}
				if tc.after != "" {
					state = tc.after
				}
				if tc.code == 0 {
					return nil, errors.New("ambiguous response")
				}
				response := pypiOperationalResponse(tc.code, nil)
				if tc.code == 307 {
					response.Header.Set("Location", "https://example.invalid/redirect")
				}
				return response, nil
			})
			binding, err := pub.NewOperationalBinding(context.Background(), pypi.QueryInput{APIBaseURL: "https://pypi.org"}, lookup, upload, int64(len(raw)))
			if err != nil {
				t.Fatal(err)
			}
			if binding.Preview != nil {
				t.Fatal("dry-run acquired provider callback")
			}
			result, err := binding.Publish(preview, bytes.NewReader(raw))
			if (err != nil) != tc.wantErr || result.UploadPerformed != tc.wantUpload {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			expectedWrites := 0
			if tc.before == "absent" || tc.before == "other-wheel" {
				expectedWrites = 1
			}
			if writes != expectedWrites || reads == 0 {
				t.Fatalf("writes=%d reads=%d", writes, reads)
			}
			if (tc.wantUpload || tc.before == "exact") && downloads != 1 {
				t.Fatalf("downloads=%d", downloads)
			}
			if tc.retry {
				result, err = binding.Publish(preview, bytes.NewReader(raw))
				if err != nil || result.UploadPerformed || writes != 1 || downloads != 1 {
					t.Fatalf("retry failed: %+v %v writes=%d downloads=%d", result, err, writes, downloads)
				}
			}
		})
	}
}

func TestPyPIOperationalRefusesInvalidCoordinates(t *testing.T) {
	raw := pypiWheelFixture(t, "PTSIP")
	noCall := pypiOperationalTransport(func(*http.Request) (*http.Response, error) { t.Fatal("unexpected provider call"); return nil, nil })
	for _, config := range []pypi.QueryInput{{APIBaseURL: "https://test.pypi.org"}, {APIBaseURL: "https://other.invalid"}} {
		if _, err := pub.NewOperationalBinding(context.Background(), config, noCall, noCall, int64(len(raw))); err == nil {
			t.Fatal("accepted unexpected index")
		}
	}
	binding, err := pub.NewOperationalBinding(context.Background(), pypi.QueryInput{APIBaseURL: "https://pypi.org"}, noCall, noCall, int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	preview := pypi.UploadPreview{Index: "pypi", Verification: "own-build-verified", Candidate: pypi.WheelFile{Filename: "ptsip-0.3.8-py3-none-win_amd64.whl", Version: "0.3.8", BytesSHA256: strings.Repeat("0", 64)}}
	if _, err := binding.Publish(preview, bytes.NewReader(raw)); err == nil {
		t.Fatal("accepted mismatching bytes")
	}
}

func TestPyPICompleteServicePreflight(t *testing.T) {
	source := strings.Repeat("a", 40)
	expected := []pub.WheelAsset{}
	raw := map[string][]byte{}
	for i, target := range []pypi.NativeTarget{{OS: "windows", Architecture: "amd64"}, {OS: "linux", Architecture: "amd64"}, {OS: "linux", Architecture: "arm64"}} {
		tags := []string{"win_amd64", "manylinux_2_34_x86_64", "manylinux_2_34_aarch64"}
		tag := tags[i]
		name := "ptsip-0.3.8-py3-none-" + tag + ".whl"
		body := []byte("exact controlled wheel " + tag)
		raw[name] = body
		expected = append(expected, pub.WheelAsset{Candidate: pypi.WheelFile{Filename: name, Version: "0.3.8", Revision: source, BytesSHA256: fmt.Sprintf("%x", sha256.Sum256(body)), Compatibility: pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: tag, NativeTarget: target}}, Size: int64(len(body))})
	}
	cfg := pypi.QueryInput{APIBaseURL: "https://pypi.org"}
	for _, tc := range []struct {
		name           string
		count          int
		complete, fail bool
	}{
		{"absent", 0, false, false},
		{"partial_exact", 1, false, false},
		{"complete_exact", 3, true, false},
		{"incomplete_final", 1, true, true},
		{"conflict_later_target_before_any_writes", 3, false, true},
		{"unexpected_same_version_asset", 1, false, true},
		{"corrupt_public_bytes", 1, false, true},
		{"yanked", 1, false, true},
		{"duplicate_metadata", 1, false, true},
		{"denied", 0, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writes := 0
			transport := pypiOperationalTransport(func(r *http.Request) (*http.Response, error) {
				if r.Method != "GET" {
					writes++
					t.Fatal("preflight executed a mutation")
				}
				switch r.URL.Host {
				case "pypi.org":
					if tc.name == "denied" {
						return pypiOperationalResponse(403, nil), nil
					}
					if tc.name == "absent" {
						return pypiOperationalResponse(404, nil), nil
					}
					files := []map[string]any{}
					for i, a := range expected[:tc.count] {
						d := a.Candidate.BytesSHA256
						if tc.name == "conflict_later_target_before_any_writes" && i == 2 {
							d = strings.Repeat("0", 64)
						}
						f := map[string]any{"filename": a.Candidate.Filename, "packagetype": "bdist_wheel", "size": a.Size, "url": "https://files.pythonhosted.org/packages/test/" + a.Candidate.Filename, "yanked": tc.name == "yanked", "digests": map[string]string{"sha256": d}}
						files = append(files, f)
					}
					if tc.name == "unexpected_same_version_asset" {
						files[0]["filename"] = "ptsip-0.3.8-py3-none-win_arm64.whl"
					}
					if tc.name == "duplicate_metadata" {
						files = append(files, files[0])
					}
					b, _ := json.Marshal(map[string]any{"info": map[string]string{"name": "PTSIP", "version": "0.3.8"}, "urls": files})
					return pypiOperationalResponse(200, b), nil
				case "files.pythonhosted.org":
					name := strings.TrimPrefix(r.URL.Path, "/packages/test/")
					b := raw[name]
					if tc.name == "corrupt_public_bytes" {
						b = bytes.Repeat([]byte("x"), len(b))
					}
					return pypiOperationalResponse(200, b), nil
				default:
					t.Fatalf("unexpected request %s", r.URL)
				}
				return nil, fmt.Errorf("unexpected request")
			})
			var err error
			if tc.complete {
				err = pub.CheckCompleteOperationalWheelSet(context.Background(), cfg, expected, transport)
			} else {
				err = pub.CheckOperationalWheelSet(context.Background(), cfg, expected, transport)
			}
			if (err != nil) != tc.fail || writes != 0 {
				t.Fatalf("service preflight err=%v fail=%t writes=%d", err, tc.fail, writes)
			}
		})
	}
}
