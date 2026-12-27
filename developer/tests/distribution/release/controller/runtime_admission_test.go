package releasecontroller_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

func runtimeZIP(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var raw bytes.Buffer
	z := zip.NewWriter(&raw)
	for name, data := range files {
		f, err := z.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	return raw.Bytes()
}

func TestRuntimeAdmissionReadOnlyObservedEvidence(t *testing.T) {
	root := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = root
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatal(string(b), err)
		}
		return strings.TrimSpace(string(b))
	}
	git("init")
	git("-c", "user.name=Fixture", "-c", "user.email=fixture@example.invalid", "commit", "--allow-empty", "-m", "fixture")
	source := git("rev-parse", "HEAD")
	fileName := "ptsip-0.3.8-windows-amd64.zip"
	local := []byte("exact candidate bytes")
	if err := os.WriteFile(filepath.Join(root, fileName), local, 0600); err != nil {
		t.Fatal(err)
	}
	ev := &boundary.AdmissionEvidence{Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch", SourceSHA: source, HeadSHA: source, MainSHA: source, ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8", Destination: "github", Service: boundary.ServiceGitHub,
		Executor:     &boundary.ExecutorIdentityEvidence{Role: "PROJECT_OWNER", Repository: "Kinirin/PTSIP", WorkflowPath: ".github/workflows/tooling-release.yml", WorkflowRef: "refs/heads/main", Event: "workflow_dispatch", RunID: 50, RunAttempt: 3, ProducingJob: "release-request-validation", ActorLogin: "Kinirin"},
		Artifact:     &boundary.ArtifactIdentity{Service: boundary.ServiceGitHub, FileName: fileName, SizeBytes: int64(len(local)), SHA256: release.Digest(local), SourceSHA: source, Version: "0.3.8", Platform: "windows-x64", Architecture: "amd64", Stage: "VERIFIED"},
		Verification: []boundary.VerificationEvidence{{Obligation: boundary.ObligationG06, Service: boundary.ServiceGitHub, SourceSHA: source, ArtifactSHA256: release.Digest(local), WorkflowRunID: 51, WorkflowRunAttempt: 2, ProducingJob: "Build and install / github / windows-2025", Result: "PASS", Origin: boundary.EvidenceOriginProducingJob}}}
	request := []byte(fmt.Sprintf(`{"schema_version":"ptsip-release-request-evidence/v1","repository":"Kinirin/PTSIP","ref":"refs/heads/main","event":"workflow_dispatch","source_sha":"%s","source_version":"0.3.8","run_id":"50","run_attempt":"3","actor":"Kinirin","inputs":{"executor_role":"PROJECT_OWNER","release_type":"PTSIP_PACKAGE","destination":"github","dry_run":"false"},"production_target":true,"runtime_identity_evidence":{"source":"GITHUB_EVENT_AND_RUN_CONTEXT","workflow_ref":"Kinirin/PTSIP/.github/workflows/tooling-release.yml@refs/heads/main","run_id":"50","run_attempt":"3","actor":"Kinirin"}}`, source))
	jobRecord := []byte(fmt.Sprintf(`{"schema_version":"ptsip-release-job-evidence/v1","repository":"Kinirin/PTSIP","source_sha":"%s","run_id":"50","run_attempt":"3","producing_job":"release-request-validation","job_status":"success","step_outcome":"success","evidence_files":[{"file":"release-request.json","size_bytes":%d,"sha256":"%s"}]}`, source, len(request), release.Digest(request)))
	archives := map[int64][]byte{99: runtimeZIP(t, map[string][]byte{"release-request.json": request, "job-evidence.json": jobRecord}), 100: runtimeZIP(t, map[string][]byte{"artifacts/" + fileName: local})}
	name99 := "release-request-evidence-" + source + "-50-3"
	name100 := "github-windows-amd64-zip-evidence-" + source + "-attempt-2"
	step := func(name string) string {
		return fmt.Sprintf(`{"name":"%s","status":"completed","conclusion":"success","started_at":"2026-12-25T08:57:38Z","completed_at":"2026-12-25T08:57:40Z"}`, name)
	}
	run := func(id, attempt int, path, status, conclusion string) string {
		return fmt.Sprintf(`{"id":%d,"run_attempt":%d,"head_sha":"%s","head_branch":"main","path":"%s","status":"%s","conclusion":"%s","event":"workflow_dispatch","repository":{"full_name":"Kinirin/PTSIP"},"actor":{"login":"Kinirin"}}`, id, attempt, source, path, status, conclusion)
	}
	jobs := func(id, runID, attempt int, name, steps string) string {
		return fmt.Sprintf(`{"jobs":[{"id":%d,"run_id":%d,"run_attempt":%d,"head_sha":"%s","name":"%s","status":"completed","conclusion":"success","steps":[%s]}]}`, id, runID, attempt, source, name, steps)
	}
	meta := func(id, runID int, name string) string {
		return fmt.Sprintf(`{"id":%d,"name":"%s","digest":"sha256:%s","expired":false,"workflow_run":{"id":%d,"head_sha":"%s"}}`, id, name, release.Digest(archives[int64(id)]), runID, source)
	}
	prefix := "repos/Kinirin/PTSIP/actions"
	releaseAttempt := prefix + "/runs/50/attempts/3"
	candidateAttempt := prefix + "/runs/51/attempts/2"
	valid := map[string]string{
		releaseAttempt: run(50, 3, ".github/workflows/tooling-release.yml", "in_progress", ""),
		releaseAttempt + "/jobs?per_page=100&page=1":      jobs(70, 50, 3, "release-request-validation", step("Validate manual release request and exact checkout binding")+","+step("Run actions/upload-artifact@v7")),
		prefix + "/runs/50/artifacts?per_page=100&page=1": "{\"artifacts\":[" + meta(99, 50, name99) + "]}",
		prefix + "/artifacts/99":                          meta(99, 50, name99),
		candidateAttempt:                                  run(51, 2, ".github/workflows/tooling-test.yml", "completed", "success"),
		candidateAttempt + "/jobs?per_page=100&page=1":    jobs(71, 51, 2, "Build and install / github / windows-2025", step("Preserve exact native ZIP and installation evidence")),
		prefix + "/runs/51/artifacts?per_page=100&page=1": "{\"artifacts\":[" + meta(100, 51, name100) + "]}",
		prefix + "/artifacts/100":                         meta(100, 51, name100),
		"repos/Kinirin/PTSIP/git/ref/heads/main":          fmt.Sprintf(`{"object":{"sha":"%s"}}`, source),
	}
	cases := []struct {
		name, corrupt, old, new string
		archiveID               int64
		executor, candidate     bool
	}{
		{"exact", "", "", "", 0, true, true},
		{"actor_mismatch", releaseAttempt, "Kinirin\"}", "different\"}", 0, false, true},
		{"attempt_mismatch", releaseAttempt, `"run_attempt":3`, `"run_attempt":4`, 0, false, true},
		{"invalid_request_archive", "", "", "", 99, false, true},
		{"candidate_archive_digest_mismatch", "", "", "", 100, true, false},
		{"main_mismatch", "repos/Kinirin/PTSIP/git/ref/heads/main", source, strings.Repeat("f", 40), 0, true, false},
		{"candidate_producer_mismatch", candidateAttempt + "/jobs?per_page=100&page=1", `"run_attempt":2`, `"run_attempt":1`, 0, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			api := func(method, endpoint string, payload, out any) error {
				if method != "GET" || payload != nil {
					t.Fatal("non-read API call")
				}
				body, ok := valid[endpoint]
				if !ok {
					return fmt.Errorf("unexpected endpoint: %s", endpoint)
				}
				if endpoint == tc.corrupt {
					body = strings.Replace(body, tc.old, tc.new, 1)
				}
				return json.Unmarshal([]byte(body), out)
			}
			log := func(id int64) ([]byte, error) {
				var name string
				var aid int64
				switch id {
				case 70:
					name = name99
					aid = 99
				case 71:
					name = name100
					aid = 100
				default:
					return nil, fmt.Errorf("wrong job")
				}
				return []byte(fmt.Sprintf("2026-12-25T08:57:38.9626965Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:39.2993907Z Artifact %s successfully finalized. Artifact ID %d\n", release.Digest(archives[aid]), name, aid)), nil
			}
			archive := func(id int64) ([]byte, error) {
				if tc.archiveID == id {
					return []byte("wrong"), nil
				}
				return archives[id], nil
			}
			observed := release.ObserveRuntimeAdmission(root, ev, fileName, api, log, archive)
			if observed.ExecutorObserved != tc.executor || observed.CandidateObserved != tc.candidate {
				t.Fatalf("unexpected observation: %+v", observed)
			}
			if !strings.Contains(observed.MandatoryDetail, "not") {
				t.Fatalf("coverage was not conservatively reported: %+v", observed)
			}
		})
	}
}
