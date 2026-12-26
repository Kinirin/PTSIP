package releasecontroller

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/internal/operationalgrant"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

type IndependentServiceResult struct {
	Service               string                                `json:"service"`
	Status                string                                `json:"status"`
	PublicationAuthorized bool                                  `json:"publication_authorized"`
	Targets               map[string]boundary.AdmissionDecision `json:"targets"`
	Blockers              []string                              `json:"blockers"`
}

// ExecuteIndependentService evaluates every required target before any
// credential-bearing transport could be constructed. The operational activation
// and release presentation/History prerequisites are still unresolved; no
// asset upload or carrier creation is reachable in this candidate.
func ExecuteIndependentService(root, output, destination string) (IndependentServiceResult, error) {
	out := IndependentServiceResult{Status: "BLOCKED", Targets: map[string]boundary.AdmissionDecision{}}
	switch destination {
	case "github":
		out.Service = boundary.ServiceGitHub
	case "pypi":
		out.Service = boundary.ServicePyPI
	default:
		return out, fmt.Errorf("select exactly one registered publication service")
	}
	if _, err := SafePath(root, output); err != nil {
		return out, err
	}
	var first *boundary.AdmissionEvidence
	var admitted []admittedServiceAsset
	for _, target := range approvedReleaseTargets {
		dir := output + "/" + destination + "-" + target
		spec, err := ReadPreviewSpec(root, dir+"/preview.json")
		if err != nil {
			out.Blockers = append(out.Blockers, target+": "+err.Error())
			continue
		}
		ev, err := ReadAdmissionEvidence(root, dir+"/admission-evidence.json")
		if err != nil || ev == nil || ev.Artifact == nil || ev.Executor == nil {
			out.Blockers = append(out.Blockers, target+": exact evidence missing")
			continue
		}
		a, x := ev.Artifact, ev.Executor
		if ev.Service != out.Service || spec.Service != out.Service || a.Service != out.Service || a.Platform != target ||
			ev.SourceSHA != spec.Scope.Source || ev.HeadSHA != spec.Scope.Head || ev.MainSHA != spec.Scope.Main ||
			ev.Repository != spec.Scope.Repository || ev.Ref != spec.Scope.Ref || ev.Event != spec.Scope.Event ||
			ev.Version != spec.Scope.Version || ev.ReleaseType != spec.Scope.ReleaseType || x.Role != spec.Scope.Executor ||
			filepath.Base(a.FileName) != a.FileName || strings.ContainsAny(a.FileName, "/\\:") {
			out.Blockers = append(out.Blockers, target+": service/source/scope mismatch")
			continue
		}
		if first != nil && (first.Repository != ev.Repository || first.Ref != ev.Ref || first.Event != ev.Event ||
			first.SourceSHA != ev.SourceSHA || first.HeadSHA != ev.HeadSHA || first.MainSHA != ev.MainSHA ||
			first.Version != ev.Version || first.ReleaseType != ev.ReleaseType || first.Destination != ev.Destination ||
			!reflect.DeepEqual(first.Executor, ev.Executor) || !reflect.DeepEqual(first.TargetCoverage, ev.TargetCoverage)) {
			out.Blockers = append(out.Blockers, target+": inconsistent service invocation or coordinates")
			continue
		}
		if first == nil {
			first = ev
		}
		candidate := dir + "/" + a.FileName
		if (spec.GitHub != nil && spec.PyPI == nil && destination == "github" && spec.GitHub.ContentsPath == candidate &&
			spec.GitHub.Candidate.FileName == a.FileName && spec.GitHub.Candidate.SHA256 == a.SHA256 && spec.GitHub.Evidence.ByteCount == a.SizeBytes) ||
			(spec.PyPI != nil && spec.GitHub == nil && destination == "pypi" && spec.PyPI.ContentsPath == candidate &&
				spec.PyPI.Candidate.Filename == a.FileName && spec.PyPI.Candidate.BytesSHA256 == a.SHA256 && spec.PyPI.Evidence.MeasuredSize == a.SizeBytes) {
			if _, err = SafePath(root, candidate); err != nil {
				out.Blockers = append(out.Blockers, target+": "+err.Error())
				continue
			}
		} else {
			out.Blockers = append(out.Blockers, target+": exact artifact binding mismatch")
			continue
		}
		preview, err := PreviewPublication(root, spec)
		if err != nil || !preview.PreviewExecuted || preview.PublishExecuted || preview.PublicationAuthorized {
			out.Blockers = append(out.Blockers, target+": nonpublishing exact preview failed")
			continue
		}
		decision := EvaluateRuntimeAdmission(root, ev, candidate)
		out.Targets[target] = decision
		conditions := make([]operationalgrant.Condition, 0, len(decision.Conditions))
		for _, c := range decision.Conditions {
			conditions = append(conditions, operationalgrant.Condition{Name: c.Condition, Status: c.Status})
		}
		claim := operationalgrant.Binding{Repository: ev.Repository, Ref: ev.Ref, Event: ev.Event, Role: x.Role, ReleaseType: ev.ReleaseType,
			Version: ev.Version, SourceSHA: ev.SourceSHA, Service: ev.Service, FileName: a.FileName, SHA256: a.SHA256, Platform: a.Platform,
			Architecture: a.Architecture, Stage: a.Stage, SizeBytes: a.SizeBytes, RunID: x.RunID, RunAttempt: x.RunAttempt,
			ProducingJob: x.ProducingJob, ActorLogin: x.ActorLogin}
		permit, err := operationalgrant.Issue(conditions, claim, decision.EffectivePlanState)
		if err == nil {
			err = boundary.RequireOperationalPublication(root, permit, claim)
		}
		if err != nil {
			out.Blockers = append(out.Blockers, target+": "+err.Error())
		} else {
			admitted = append(admitted, admittedServiceAsset{spec: spec, permit: permit, claim: claim})
		}
	}
	var presentation *IndependentPresentation
	if first != nil && destination == "github" {
		prepared, err := PrepareIndependentPresentation(root, first.SourceSHA, first.Version)
		if err != nil {
			out.Blockers = append(out.Blockers, "RELEASE_PRESENTATION_UNRESOLVED: "+err.Error())
		} else {
			presentation = &prepared
		}
	}
	// The previous actual publication's authoritative historical resource view
	// and current independent History consumer connection are not yet resolved.
	// Keep this explicit blocker; no transport or actual History mutation.
	out.Blockers = append(out.Blockers, "INDEPENDENT_HISTORY_READINESS_UNRESOLVED")
	if len(out.Blockers) > 0 {
		return out, fmt.Errorf("INDEPENDENT_SERVICE_PUBLICATION_BLOCKED: %s", strings.Join(out.Blockers, "; "))
	}
	if err := executeServiceTransfers(root, out.Service, admitted, presentation, operationalTransports); err != nil {
		return out, err
	}
	out.Status = "SERVICE_ASSETS_OBSERVED"
	out.PublicationAuthorized = true
	return out, nil
}
