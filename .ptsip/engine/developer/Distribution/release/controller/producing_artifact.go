package releasecontroller

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

// ProducingArtifact is read-only evidence of an Actions archive's exact origin.
// It is not publication authority, a PASS for an individual installed artifact,
// or a claim that the archive contents were verified.
type ProducingArtifact struct {
	SourceSHA     string `json:"source_sha"`
	WorkflowPath  string `json:"workflow_path"`
	RunID         int64  `json:"run_id"`
	Attempt       int64  `json:"run_attempt"`
	JobID         int64  `json:"job_id"`
	JobName       string `json:"job_name"`
	UploadStep    string `json:"upload_step"`
	ArtifactID    int64  `json:"artifact_id"`
	ArtifactName  string `json:"artifact_name"`
	ArchiveDigest string `json:"archive_digest"`
}

type observedRun struct {
	ID                       int64
	Attempt                  int64  `json:"run_attempt"`
	Head                     string `json:"head_sha"`
	Path, Status, Conclusion string
	Repository               struct {
		FullName string `json:"full_name"`
	}
}
type observedStep struct {
	Name, Status, Conclusion string
	Started                  time.Time `json:"started_at"`
	Ended                    time.Time `json:"completed_at"`
}
type observedJob struct {
	ID                       int64
	RunID                    int64  `json:"run_id"`
	Attempt                  int64  `json:"run_attempt"`
	Head                     string `json:"head_sha"`
	Name, Status, Conclusion string
	Steps                    []observedStep
}
type observedArtifact struct {
	ActionArtifact
	WorkflowRun struct {
		ID   int64
		Head string `json:"head_sha"`
	} `json:"workflow_run"`
}

var archiveDigestPattern = regexp.MustCompile("^sha256:[0-9a-f]{64}$")
var artifactSourcePattern = regexp.MustCompile("^[0-9a-f]{40}$")

const toolingVerificationWorkflow = ".github/workflows/tooling-test.yml"
const provenanceRepo = "repos/Kinirin/PTSIP/actions"

// ObserveProducingArtifact checks GH's exact run-attempt and job metadata,
// successful upload step, per-job upload log, and artifact API metadata.
// The log reader must retrieve the authenticated per-job log endpoint; the
// injected functions are test seams, never unverified admission inputs.
// Caller-supplied artifact IDs/digests must match independently observed data.
func ObserveProducingArtifact(source string, runID, attempt int64, jobName, stepName string, artifact ActionArtifact, api ReleaseAPI, jobLog func(int64) ([]byte, error)) (ProducingArtifact, error) {
	reject := func(reason string) (ProducingArtifact, error) {
		return ProducingArtifact{}, fmt.Errorf("G06_PRODUCING_JOB_UNVERIFIED: %s", reason)
	}
	if !artifactSourcePattern.MatchString(source) || runID <= 0 || attempt <= 0 || artifact.ID <= 0 || artifact.Name == "" || artifact.Expired || !archiveDigestPattern.MatchString(artifact.Digest) || jobName == "" || stepName == "" || api == nil || jobLog == nil {
		return reject("incomplete expected identity")
	}
	var run observedRun
	runPath := fmt.Sprintf("%s/runs/%d/attempts/%d", provenanceRepo, runID, attempt)
	if err := api("GET", runPath, nil, &run); err != nil {
		return reject("run attempt lookup failed")
	}
	if run.ID != runID || run.Attempt != attempt || run.Head != source || run.Path != toolingVerificationWorkflow || run.Status != "completed" || run.Conclusion != "success" || run.Repository.FullName != "Kinirin/PTSIP" {
		return reject("run attempt source, workflow, repository or result mismatch")
	}
	var jobs []observedJob
	for page := 1; page <= 20; page++ {
		var batch struct{ Jobs []observedJob }
		endpoint := fmt.Sprintf("%s/jobs?per_page=100&page=%d", runPath, page)
		if err := api("GET", endpoint, nil, &batch); err != nil {
			return reject("run-attempt jobs lookup failed")
		}
		for _, job := range batch.Jobs {
			if job.Name == jobName {
				jobs = append(jobs, job)
			}
		}
		if len(batch.Jobs) < 100 {
			break
		}
		if page == 20 {
			return reject("job list exceeds bounded search")
		}
	}
	if len(jobs) != 1 {
		return reject("expected producer job missing or ambiguous")
	}
	job := jobs[0]
	if job.ID <= 0 || job.RunID != runID || job.Attempt != attempt || job.Head != source || job.Status != "completed" || job.Conclusion != "success" {
		return reject("producer job run, attempt, checkout or result mismatch")
	}
	var steps []observedStep
	for _, step := range job.Steps {
		if step.Name == stepName {
			steps = append(steps, step)
		}
	}
	if len(steps) != 1 || steps[0].Status != "completed" || steps[0].Conclusion != "success" || steps[0].Started.IsZero() || steps[0].Ended.IsZero() || steps[0].Ended.Before(steps[0].Started) {
		return reject("required successful upload step missing or ambiguous")
	}
	var actual observedArtifact
	if err := api("GET", fmt.Sprintf("%s/artifacts/%d", provenanceRepo, artifact.ID), nil, &actual); err != nil {
		return reject("artifact metadata lookup failed")
	}
	if actual.Expired || actual.ID != artifact.ID || actual.Name != artifact.Name || actual.Digest != artifact.Digest || actual.WorkflowRun.ID != runID || actual.WorkflowRun.Head != source {
		return reject("artifact metadata differs from expected archive or run")
	}
	log, err := jobLog(job.ID)
	if err != nil {
		return reject("authenticated producer job log unavailable")
	}
	if err := verifyUploadLog(log, steps[0], artifact); err != nil {
		return reject(err.Error())
	}
	return ProducingArtifact{source, toolingVerificationWorkflow, runID, attempt, job.ID, job.Name, stepName, artifact.ID, artifact.Name, artifact.Digest}, nil
}

