package releasecontroller

import (
	"fmt"
	historyspec "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/internal/operationalgrant"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

type IndependentServiceResult struct {
	Service               string                                  `json:"service"`
	Status                string                                  `json:"status"`
	PublicationAuthorized bool                                    `json:"publication_authorized"`
	Targets               map[string]boundary.AdmissionDecision   `json:"targets"`
	History               *historyspec.HistoricalComparisonReport `json:"history,omitempty"`
	HistoryRecords        []historyspec.HistoryRecord             `json:"history_records,omitempty"`
	Blockers              []string                                `json:"blockers"`
}

// ExecuteIndependentService evaluates every required target before any
// credential-bearing transport could be constructed. The operational activation
// and release presentation/History prerequisites remain fail-closed; only
// a separately authorized future invocation can reach asset transport.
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
	var historySelection IndependentSelection
	var historyArtifact *boundary.ArtifactIdentity
	var historyCandidate string
	historyChecks := 0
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
		exact, mandatory := false, false
		for _, c := range decision.Conditions {
			if c.Condition == boundary.ConditionExactIdentity {
				exact = c.Status == boundary.ConditionSatisfied
			}
			if c.Condition == boundary.ConditionMandatoryEvidence {
				mandatory = c.Status == boundary.ConditionSatisfied
			}
		}
		if exact && mandatory {
			historyChecks++
			if target == "linux-amd64" {
				for _, coord := range ev.TargetCoverage {
					if coord.Platform == target {
						historySelection = IndependentSelection{Service: out.Service, Platform: target, RunID: coord.WorkflowRunID, Attempt: coord.WorkflowRunAttempt}
						historyArtifact = a
						historyCandidate = candidate
					}
				}
			}
		}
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
	var history legacyHistoryPreparation
	var historyErr error
	// History verification is independent of permission issuance; the current
	// exact three-target evidence must be satisfied before preflight.
	if historyChecks != len(approvedReleaseTargets) || historyArtifact == nil || first == nil || historySelection.RunID <= 0 || historySelection.Attempt <= 0 {
		historyErr = fmt.Errorf("exact service verification evidence unavailable")
	} else {
		path, e := SafePath(root, historyCandidate)
		if e != nil {
			historyErr = e
		} else {
			info, e := os.Lstat(path)
			if e != nil || !info.Mode().IsRegular() || info.Size() != historyArtifact.SizeBytes || info.Size() > runtimeMemberLimit {
				historyErr = fmt.Errorf("invalid candidate bytes for History")
			} else {
				raw, e := os.ReadFile(path)
				if e != nil || int64(len(raw)) != historyArtifact.SizeBytes || Digest(raw) != historyArtifact.SHA256 {
					historyErr = fmt.Errorf("candidate History bytes differ")
				} else {
					history, historyErr = prepareIndependentLegacyHistory(root, out.Service, first.SourceSHA, first.Version, historyArtifact.FileName, historyArtifact.SHA256, raw)
					out.History = &history.report
					if historyErr == nil && (!history.report.ComparisonReady || !history.report.HistoryReady) {
						historyErr = fmt.Errorf("item-specific comparison or immutable History preflight unresolved: %s", history.report.HistoryBlocker)
					}
					if reportPath, e := SafePath(root, output+"/"+destination+"-history-preflight.json"); e != nil {
						historyErr = e
					} else if e = WriteJSON(reportPath, history.report); e != nil {
						historyErr = e
					}
				}
			}
		}
	}
	if historyErr != nil {
		out.Blockers = append(out.Blockers, "INDEPENDENT_HISTORY_READINESS_UNRESOLVED: "+historyErr.Error())
	}
	if len(out.Blockers) > 0 {
		return out, fmt.Errorf("INDEPENDENT_SERVICE_PUBLICATION_BLOCKED: %s", strings.Join(out.Blockers, "; "))
	}
	if err := executeServiceTransfers(root, out.Service, admitted, presentation, operationalTransports); err != nil {
		return out, err
	}
	out.Status = "SERVICE_ASSETS_OBSERVED"
	out.PublicationAuthorized = true
	records, err := history.complete(root, output, historySelection)
	out.HistoryRecords = records
	if err != nil {
		out.Status = "SERVICE_ASSETS_OBSERVED_HISTORY_UNRESOLVED"
		out.Blockers = append(out.Blockers, "ACTUAL_HISTORY_UNRESOLVED: "+err.Error())
		return out, err
	}
	out.Status = "SERVICE_ASSETS_OBSERVED_HISTORY_MATERIALIZED"
	return out, nil
}
