package releasecontroller

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// Runtime observations are diagnostic only. The release-specific role remains
// self-declared; no GitHub account-to-role binding or publication authority is inferred.
type RuntimeAdmissionObservation struct {
	ExecutorObserved  bool
	CandidateObserved bool
	MandatoryObserved bool
	ExecutorDetail    string
	CandidateDetail   string
	MandatoryDetail   string
}

// EvaluateRuntimeAdmission accesses the existing platform records by read-only
// GitHub API calls and independently measures the candidate bytes. The caller
// record provides expected coordinates, not evidence from which PASS is inferred.
func EvaluateRuntimeAdmission(root string, ev *boundary.AdmissionEvidence, candidatePath string) boundary.AdmissionDecision {
	decision := EvaluateAdmission(root, ev)
	if ev == nil {
		return decision
	}
	observation := ObserveRuntimeAdmission(root, ev, candidatePath, GitHubReleaseAPI, func(jobID int64) ([]byte, error) {
		return readRuntimeGH(root, 32*1024*1024, "--allow-escape-sequences", fmt.Sprintf("%s/jobs/%d/logs", provenanceRepo, jobID))
	}, func(artifactID int64) ([]byte, error) {
		return readRuntimeGH(root, runtimeArchiveLimit, fmt.Sprintf("%s/artifacts/%d/zip", provenanceRepo, artifactID))
	})
	// Only this production entrypoint converts independently observed facts into
	// condition results. Fixture observations cannot be fed back as admission.
	for i := range decision.Conditions {
		c := &decision.Conditions[i]
		if c.Status != boundary.ConditionUnresolved {
			continue
		}
		switch c.Condition {
		case boundary.ConditionExecutorAuthority:
			if observation.ExecutorObserved && currentRuntimeMatches(ev) {
				c.Status = boundary.ConditionSatisfied
			}
			c.Detail = observation.ExecutorDetail
			if observation.ExecutorObserved && !currentRuntimeMatches(ev) {
				c.Detail = "EXECUTOR_CURRENT_INVOCATION_UNVERIFIED: authenticated historical record does not bind this execution context"
			}
		case boundary.ConditionExactIdentity:
			if observation.CandidateObserved && ev.Artifact != nil {
				c.Status = boundary.ConditionSatisfied
			}
			c.Detail = observation.CandidateDetail
		case boundary.ConditionMandatoryEvidence:
			if observation.MandatoryObserved && observation.ExecutorObserved && currentRuntimeMatches(ev) {
				c.Status = boundary.ConditionSatisfied
			}
			c.Detail = observation.MandatoryDetail
		}
	}
	decision.Unsatisfied = nil
	decision.Status = boundary.AdmissionStatusSatisfied
	for _, c := range decision.Conditions {
		if c.Status != boundary.ConditionSatisfied {
			decision.Status = boundary.AdmissionStatusBlocked
			decision.Unsatisfied = append(decision.Unsatisfied, c.Condition+": "+c.Status+": "+c.Detail)
		}
	}
	decision.PublicationAuthorized = false
	return decision
}

// The platform record is authenticated independently; runner context only binds
// that record to the current invocation, and never independently grants authority.
func currentRuntimeMatches(ev *boundary.AdmissionEvidence) bool {
	if ev == nil || ev.Executor == nil {
		return false
	}
	return os.Getenv("GITHUB_ACTIONS") == "true" &&
		os.Getenv("GITHUB_RUN_ID") == strconv.FormatInt(ev.Executor.RunID, 10) &&
		os.Getenv("GITHUB_RUN_ATTEMPT") == strconv.FormatInt(ev.Executor.RunAttempt, 10) &&
		os.Getenv("GITHUB_REPOSITORY") == ev.Repository &&
		os.Getenv("GITHUB_SHA") == ev.SourceSHA &&
		os.Getenv("GITHUB_REF") == ev.Ref &&
		os.Getenv("GITHUB_EVENT_NAME") == ev.Event &&
		os.Getenv("GITHUB_ACTOR") == ev.Executor.ActorLogin &&
		os.Getenv("GITHUB_WORKFLOW_REF") == ev.Repository+"/"+ev.Executor.WorkflowPath+"@"+ev.Executor.WorkflowRef
}

const runtimeArchiveLimit = 512 * 1024 * 1024
const runtimeMemberLimit = 128 * 1024 * 1024

