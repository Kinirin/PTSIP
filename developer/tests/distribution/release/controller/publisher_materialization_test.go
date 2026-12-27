package releasecontroller_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func TestIndependentCandidateMaterialization(t *testing.T) {
	source := strings.Repeat("a", 40)
	raw := []byte("exact controlled test candidate")
	digest := release.Digest(raw)
	checks := map[string]bool{"installed-version": true, "official-engine-installation": true, "common-contract-lookup": true, "registered-profile-verification": true}
	root := testrepo.Root(t)
	for _, service := range []string{boundary.ServiceGitHub, boundary.ServicePyPI} {
		for _, name := range []string{"exact", "failed_run", "wrong_raw", "missing_smoke", "wrong_upload_log", "wrong_job"} {
			t.Run(service+"/"+name, func(t *testing.T) {
				measurementChecks := map[string]bool{}
				for k, v := range checks {
					measurementChecks[k] = v
				}
				if name == "missing_smoke" {
					delete(measurementChecks, "installed-version")
				}
				archives := map[int64][]byte{}
				names := map[int64]string{}
				stepName, buildName, jobName, testName := "Preserve exact native ZIP and installation evidence", "Build the committed source and verify the isolated installation", "Build and install / github / windows-2025", "TestGitHubNativeBuildAndInstall"
				filename := "ptsip-0.3.8-windows-amd64.zip"
				var log string
				if service == boundary.ServiceGitHub {
					pkg := github.NativePackage{FileName: filename, Target: github.NativeTarget{OS: "windows", Architecture: "amd64"}, ArchiveFormat: "zip", SourceRevision: source, Version: "0.3.8", SHA256: digest}
					measurement, _ := json.Marshal(github.VerifiedReleasePackage{Package: pkg, ByteCount: int64(len(raw)), CompositionPassed: true, InstallSmoke: measurementChecks})
					log = "publisher-github-measurement=" + string(measurement) + "\n"
					names[99] = "github-windows-amd64-zip-evidence-" + source + "-attempt-3"
				} else {
					filename = "ptsip-0.3.8-py3-none-win_amd64.whl"
					stepName, buildName, jobName, testName = "Preserve exact verified Wheel bytes", "Bind exact native Wheel bytes to the successful verification", "Build and install / pypi / windows-2025", "TestPyPINativeBuildAndInstall"
					wheel := pypi.WheelFile{Filename: filename, Version: "0.3.8", Revision: source, BytesSHA256: digest, Compatibility: pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "win_amd64", NativeTarget: pypi.NativeTarget{OS: "windows", Architecture: "amd64"}}}
					producer, _ := json.Marshal(map[string]any{"wheel_path": "diagnostic", "wheel": wheel, "production_checks": pypi.WheelChecks{FilenameAndTagsMatch: true, BytesMatchDigest: true}, "size": len(raw)})
					independent, _ := json.Marshal(pypi.IndependentlyCheckedWheel{Wheel: wheel, MeasuredSize: int64(len(raw)), ContentsPassed: true, InstallResults: measurementChecks})
					archives[100] = runtimeZIP(t, map[string][]byte{"producer.json": producer, "independent.json": independent})
					names[99], names[100] = "wheel-distribution-windows-amd64-attempt-3", "wheel-verification-windows-amd64-attempt-3"
				}
				log += fmt.Sprintf("artifact=%s sha256=%s source=%s\n--- PASS: %s (0.1s)\n", filename, digest, source, testName)
				candidate := raw
				if name == "wrong_raw" {
					candidate = []byte("wrong")
				}
				archives[99] = runtimeZIP(t, map[string][]byte{filename: candidate, "native-install-test.log": []byte(log)})
				meta := func(id int64) map[string]any {
					return map[string]any{"id": id, "name": names[id], "digest": "sha256:" + release.Digest(archives[id]), "expired": false, "workflow_run": map[string]any{"id": 50, "head_sha": source}}
				}
				steps := []any{map[string]any{"name": buildName, "status": "completed", "conclusion": "success"}, map[string]any{"name": stepName, "status": "completed", "conclusion": "success", "started_at": "2026-12-25T08:57:38Z", "completed_at": "2026-12-25T08:57:39Z"}}
				if service == boundary.ServicePyPI {
					steps = append(steps, map[string]any{"name": "Preserve producer and independent Wheel measurements", "status": "completed", "conclusion": "success", "started_at": "2026-12-25T08:57:33Z", "completed_at": "2026-12-25T08:57:34Z"})
				}
				if name == "wrong_job" {
					jobName = "incorrect job"
				}
				prefix := "repos/Kinirin/PTSIP/actions"
				api := func(method, path string, payload, out any) error {
					if method != "GET" || payload != nil {
						t.Fatal("mutation requested")
					}
					var body any
					switch path {
					case prefix + "/runs/50/attempts/3":
						conclusion := "success"
						if name == "failed_run" {
							conclusion = "failure"
						}
						body = map[string]any{"id": 50, "run_attempt": 3, "head_sha": source, "path": ".github/workflows/tooling-test.yml", "event": "workflow_dispatch", "status": "completed", "conclusion": conclusion, "repository": map[string]string{"full_name": "Kinirin/PTSIP"}}
					case prefix + "/runs/50/attempts/3/jobs?per_page=100&page=1":
						body = map[string]any{"jobs": []any{map[string]any{"id": 70, "run_id": 50, "run_attempt": 3, "head_sha": source, "name": jobName, "status": "completed", "conclusion": "success", "steps": steps}}}
					case prefix + "/runs/50/artifacts?per_page=100&page=1":
						rows := []any{meta(99)}
						if service == boundary.ServicePyPI {
							rows = append(rows, meta(100))
						}
						body = map[string]any{"artifacts": rows}
					case prefix + "/artifacts/99":
						body = meta(99)
					case prefix + "/artifacts/100":
						body = meta(100)
					default:
						return fmt.Errorf("unexpected endpoint: %s", path)
					}
					encoded, _ := json.Marshal(body)
					return json.Unmarshal(encoded, out)
				}
				jobLog := func(id int64) ([]byte, error) {
					if id != 70 {
						return nil, fmt.Errorf("wrong job")
					}
					d := release.Digest(archives[99])
					if name == "wrong_upload_log" {
						d = strings.Repeat("b", 64)
					}
					msg := fmt.Sprintf("2026-12-25T08:57:38.01Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:39.01Z Artifact %s successfully finalized. Artifact ID 99\n", d, names[99])
					if service == boundary.ServicePyPI {
						msg += fmt.Sprintf("2026-12-25T08:57:33.01Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:34.01Z Artifact %s successfully finalized. Artifact ID 100\n", release.Digest(archives[100]), names[100])
					}
					return []byte(msg), nil
				}
				result, contents, err := release.ObserveIndependentCandidate(root, source, "0.3.8", release.IndependentSelection{Service: service, Platform: "windows-amd64", RunID: 50, Attempt: 3}, api, jobLog, func(id int64) ([]byte, error) { return archives[id], nil })
				if name != "exact" && !(name == "failed_run" && service == boundary.ServiceGitHub) {
					if err == nil {
						t.Fatalf("invalid evidence accepted: %+v", result)
					}
					return
				}
				if err != nil || !bytes.Equal(contents, raw) || result.PublicationAuthorized || len(result.Evidence.Verification) != 3 || result.Evidence.Artifact.SHA256 != digest || result.Status != "PARTIAL_EXACT_TARGET_VERIFIED" {
					t.Fatalf("valid exact candidate not materialized: %+v %v", result, err)
				}
				for _, row := range result.Evidence.Verification {
					if row.Obligation == boundary.ObligationTargetCoverage {
						t.Fatal("invented coverage")
					}
				}
			})
		}
	}
}