func verifyUploadLog(log []byte, step observedStep, artifact ActionArtifact) error {
	// upload-artifact@v7 records these two independent fields in its upload
	// log: the SHA256 of its archive and the finalized artifact ID/name. Use
	// GitHub's timestamps to restrict to the successful upload step. Whole
	// seconds are deliberate: API step timestamps have second resolution.
	if len(log) > 64*1024*1024 {
		return fmt.Errorf("producer log exceeds bound")
	}
	expectedDigest := "SHA256 digest of uploaded artifact is " + strings.TrimPrefix(artifact.Digest, "sha256:")
	expectedFinal := fmt.Sprintf("Artifact %s successfully finalized. Artifact ID %d", artifact.Name, artifact.ID)
	digestCount, finalCount := 0, 0
	for _, line := range strings.Split(string(log), "\n") {
		stamp, msg, found := strings.Cut(strings.TrimSuffix(line, "\r"), " ")
		if !found {
			continue
		}
		stampTime, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			continue
		}
		stampTime = stampTime.Truncate(time.Second)
		if stampTime.Before(step.Started.Truncate(time.Second)) || stampTime.After(step.Ended.Truncate(time.Second)) {
			continue
		}
		if strings.HasPrefix(msg, "SHA256 digest of uploaded artifact is ") {
			if msg != expectedDigest {
				return fmt.Errorf("producer upload digest mismatch")
			}
			digestCount++
		}
		if strings.Contains(msg, " successfully finalized. Artifact ID ") {
			if msg != expectedFinal {
				return fmt.Errorf("producer finalized artifact mismatch")
			}
			if digestCount != 1 {
				return fmt.Errorf("producer digest must precede finalization")
			}
			finalCount++
		}
	}
	if digestCount != 1 || finalCount != 1 {
		return fmt.Errorf("producer upload log missing or ambiguous")
	}
	return nil
}

func readProducingArtifact(root, source string, runID, attempt int64, jobName, stepName string, artifact ActionArtifact) (ProducingArtifact, error) {
	return ObserveProducingArtifact(source, runID, attempt, jobName, stepName, artifact, GitHubReleaseAPI, func(jobID int64) ([]byte, error) {
		// The logs may contain terminal control sequences from Actions.
		// Never display or execute them; consume only the strict evidence lines.
		data, err := Run(root, "gh", "api", "--allow-escape-sequences", fmt.Sprintf("%s/jobs/%d/logs", provenanceRepo, jobID))
		if err != nil {
			return nil, fmt.Errorf("producer job log retrieval failed")
		}
		return data, nil
	})
}
