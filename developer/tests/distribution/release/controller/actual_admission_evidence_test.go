package releasecontroller_test

import (
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func TestEvaluateAdmissionDoesNotAuthenticateCallerJSON(t *testing.T) {
	sha := strings.Repeat("a", 40)
	digest := strings.Repeat("b", 64)
	ev := &boundary.AdmissionEvidence{
		SchemaVersion: "ptsip-release-admission-evidence/v1",
		Repository:    "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch",
		SourceSHA: sha, HeadSHA: sha, MainSHA: sha, ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8",
		Destination: "github", Service: boundary.ServiceGitHub,
		Executor: &boundary.ExecutorIdentityEvidence{Role: "PROJECT_OWNER", Repository: "Kinirin/PTSIP",
			WorkflowPath: ".github/workflows/tooling-release.yml", WorkflowRef: "refs/heads/main", Event: "workflow_dispatch",
			RunID: 9001, RunAttempt: 1, ProducingJob: "github-admission", ActorLogin: "Kinirin",
			DelegationRef: "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220#execution_delegation"},
		Artifact: &boundary.ArtifactIdentity{Service: boundary.ServiceGitHub, FileName: "ptsip-0.3.8-windows-amd64.zip",
			SizeBytes: 4096, SHA256: digest, SourceSHA: sha, Version: "0.3.8", Platform: "windows-x64", Architecture: "amd64", Stage: "VERIFIED"},
	}
	for _, obligation := range []string{boundary.ObligationBuild, boundary.ObligationInstall, boundary.ObligationTargetCoverage, boundary.ObligationG06} {
		ev.Verification = append(ev.Verification, boundary.VerificationEvidence{Obligation: obligation, Service: boundary.ServiceGitHub,
			Platform: "windows-x64", SourceSHA: sha, ArtifactSHA256: digest, WorkflowRunID: 7001, WorkflowRunAttempt: 2,
			ProducingJob: "claimed-job", Result: "PASS", Origin: boundary.EvidenceOriginProducingJob})
	}
	root := testrepo.Root(t)
	structural := boundary.EvaluatePublicationAdmission(root, ev)
	if structural.Status != boundary.AdmissionStatusBlocked || len(structural.Unsatisfied) != 1 ||
		!strings.Contains(structural.Unsatisfied[0], boundary.ConditionOwnerApproval) {
		t.Fatalf("fixture must retain unverified current approval: %v", structural.Unsatisfied)
	}
	runtime := release.EvaluateAdmission(root, ev)
	if runtime.Status != boundary.AdmissionStatusBlocked || runtime.PublicationAuthorized {
		t.Fatalf("caller proof promoted: %+v", runtime)
	}
	for _, name := range []string{boundary.ConditionOwnerApproval, boundary.ConditionExecutorAuthority, boundary.ConditionExactIdentity, boundary.ConditionMandatoryEvidence} {
		found := false
		for _, c := range runtime.Conditions {
			if c.Condition == name {
				found = c.Status == boundary.ConditionUnresolved
			}
		}
		if !found {
			t.Fatalf("caller evidence promoted for %s", name)
		}
	}
	ev.Executor.Role = "AGENT_2"
	runtime = release.EvaluateAdmission(root, ev)
	for _, c := range runtime.Conditions {
		if c.Condition == boundary.ConditionExecutorAuthority && c.Status != boundary.ConditionUnsatisfied {
			t.Fatalf("invalid role not rejected: %+v", c)
		}
	}
}