// Bound actual subprocess output before it is accumulated; avoid logging raw
// provider diagnostics or authenticated request data on errors.
func readRuntimeGH(root string, limit int64, args ...string) ([]byte, error) {
	cmd := exec.Command("gh", append([]string{"api", "--method", "GET"}, args...)...)
	cmd.Dir = root
	cmd.Stderr = io.Discard
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("GitHub read pipe unavailable")
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("GitHub read unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(stdout, limit+1))
	if err != nil || int64(len(b)) > limit {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("GitHub read failed or exceeds bounded output")
	}
	if err := cmd.Wait(); err != nil {
		return nil, fmt.Errorf("GitHub read failed")
	}
	return b, nil
}

// ObserveRuntimeAdmission exposes read-only diagnostic observations for fixture
// tests. Injected readers MUST NOT be used as runtime admission authority.
func ObserveRuntimeAdmission(root string, ev *boundary.AdmissionEvidence, candidatePath string, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error)) RuntimeAdmissionObservation {
	out := RuntimeAdmissionObservation{
		ExecutorDetail:  "EXECUTOR_PLATFORM_RECORD_UNVERIFIED: no matched authenticated release request",
		CandidateDetail: "EXACT_ARTIFACT_BYTES_UNVERIFIED: no matched authenticated candidate",
		MandatoryDetail: "MANDATORY_PRODUCER_EVIDENCE_UNVERIFIED: full applicable target accounting and independent mandatory evidence not established",
	}
	if ev == nil || api == nil || jobLog == nil || archive == nil {
		return out
	}
	if err := observeReleaseRequest(ev, api, jobLog, archive); err == nil {
		out.ExecutorObserved = true
		out.ExecutorDetail = "Existing GitHub release-request run, attempt, producing job, upload archive, actor and self-declared role independently observed; declaration grants no authority."
	} else {
		out.ExecutorDetail += ": " + err.Error()
	}
	if err := observeCandidate(root, ev, candidatePath, api, jobLog, archive); err == nil {
		out.CandidateObserved = true
		out.CandidateDetail = "Exact main revision, clean tracked checkout, registered producing job, authenticated archive and candidate raw bytes independently matched."
		out.MandatoryDetail = "PARTIAL: candidate producing-job archive and exact raw bytes confirmed; all mandatory build/install and target-coverage obligations are not yet established"
		if len(ev.TargetCoverage) > 0 {
			if err := observeServiceCoverage(root, ev, candidatePath, api, jobLog, archive); err == nil {
				out.MandatoryObserved = true
				out.MandatoryDetail = "Actual exact source and all three selected service targets independently verified against authenticated producing archives and build/install measurements."
			} else {
				out.MandatoryDetail += ": " + err.Error()
			}
		}
	} else {
		out.CandidateDetail += ": " + err.Error()
	}
	return out
}

func runtimeArtifact(api ReleaseAPI, runID int64, name string) (ActionArtifact, error) {
	var matches []ActionArtifact
	for page := 1; page <= 20; page++ {
		var batch struct{ Artifacts []ActionArtifact }
		if err := api("GET", fmt.Sprintf("%s/runs/%d/artifacts?per_page=100&page=%d", provenanceRepo, runID, page), nil, &batch); err != nil {
			return ActionArtifact{}, fmt.Errorf("artifact lookup unavailable")
		}
		for _, a := range batch.Artifacts {
			if a.Name == name {
				matches = append(matches, a)
			}
		}
		if len(batch.Artifacts) < 100 {
			break
		}
		if page == 20 {
			return ActionArtifact{}, fmt.Errorf("artifact lookup exceeds bounded search")
		}
	}
	if len(matches) != 1 || matches[0].Expired || matches[0].ID <= 0 || !archiveDigestPattern.MatchString(matches[0].Digest) {
		return ActionArtifact{}, fmt.Errorf("artifact missing, expired, ambiguous or digest absent")
	}
	return matches[0], nil
}

