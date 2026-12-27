package releasecontroller_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
)

func TestProducingArtifactExactRunAttempt(t *testing.T) {
	source := strings.Repeat("1", 40)
	digest := strings.Repeat("2", 64)
	artifact := release.ActionArtifact{ID: 99, Name: "verification-context-linux-x64-" + source, Digest: "sha256:" + digest}
	jobName := "Registered verification / context / linux-x64"
	stepName := "Run actions/upload-artifact@v7"
	log := fmt.Sprintf("2026-12-25T08:57:38.9626965Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:39.2993907Z Artifact %s successfully finalized. Artifact ID %d\n", digest, artifact.Name, artifact.ID)
	root := "repos/Kinirin/PTSIP/actions"
	run := fmt.Sprintf(`{"id":50,"run_attempt":3,"head_sha":"%s","path":".github/workflows/tooling-test.yml","status":"completed","conclusion":"success","repository":{"full_name":"Kinirin/PTSIP"}}`, source)
	job := fmt.Sprintf(`{"jobs":[{"id":70,"run_id":50,"run_attempt":3,"head_sha":"%s","name":"%s","status":"completed","conclusion":"success","steps":[{"name":"%s","status":"completed","conclusion":"success","started_at":"2026-12-25T08:57:38Z","completed_at":"2026-12-25T08:57:39Z"}]}]}`, source, jobName, stepName)
	meta := fmt.Sprintf(`{"id":99,"name":"%s","digest":"%s","expired":false,"workflow_run":{"id":50,"head_sha":"%s"}}`, artifact.Name, artifact.Digest, source)
	attemptPath := root + "/runs/50/attempts/3"
	jobPath := attemptPath + "/jobs?per_page=100&page=1"
	artifactPath := root + "/artifacts/99"
	valid := map[string]string{attemptPath: run, jobPath: job, artifactPath: meta}
	cases := []struct {
		name, path, replace, with, logs string
		logUnavailable                  bool
	}{
		{"valid", "", "", "", log, false},
		{"wrong_run", attemptPath, `"id":50`, `"id":51`, log, false},
		{"wrong_attempt", attemptPath, `"run_attempt":3`, `"run_attempt":2`, log, false},
		{"wrong_source", attemptPath, source, strings.Repeat("9", 40), log, false},
		{"wrong_workflow", attemptPath, "tooling-test.yml", "tooling-release.yml", log, false},
		{"failed_run", attemptPath, `"conclusion":"success"`, `"conclusion":"failure"`, log, false},
		{"wrong_job_attempt", jobPath, `"run_attempt":3`, `"run_attempt":2`, log, false},
		{"wrong_job_run", jobPath, `"run_id":50`, `"run_id":51`, log, false},
		{"wrong_job_source", jobPath, source, strings.Repeat("9", 40), log, false},
		{"failed_upload", jobPath, `"steps":[{"name":"Run actions/upload-artifact@v7","status":"completed","conclusion":"success"`, `"steps":[{"name":"Run actions/upload-artifact@v7","status":"completed","conclusion":"failure"`, log, false},
		{"wrong_artifact_run", artifactPath, `"workflow_run":{"id":50`, `"workflow_run":{"id":51`, log, false},
		{"wrong_artifact_source", artifactPath, source, strings.Repeat("9", 40), log, false},
		{"metadata_hash_mismatch", artifactPath, digest, strings.Repeat("3", 64), log, false},
		{"expired_archive", artifactPath, `"expired":false`, `"expired":true`, log, false},
		{"missing_log", "", "", "", "", false},
		{"unavailable_log", "", "", "", log, true},
		{"wrong_log_id", "", "", "", strings.Replace(log, "Artifact ID 99", "Artifact ID 98", 1), false},
		{"wrong_log_digest", "", "", "", strings.Replace(log, digest, strings.Repeat("3", 64), 1), false},
		{"outside_upload_step", "", "", "", strings.ReplaceAll(log, "08:57:3", "08:56:3"), false},
		{"duplicate_log", "", "", "", log + log, false},
		{"wrong_artifact_name", "", "", "", strings.Replace(log, artifact.Name, "other", 1), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reads := []string{}
			api := func(method, path string, payload any, out any) error {
				if method != "GET" || payload != nil {
					t.Fatalf("unexpected non-read operation")
				}
				reads = append(reads, path)
				body, ok := valid[path]
				if !ok {
					return errors.New("unexpected endpoint")
				}
				if tc.path == path {
					body = strings.Replace(body, tc.replace, tc.with, 1)
				}
				return json.Unmarshal([]byte(body), out)
			}
			proof, err := release.ObserveProducingArtifact(source, 50, 3, jobName, stepName, artifact, api, func(id int64) ([]byte, error) {
				if id != 70 {
					t.Fatalf("unexpected job log identity %d", id)
				}
				if tc.logUnavailable {
					return nil, errors.New("unavailable")
				}
				return []byte(tc.logs), nil
			})
			if tc.name == "valid" {
				if err != nil {
					t.Fatal(err)
				}
				if proof.JobID != 70 || proof.Attempt != 3 || proof.RunID != 50 || proof.ArtifactID != 99 || proof.ArchiveDigest != artifact.Digest || proof.SourceSHA != source || len(reads) != 3 {
					t.Fatalf("proof differs: %+v", proof)
				}
			} else if err == nil {
				t.Fatal("untrusted evidence accepted")
			}
		})
	}
}
