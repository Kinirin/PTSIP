package history

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
)

// ActionsSelection is a transient selector, not proof of any service relation.
type ActionsSelection struct {
	RunID      int64
	Attempt    int
	JobID      int64
	ArtifactID int64
	Revision   string
	Version    string
	Filename   string
	Digest     string
	Target     pypi.WheelTarget
}

// ActionsInspection reports only run membership and consistency. It does not
// contain a trusted handoff or imply a verified producing job.
type ActionsInspection struct {
	RunID         int64
	ArtifactID    int64
	ArchiveDigest string
	WheelDigest   string
	MeasuredSize  int64
}

// ActionsSupplier uses the existing service query and configured PyPI query.
// Neither the selectors nor the transport fixtures confer evidence authority.
type ActionsSupplier struct {
	config     pypi.Config
	project    string
	actions    *github.Client
	published  *query.Client
	storage    http.RoundTripper
	selections []ActionsSelection
}

func NewActionsSupplier(config pypi.Config, project string, actions *github.Client,
	pypiTransport, storageTransport http.RoundTripper, selections []ActionsSelection,
) (*ActionsSupplier, error) {
	published, err := query.New(config.QueryInput(), pypiTransport)
	if err != nil || config.QueryInput().APIBaseURL != "https://pypi.org" || project == "" || actions == nil || len(selections) == 0 {
		return nil, fmt.Errorf("production PyPI and Actions evidence selection required")
	}
	return &ActionsSupplier{config, project, actions, published, storageTransport, slices.Clone(selections)}, nil
}

func succeeded(status string, conclusion *string) bool {
	return status == "completed" && conclusion != nil && *conclusion == "success"
}

func targetJob(target pypi.WheelTarget) (string, string, error) {
	switch target.NativeTarget {
	case pypi.NativeTarget{OS: "windows", Architecture: "amd64"}:
		return "Build and install / pypi / windows-2025", "wheel-verification-windows-amd64", nil
	case pypi.NativeTarget{OS: "linux", Architecture: "amd64"}:
		return "Build and install / pypi / Debian Bookworm amd64", "wheel-verification-linux-amd64", nil
	default:
		return "", "", fmt.Errorf("no existing Wheel verification job for selected native target")
	}
}