func runtimeArchiveMembers(a ActionArtifact, archive func(int64) ([]byte, error), names ...string) (map[string][]byte, error) {
	raw, err := archive(a.ID)
	if err != nil || len(raw) > runtimeArchiveLimit || Digest(raw) != strings.TrimPrefix(a.Digest, "sha256:") {
		return nil, fmt.Errorf("archive retrieval or independent archive digest mismatch")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, fmt.Errorf("invalid archive")
	}
	results := map[string][]byte{}
	wanted := map[string]bool{}
	for _, name := range names {
		wanted[name] = true
	}
	seen := map[string]bool{}
	for _, f := range z.File {
		name := strings.TrimSuffix(f.Name, "/")
		if name == "" || path.Clean(name) != name || path.IsAbs(name) || name == ".." || strings.HasPrefix(name, "../") || strings.ContainsAny(name, "\\:") || seen[name] || f.Mode()&os.ModeSymlink != 0 {
			return nil, fmt.Errorf("unsafe or duplicate archive member")
		}
		seen[name] = true
		base := path.Base(name)
		if f.FileInfo().IsDir() || !wanted[base] {
			continue
		}
		if _, ok := results[base]; ok || f.UncompressedSize64 > runtimeMemberLimit {
			return nil, fmt.Errorf("ambiguous or over-limit requested member")
		}
		reader, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("archive member unavailable")
		}
		b, err := io.ReadAll(io.LimitReader(reader, runtimeMemberLimit+1))
		reader.Close()
		if err != nil || len(b) > runtimeMemberLimit {
			return nil, fmt.Errorf("archive member read failed")
		}
		results[base] = b
	}
	if len(results) != len(wanted) {
		return nil, fmt.Errorf("required archive member absent")
	}
	return results, nil
}

type actualReleaseRun struct {
	ID          int64
	Attempt     int64  `json:"run_attempt"`
	Source      string `json:"head_sha"`
	Branch      string `json:"head_branch"`
	Path, Event string
	Repository  struct {
		FullName string `json:"full_name"`
	}
	Actor struct{ Login string }
}
type actualReleaseRequest struct {
	Schema                 string `json:"schema_version"`
	Repository, Ref, Event string
	Source                 string `json:"source_sha"`
	Version                string `json:"source_version"`
	Run                    string `json:"run_id"`
	Attempt                string `json:"run_attempt"`
	Actor                  string
	Inputs                 struct {
		Role        string `json:"executor_role"`
		Type        string `json:"release_type"`
		Destination string
		DryRun      string `json:"dry_run"`
	}
	Production bool `json:"production_target"`
	Identity   struct {
		Source   string
		Workflow string `json:"workflow_ref"`
		Run      string `json:"run_id"`
		Attempt  string `json:"run_attempt"`
		Actor    string
	} `json:"runtime_identity_evidence"`
}
type actualReleaseJob struct {
	Schema     string `json:"schema_version"`
	Repository string
	Source     string `json:"source_sha"`
	Run        string `json:"run_id"`
	Attempt    string `json:"run_attempt"`
	Job        string `json:"producing_job"`
	Status     string `json:"job_status"`
	Outcome    string `json:"step_outcome"`
	Files      []struct {
		File   string
		Size   int `json:"size_bytes"`
		SHA256 string
	} `json:"evidence_files"`
}

func observeReleaseRequest(ev *boundary.AdmissionEvidence, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error)) error {
	return observeReleaseRequestMode(ev, api, jobLog, archive, false)
}

