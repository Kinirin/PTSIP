package releasecontroller_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
)

func evidenceZIP(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	archive := zip.NewWriter(&b)
	for name, contents := range files {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write(contents); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestNativeZIPIndependentProducerEvidence(t *testing.T) {
	source := strings.Repeat("a", 40)
	version := "0.3.8"
	target := github.NativeTarget{OS: "windows", Architecture: "amd64"}
	name := "ptsip-0.3.8-windows-amd64.zip"
	jobName := "Build and install / github / windows-2025"
	stepName := "Preserve exact native ZIP and installation evidence"
	buildStep := "Build the committed source and verify the isolated installation"
	runPath := "repos/Kinirin/PTSIP/actions/runs/50/attempts/3"
	jobPath := runPath + "/jobs?per_page=100&page=1"
	artifactPath := "repos/Kinirin/PTSIP/actions/artifacts/99"
	for _, tc := range []string{"valid_failed_unrelated_run", "valid_success_run", "failed_target_job", "failed_build_step", "failed_upload", "wrong_run_event", "wrong_attempt", "wrong_archive_name", "wrong_log_digest", "wrong_native_source", "missing_actual_zip", "wrong_inner_digest", "wrong_inner_inventory", "wrong_install_status", "bad_archive_digest", "unavailable_archive", "canceled_run"} {
		t.Run(tc, func(t *testing.T) {
			innerSource := source
			if tc == "wrong_inner_inventory" {
				innerSource = strings.Repeat("b", 40)
			}
			inventory, _ := json.Marshal(map[string]any{"source_revision": innerSource, "version": version, "target": target})
			inner := evidenceZIP(t, map[string][]byte{strings.TrimSuffix(name, ".zip") + "/package-inventory.json": inventory})
			digest := release.Digest(inner)
			identitySource := source
			if tc == "wrong_native_source" {
				identitySource = strings.Repeat("c", 40)
			}
			identity := fmt.Sprintf("source_sha=%s\nartifact=%s\nsha256=%s\nsize_bytes=%d\nnative_target=windows/amd64\nrun_id=50\nrun_attempt=3\n", identitySource, name, digest, len(inner))
			log := fmt.Sprintf("GitHub native target=windows/amd64\nartifact=C:\\out\\%s sha256=%s source=%s\n--- PASS: TestGitHubNativeBuildAndInstall (1s)\n", name, digest, source)
			if tc == "wrong_install_status" {
				log = strings.Replace(log, "--- PASS:", "--- SKIP:", 1)
			}
			members := map[string][]byte{"identity.txt": []byte(identity), "native-install-test.log": []byte(log), "artifacts/" + name: inner}
			if tc == "missing_actual_zip" {
				delete(members, "artifacts/"+name)
			}
			if tc == "wrong_inner_digest" {
				members["artifacts/"+name] = append(inner, 'x')
			}
			archive := evidenceZIP(t, members)
			artifact := release.ActionArtifact{ID: 99, Name: fmt.Sprintf("github-windows-amd64-zip-evidence-%s-attempt-3", source), Digest: "sha256:" + release.Digest(archive)}
			if tc == "wrong_archive_name" {
				artifact.Name += "x"
			}
			conclusion := "failure"
			if tc == "valid_success_run" {
				conclusion = "success"
			} else if tc == "canceled_run" {
				conclusion = "cancelled"
			}
			event := "workflow_dispatch"
			if tc == "wrong_run_event" {
				event = "push"
			}
			attempt := 3
			if tc == "wrong_attempt" {
				attempt = 2
			}
			run := map[string]any{"id": 50, "run_attempt": attempt, "head_sha": source, "path": ".github/workflows/tooling-test.yml", "event": event, "status": "completed", "conclusion": conclusion, "repository": map[string]string{"full_name": "Kinirin/PTSIP"}}
			jobConclusion, buildConclusion, uploadConclusion := "success", "success", "success"
			if tc == "failed_target_job" {
				jobConclusion = "failure"
			}
			if tc == "failed_build_step" {
				buildConclusion = "failure"
			}
			if tc == "failed_upload" {
				uploadConclusion = "failure"
			}
			job := map[string]any{"id": 70, "run_id": 50, "run_attempt": 3, "head_sha": source, "name": jobName, "status": "completed", "conclusion": jobConclusion, "steps": []any{
				map[string]string{"name": buildStep, "status": "completed", "conclusion": buildConclusion},
				map[string]string{"name": stepName, "status": "completed", "conclusion": uploadConclusion, "started_at": "2026-12-25T08:57:38Z", "completed_at": "2026-12-25T08:57:39Z"},
			}}
			metadata := map[string]any{"id": 99, "name": artifact.Name, "digest": artifact.Digest, "expired": false, "workflow_run": map[string]any{"id": 50, "head_sha": source}}
			api := func(method, path string, payload any, out any) error {
				if method != "GET" || payload != nil {
					t.Fatal("mutation requested")
				}
				var value any
				switch path {
				case runPath:
					value = run
				case jobPath:
					value = map[string]any{"jobs": []any{job}}
				case artifactPath:
					value = metadata
				default:
					return errors.New("unexpected endpoint")
				}
				body, _ := json.Marshal(value)
				return json.Unmarshal(body, out)
			}
			jobLog := fmt.Sprintf("2026-12-25T08:57:38.9626965Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:39.2993907Z Artifact %s successfully finalized. Artifact ID 99\n", strings.TrimPrefix(artifact.Digest, "sha256:"), artifact.Name)
			if tc == "wrong_log_digest" {
				jobLog = strings.Replace(jobLog, strings.TrimPrefix(artifact.Digest, "sha256:"), strings.Repeat("d", 64), 1)
			}
			proof, err := release.ObserveNativeZIPArtifact(source, version, target, 50, 3, artifact, api, func(id int64) ([]byte, error) {
				if id != 70 {
					t.Fatal("wrong log job")
				}
				return []byte(jobLog), nil
			}, func(id int64) ([]byte, error) {
				if id != 99 {
					t.Fatal("wrong archive")
				}
				if tc == "unavailable_archive" {
					return nil, errors.New("unavailable")
				}
				if tc == "bad_archive_digest" {
					return append(archive, 'x'), nil
				}
				return archive, nil
			})
			if strings.HasPrefix(tc, "valid_") {
				if err != nil || proof.Package.SHA256 != digest || proof.Origin.RunConclusion != conclusion || proof.Size != int64(len(inner)) {
					t.Fatalf("valid target-specific proof rejected: %+v %v", proof, err)
				}
			} else if err == nil {
				t.Fatalf("untrusted native archive admitted: %+v", proof)
			}
			// The general shipping guard must never inherit the independent
			// native-job exception.
			if conclusion == "failure" {
				if _, err := release.ObserveProducingArtifact(source, 50, 3, jobName, stepName, artifact, api, func(int64) ([]byte, error) { return []byte(jobLog), nil }); err == nil {
					t.Fatal("generic guard accepted failed workflow")
				}
			}
		})
	}
}

func TestReleaseRequestProducerDuringManualRun(t *testing.T) {
	source := strings.Repeat("a", 40)
	name := fmt.Sprintf("release-request-evidence-%s-50-3", source)
	digest := strings.Repeat("b", 64)
	artifact := release.ActionArtifact{ID: 99, Name: name, Digest: "sha256:" + digest}
	for _, tc := range []string{"valid_in_progress", "wrong_ref", "wrong_workflow", "failed_required_step", "failed_job", "wrong_event", "completed_failure"} {
		t.Run(tc, func(t *testing.T) {
			branch, workflow, event, status, conclusion, required, jobConclusion := "main", ".github/workflows/tooling-release.yml", "workflow_dispatch", "in_progress", "", "success", "success"
			switch tc {
			case "wrong_ref":
				branch = "feature"
			case "wrong_workflow":
				workflow = ".github/workflows/tooling-test.yml"
			case "failed_required_step":
				required = "failure"
			case "failed_job":
				jobConclusion = "failure"
			case "wrong_event":
				event = "push"
			case "completed_failure":
				status = "completed"
				conclusion = "failure"
			}
			api := func(method, path string, payload any, out any) error {
				if method != "GET" || payload != nil {
					t.Fatal("mutation requested")
				}
				var value any
				switch path {
				case "repos/Kinirin/PTSIP/actions/runs/50/attempts/3":
					value = map[string]any{"id": 50, "run_attempt": 3, "head_sha": source, "head_branch": branch, "path": workflow, "event": event, "status": status, "conclusion": conclusion, "repository": map[string]string{"full_name": "Kinirin/PTSIP"}}
				case "repos/Kinirin/PTSIP/actions/runs/50/attempts/3/jobs?per_page=100&page=1":
					value = map[string]any{"jobs": []any{map[string]any{"id": 70, "run_id": 50, "run_attempt": 3, "head_sha": source, "name": "release-request-validation", "status": "completed", "conclusion": jobConclusion, "steps": []any{
						map[string]string{"name": "Validate manual release request and exact checkout binding", "status": "completed", "conclusion": required},
						map[string]string{"name": "Run actions/upload-artifact@v7", "status": "completed", "conclusion": "success", "started_at": "2026-12-25T08:57:38Z", "completed_at": "2026-12-25T08:57:39Z"},
					}}}}
				case "repos/Kinirin/PTSIP/actions/artifacts/99":
					value = map[string]any{"id": 99, "name": artifact.Name, "digest": artifact.Digest, "expired": false, "workflow_run": map[string]any{"id": 50, "head_sha": source}}
				default:
					return errors.New("unexpected endpoint")
				}
				body, _ := json.Marshal(value)
				return json.Unmarshal(body, out)
			}
			jobLog := fmt.Sprintf("2026-12-25T08:57:38.9626965Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:39.2993907Z Artifact %s successfully finalized. Artifact ID 99\n", digest, name)
			proof, err := release.ObserveReleaseRequestArtifact(source, 50, 3, artifact, api, func(int64) ([]byte, error) { return []byte(jobLog), nil })
			if tc == "valid_in_progress" {
				if err != nil || proof.JobID != 70 || proof.WorkflowPath != workflow {
					t.Fatalf("release request rejected: %+v %v", proof, err)
				}
			} else if err == nil {
				t.Fatal("invalid release request producer accepted")
			}
		})
	}
}