func (s *ActionsSupplier) acquire(ctx context.Context, sel ActionsSelection) (github.WorkflowArtifact, []byte, error) {
	empty := github.WorkflowArtifact{}
	if sel.RunID <= 0 || sel.Attempt <= 0 || sel.JobID <= 0 || sel.ArtifactID <= 0 ||
		!historyRevision.MatchString(sel.Revision) || !historyDigest.MatchString(sel.Digest) {
		return empty, nil, fmt.Errorf("invalid verification evidence selection")
	}
	jobName, artifactPrefix, err := targetJob(sel.Target)
	if err != nil {
		return empty, nil, err
	}
	if !slices.Contains(s.config.BuildInput().Targets, sel.Target) {
		return empty, nil, fmt.Errorf("selected native target differs from operational configuration")
	}
	repository, err := s.actions.RepositoryIdentity(ctx)
	if err != nil {
		return empty, nil, err
	}
	if !strings.EqualFold(repository.FullName, "Kinirin/PTSIP") {
		return empty, nil, fmt.Errorf("verification repository is not the assigned project")
	}
	workflow, err := s.actions.Workflow(ctx, "tooling-test.yml")
	if err != nil {
		return empty, nil, err
	}
	run, err := s.actions.WorkflowRun(ctx, sel.RunID)
	if err != nil {
		return empty, nil, err
	}
	if run.Repository.ID != repository.ID || run.HeadRepository.ID != repository.ID ||
		!strings.EqualFold(run.Repository.FullName, repository.FullName) || !strings.EqualFold(run.HeadRepository.FullName, repository.FullName) ||
		run.WorkflowID != workflow.ID || run.Path != workflow.Path || run.Event != "workflow_dispatch" ||
		run.HeadSHA != sel.Revision || run.Attempt != sel.Attempt || run.Status != "completed" || run.Conclusion == nil ||
		(*run.Conclusion != "success" && *run.Conclusion != "failure") {
		return empty, nil, fmt.Errorf("repository, workflow, revision, run attempt or conclusion differs")
	}
	// A successful job is independently observed, but its success cannot
	// establish that this particular archive was produced by that job.
	seenJobs := map[int64]bool{}
	// The Wheel job depends on current-engine-proof and both fresh
	// derivations. Do not gate PyPI on the unrelated GitHub ZIP result.
	requiredProof := map[string]int{
		"Current engine source / engine-snapshot":         0,
		"Current engine source / engine-dependency-graph": 0,
		"Verify exact committed engine source":            0,
	}
	jobMatches, nameMatches, jobTotal := 0, 0, -1
	for page := 1; ; page++ {
		if page > 100 {
			return empty, nil, fmt.Errorf("Actions job pagination limit exceeded")
		}
		result, err := s.actions.WorkflowJobs(ctx, sel.RunID, sel.Attempt, page)
		if err != nil {
			return empty, nil, err
		}
		if result.TotalCount == nil || *result.TotalCount < 0 || (jobTotal >= 0 && jobTotal != *result.TotalCount) {
			return empty, nil, fmt.Errorf("inconsistent Actions job inventory count")
		}
		jobTotal = *result.TotalCount
		for _, job := range result.Jobs {
			if seenJobs[job.ID] {
				return empty, nil, fmt.Errorf("duplicate Actions job across pages")
			}
			seenJobs[job.ID] = true
			if _, required := requiredProof[job.Name]; required {
				if job.HeadSHA != sel.Revision || job.Attempt != sel.Attempt || !succeeded(job.Status, job.Conclusion) {
					return empty, nil, fmt.Errorf("required Wheel source-proof job did not succeed at the selected revision and attempt")
				}
				requiredProof[job.Name]++
			}
			if job.Name == jobName {
				nameMatches++
			}
			if job.ID != sel.JobID {
				continue
			}
			jobMatches++
			if job.Name != jobName || job.HeadSHA != sel.Revision || job.Attempt != sel.Attempt || !succeeded(job.Status, job.Conclusion) {
				return empty, nil, fmt.Errorf("selected producing job coordinates or conclusion differ")
			}
			steps := 0
			for _, step := range job.Steps {
				if step.Name == "Preserve producer and independent Wheel measurements" {
					if !succeeded(step.Status, step.Conclusion) {
						return empty, nil, fmt.Errorf("Wheel evidence preservation step failed")
					}
					steps++
				}
			}
			if steps != 1 {
				return empty, nil, fmt.Errorf("missing or ambiguous Wheel evidence preservation step")
			}
		}
		if !result.HasNext {
			break
		}
	}
	if jobMatches != 1 || nameMatches != 1 || len(seenJobs) != jobTotal {
		return empty, nil, fmt.Errorf("missing or ambiguous Actions producing job")
	}
	for _, count := range requiredProof {
		if count != 1 {
			return empty, nil, fmt.Errorf("missing or ambiguous required Wheel source-proof job")
		}
	}
	artifactName := fmt.Sprintf("%s-attempt-%d", artifactPrefix, sel.Attempt)
	seenArtifacts := map[int64]bool{}
	var selected github.WorkflowArtifact
	matches, artifactTotal := 0, -1
	for page := 1; ; page++ {
		if page > 100 {
			return empty, nil, fmt.Errorf("Actions artifact pagination limit exceeded")
		}
		result, err := s.actions.WorkflowArtifacts(ctx, sel.RunID, page)
		if err != nil {
			return empty, nil, err
		}
		if artifactTotal >= 0 && artifactTotal != result.TotalCount {
			return empty, nil, fmt.Errorf("inconsistent Actions artifact inventory count")
		}
		artifactTotal = result.TotalCount
		for _, artifact := range result.Artifacts {
			if seenArtifacts[artifact.ID] {
				return empty, nil, fmt.Errorf("duplicate Actions artifact across pages")
			}
			seenArtifacts[artifact.ID] = true
			if artifact.Name != artifactName {
				continue
			}
			matches++
			if artifact.ID == sel.ArtifactID {
				selected = artifact
			}
		}
		if !result.HasNext {
			break
		}
	}
	if matches != 1 || selected.ID != sel.ArtifactID || len(seenArtifacts) != artifactTotal ||
		selected.Run.ID != sel.RunID || selected.Run.RepositoryID != repository.ID ||
		selected.Run.HeadRepositoryID != repository.ID || selected.Run.HeadSHA != sel.Revision {
		return empty, nil, fmt.Errorf("missing, ambiguous or unbound Actions archive")
	}
	raw, err := s.actions.DownloadWorkflowArtifact(ctx, selected, s.storage)
	if err != nil {
		return empty, nil, err
	}
	return selected, raw, nil
}

// Inspect verifies run-level membership, archive integrity, measured values and
// actual PyPI bytes. An inspection is deliberately not a provenance approval.
func (s *ActionsSupplier) Inspect(ctx context.Context, sel ActionsSelection) (ActionsInspection, error) {
	artifact, raw, err := s.acquire(ctx, sel)
	if err != nil {
		return ActionsInspection{}, err
	}
	body, err := s.published.ObserveWheel(ctx, s.project, sel.Version, sel.Filename)
	if err != nil {
		return ActionsInspection{}, err
	}
	handoff, _, err := CheckReports(s.config, s.project, sel.Version, sel.Revision, sel.Filename, sel.Digest, sel.Target, raw, body)
	if err != nil {
		return ActionsInspection{}, err
	}
	return ActionsInspection{sel.RunID, artifact.ID, *artifact.Digest, handoff.Wheel().BytesSHA256, handoff.Size()}, nil
}

// Evidence is the existing Observer callback. REST artifact facts authenticate
// run membership only; the name's attempt suffix and successful job do not
// authenticate the producing job/attempt. Existing reports also do not bind
// the native fixture configuration to the operational composition. Until an
// existing approved evidence owner can establish both, do not return a handoff.
func (s *ActionsSupplier) Evidence(ctx context.Context, project, version, revision, filename, digest string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
	var selected ActionsSelection
	matches := 0
	for _, sel := range s.selections {
		if project == s.project && version == sel.Version && revision == sel.Revision && filename == sel.Filename && digest == sel.Digest {
			selected = sel
			matches++
		}
	}
	if matches != 1 {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, fmt.Errorf("missing or ambiguous Actions evidence selection")
	}
	if _, err := s.Inspect(ctx, selected); err != nil {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, err
	}
	return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, fmt.Errorf("G06: Actions artifact lacks authenticated producing-job and run-attempt binding; operational composition evidence also unresolved")
}

// Observer connects the service acquisition path to the existing consumer
// without changing product dependencies or enabling History materialization.
func (s *ActionsSupplier) Observer(transport http.RoundTripper) func(context.Context, string, string, string, string, string, string) ([]byte, error) {
	return Observer(s.config, s.project, transport, s.Evidence)
}