// A diagnostic materializer can observe an explicitly non-publishing request.
// Runtime publication admission never accepts this dry-run record.
func observeReleaseRequestMode(ev *boundary.AdmissionEvidence, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error), dryRun bool) error {
	x := ev.Executor
	if x == nil || !artifactSourcePattern.MatchString(ev.SourceSHA) || x.RunID <= 0 || x.RunAttempt <= 0 {
		return fmt.Errorf("release request coordinates incomplete")
	}
	runID := strconv.FormatInt(x.RunID, 10)
	attempt := strconv.FormatInt(x.RunAttempt, 10)
	var run actualReleaseRun
	if err := api("GET", fmt.Sprintf("%s/runs/%d/attempts/%d", provenanceRepo, x.RunID, x.RunAttempt), nil, &run); err != nil {
		return fmt.Errorf("release run unavailable")
	}
	if run.ID != x.RunID || run.Attempt != x.RunAttempt || run.Source != ev.SourceSHA || run.Branch != "main" || run.Path != x.WorkflowPath || run.Path != ".github/workflows/tooling-release.yml" || run.Event != "workflow_dispatch" || run.Repository.FullName != "Kinirin/PTSIP" || run.Actor.Login != x.ActorLogin || x.ProducingJob != "release-request-validation" {
		return fmt.Errorf("release run identity, actual actor or producer mismatch")
	}
	a, err := runtimeArtifact(api, x.RunID, "release-request-evidence-"+ev.SourceSHA+"-"+runID+"-"+attempt)
	if err != nil {
		return err
	}
	if _, err := ObserveReleaseRequestArtifact(ev.SourceSHA, x.RunID, x.RunAttempt, a, api, jobLog); err != nil {
		return err
	}
	members, err := runtimeArchiveMembers(a, archive, "release-request.json", "job-evidence.json")
	if err != nil {
		return err
	}
	var request actualReleaseRequest
	var job actualReleaseJob
	if json.Unmarshal(members["release-request.json"], &request) != nil || json.Unmarshal(members["job-evidence.json"], &job) != nil {
		return fmt.Errorf("release request records invalid")
	}
	if request.Schema != "ptsip-release-request-evidence/v1" || request.Repository != ev.Repository || request.Ref != ev.Ref || request.Event != ev.Event || request.Source != ev.SourceSHA || request.Version != ev.Version || request.Run != runID || request.Attempt != attempt || request.Actor != run.Actor.Login || request.Inputs.Role != x.Role || request.Inputs.Type != ev.ReleaseType || request.Inputs.Destination != ev.Destination || !request.Production || request.Identity.Source != "GITHUB_EVENT_AND_RUN_CONTEXT" || request.Identity.Workflow != "Kinirin/PTSIP/.github/workflows/tooling-release.yml@refs/heads/main" || request.Identity.Run != runID || request.Identity.Attempt != attempt || request.Identity.Actor != run.Actor.Login {
		return fmt.Errorf("authenticated request evidence does not bind expected self-declaration and target")
	}
	if request.Inputs.DryRun != strconv.FormatBool(dryRun) {
		return fmt.Errorf("release request dry-run mode does not match required invocation")
	}
	if job.Schema != "ptsip-release-job-evidence/v1" || job.Repository != ev.Repository || job.Source != ev.SourceSHA || job.Run != runID || job.Attempt != attempt || job.Job != "release-request-validation" || job.Status != "success" || job.Outcome != "success" {
		return fmt.Errorf("job evidence did not confirm successful validation")
	}
	matches := 0
	for _, f := range job.Files {
		if f.File == "release-request.json" {
			matches++
			if f.Size != len(members[f.File]) || f.SHA256 != Digest(members[f.File]) {
				return fmt.Errorf("request bytes differ from job record")
			}
		}
	}
	if matches != 1 {
		return fmt.Errorf("job request binding absent or ambiguous")
	}
	return nil
}

func candidateProducer(ev *boundary.AdmissionEvidence, v boundary.VerificationEvidence) (string, string, string, error) {
	a := ev.Artifact
	if a == nil {
		return "", "", "", fmt.Errorf("candidate absent")
	}
	// Fixed registered job and archive names, not caller-selected provenance.
	platform := a.Platform + "-" + a.Architecture
	if a.Architecture == "amd64" {
		if a.Platform == "windows-x64" || a.Platform == "windows-amd64" {
			platform = "windows-amd64"
		}
		if a.Platform == "linux-x64" || a.Platform == "linux-amd64" {
			platform = "linux-amd64"
		}
	}
	if a.Architecture == "arm64" && a.Platform == "linux-arm64" {
		platform = "linux-arm64"
	}
	suffix := "-attempt-" + strconv.FormatInt(v.WorkflowRunAttempt, 10)
	switch ev.Service {
	case boundary.ServiceGitHub:
		switch platform {
		case "windows-amd64":
			return "Build and install / github / windows-2025", "Preserve exact native ZIP and installation evidence", "github-" + platform + "-zip-evidence-" + ev.SourceSHA + suffix, nil
		case "linux-amd64":
			return "Build and install / github / ubuntu-24.04", "Preserve exact native ZIP and installation evidence", "github-" + platform + "-zip-evidence-" + ev.SourceSHA + suffix, nil
		case "linux-arm64":
			return "Build and install / github / ubuntu-24.04-arm", "Run actions/upload-artifact@v7", "github-" + platform + "-zip-evidence-" + ev.SourceSHA, nil
		}
	case boundary.ServicePyPI:
		switch platform {
		case "windows-amd64":
			return "Build and install / pypi / windows-2025", "Preserve exact verified Wheel bytes", "wheel-distribution-" + platform + suffix, nil
		case "linux-amd64":
			return "Build and install / pypi / Debian Bookworm amd64", "Preserve exact verified Wheel bytes", "wheel-distribution-" + platform + suffix, nil
		case "linux-arm64":
			return "Build and install / pypi / Debian Bookworm arm64", "Preserve exact verified Wheel bytes", "wheel-distribution-" + platform + suffix, nil
		}
	}
	return "", "", "", fmt.Errorf("no registered producer mapping for artifact target")
}

func observeCandidate(root string, ev *boundary.AdmissionEvidence, candidatePath string, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error)) error {
	a := ev.Artifact
	if a == nil || candidatePath == "" || !artifactSourcePattern.MatchString(ev.SourceSHA) || !archiveDigestPattern.MatchString("sha256:"+a.SHA256) || a.SizeBytes <= 0 || a.SizeBytes > runtimeMemberLimit {
		return fmt.Errorf("exact candidate identity incomplete")
	}
	if ev.SourceSHA != ev.HeadSHA || ev.SourceSHA != ev.MainSHA {
		return fmt.Errorf("expected exact source identity mismatch")
	}
	head, err := Run(root, "git", "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != ev.SourceSHA {
		return fmt.Errorf("actual checkout differs")
	}
	status, err := Run(root, "git", "status", "--porcelain", "--untracked-files=no")
	if err != nil || len(bytes.TrimSpace(status)) != 0 {
		return fmt.Errorf("actual tracked checkout not clean")
	}
	var main struct{ Object struct{ SHA string } }
	if err := api("GET", "repos/Kinirin/PTSIP/git/ref/heads/main", nil, &main); err != nil || main.Object.SHA != ev.SourceSHA {
		return fmt.Errorf("observed main revision differs or unavailable")
	}
	if !filepath.IsAbs(candidatePath) {
		candidatePath = filepath.Join(root, candidatePath)
	}
	if filepath.Base(candidatePath) != a.FileName || filepath.Base(a.FileName) != a.FileName {
		return fmt.Errorf("candidate name mismatch")
	}
	stat, err := os.Lstat(candidatePath)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() != a.SizeBytes {
		return fmt.Errorf("candidate missing, not a regular file or size mismatch")
	}
	file, err := os.Open(candidatePath)
	if err != nil {
		return fmt.Errorf("candidate unreadable")
	}
	defer file.Close()
	local, err := io.ReadAll(io.LimitReader(file, runtimeMemberLimit+1))
	if err != nil || int64(len(local)) != a.SizeBytes || Digest(local) != a.SHA256 {
		return fmt.Errorf("actual candidate bytes mismatch")
	}
	var producers []boundary.VerificationEvidence
	for _, v := range ev.Verification {
		if v.Obligation == boundary.ObligationG06 && v.Service == ev.Service && v.SourceSHA == ev.SourceSHA && v.ArtifactSHA256 == a.SHA256 && v.Result == "PASS" && v.Origin == boundary.EvidenceOriginProducingJob {
			producers = append(producers, v)
		}
	}
	if len(producers) != 1 {
		return fmt.Errorf("candidate producing job coordinates missing or ambiguous")
	}
	v := producers[0]
	job, step, name, err := candidateProducer(ev, v)
	if err != nil || v.ProducingJob != job || v.WorkflowRunID <= 0 || v.WorkflowRunAttempt <= 0 {
		return fmt.Errorf("candidate producer mismatch")
	}
	artifact, err := runtimeArtifact(api, v.WorkflowRunID, name)
	if err != nil {
		return err
	}
	if _, err := ObserveProducingArtifact(ev.SourceSHA, v.WorkflowRunID, v.WorkflowRunAttempt, job, step, artifact, api, jobLog); err != nil {
		return err
	}
	members, err := runtimeArchiveMembers(artifact, archive, a.FileName)
	if err != nil {
		return err
	}
	if !bytes.Equal(local, members[a.FileName]) {
		return fmt.Errorf("authenticated archive member differs from local exact bytes")
	}
	return nil
}
