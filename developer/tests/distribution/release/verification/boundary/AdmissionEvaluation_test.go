package boundary_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

const (
	evalPolicyPath    = "developer/policy/ARCH/MPD-ARCH-5000.yaml"
	evalPlanPath      = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
	evalSourceSHA     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	evalArtifactSHA   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	evalDelegationRef = "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220#execution_delegation"
)

func copyEvalFile(t *testing.T, root, relative string) {
	t.Helper()
	source := filepath.Join(testrepo.Root(t), relative)
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(target, raw, 0644); err != nil {
		t.Fatal(err)
	}
}

// evaluationFixture builds an isolated, non-production root with the effective
// policy and the official aligned plan. No identity binding registry exists:
// executor identity recording is SELF_DECLARED and reuses existing GitHub
// execution records.
func evaluationFixture(t *testing.T) string {
	t.Helper()
	root := fixture(t)
	copyEvalFile(t, root, evalPolicyPath)
	copyEvalFile(t, root, evalPlanPath)
	return root
}

func validEvidence(service string) *AdmissionEvidence {
	artifact := &ArtifactIdentity{
		Service: service, SizeBytes: 4096, SHA256: evalArtifactSHA, SourceSHA: evalSourceSHA,
		Version: "0.3.8", Platform: "windows-x64", Architecture: "amd64", Stage: "VERIFIED",
	}
	switch service {
	case ServiceGitHub:
		artifact.FileName = "ptsip-0.3.8-windows-amd64.zip"
	case ServicePyPI:
		artifact.FileName = "ptsip-0.3.8-py3-none-win_amd64.whl"
	}
	evidence := &AdmissionEvidence{
		SchemaVersion: "ptsip-release-admission-evidence/v1",
		Repository:    "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch",
		SourceSHA: evalSourceSHA, HeadSHA: evalSourceSHA, MainSHA: evalSourceSHA,
		ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8", Destination: "github", Service: service,
		Executor: &ExecutorIdentityEvidence{
			Role: "AGENT_1", Repository: "Kinirin/PTSIP", WorkflowPath: ".github/workflows/tooling-release.yml",
			WorkflowRef: "refs/heads/main", Event: "workflow_dispatch", RunID: 9001, RunAttempt: 1,
			ProducingJob: "github-admission", ActorLogin: "Kinirin", DelegationRef: evalDelegationRef,
		},
		Artifact: artifact,
	}
	for _, obligation := range []string{ObligationBuild, ObligationInstall, ObligationTargetCoverage, ObligationG06} {
		evidence.Verification = append(evidence.Verification, VerificationEvidence{
			Obligation: obligation, Service: service, Platform: "windows-x64",
			SourceSHA: evalSourceSHA, ArtifactSHA256: evalArtifactSHA,
			WorkflowRunID: 7001, WorkflowRunAttempt: 2, ProducingJob: "developer-native-build-install",
			Result: "PASS", Origin: EvidenceOriginProducingJob,
		})
	}
	return evidence
}

func condition(decision AdmissionDecision, name string) Condition {
	for _, c := range decision.Conditions {
		if c.Condition == name {
			return c
		}
	}
	return Condition{Condition: name, Status: "MISSING"}
}

func TestAdmissionEvaluationSatisfiesConditionsWithIsolatedFixture(t *testing.T) {
	for _, service := range []string{ServiceGitHub, ServicePyPI} {
		t.Run(service, func(t *testing.T) {
			root := evaluationFixture(t)
			decision := EvaluatePublicationAdmission(root, validEvidence(service))
			if decision.Status != AdmissionStatusBlocked || condition(decision, ConditionOwnerApproval).Status != ConditionUnresolved ||
				condition(decision, ConditionPlanContractAligned).Status != ConditionSatisfied {
				t.Fatalf("fixture must retain missing current approval: %+v", decision.Unsatisfied)
			}
			if decision.PublicationAuthorized || decision.DeclarationGrantsAuthority {
				t.Fatal("evaluation must never authorize publication or grant authority from the declaration")
			}
			if decision.EffectivePlanState != "HOLD" || decision.AutomaticPublication != "SUSPENDED" {
				t.Fatalf("plan hold/suspension lost: %+v", decision)
			}
			if decision.ExecutorIdentityRecording != ExecutorIdentityRecording {
				t.Fatalf("executor identity recording = %s", decision.ExecutorIdentityRecording)
			}
		})
	}
}

func TestExecutorAuthorityAllowsOwnerAndAgent1SelfDeclaration(t *testing.T) {
	root := evaluationFixture(t)
	for _, role := range []string{"AGENT_1", "PROJECT_OWNER"} {
		t.Run(role, func(t *testing.T) {
			evidence := validEvidence(ServiceGitHub)
			evidence.Executor.Role = role
			d := EvaluatePublicationAdmission(root, evidence)
			if d.Status != AdmissionStatusBlocked || condition(d, ConditionOwnerApproval).Status != ConditionUnresolved ||
				condition(d, ConditionExecutorAuthority).Status != ConditionSatisfied {
				t.Fatalf("%s historical structural evidence misclassified: %+v", role, d.Unsatisfied)
			}
			c := condition(d, ConditionExecutorAuthority)
			if !strings.Contains(c.Detail, "self-declared role "+role) || !strings.Contains(c.Detail, "declaration grants no authority") {
				t.Fatalf("self-declared role not recorded in condition detail: %+v", c)
			}
			if !strings.Contains(c.Detail, "independent role authentication not required") {
				t.Fatalf("identity simplification not reflected: %+v", c)
			}
		})
	}
}

func TestAdmissionEvaluationRejectsInapplicableAuthority(t *testing.T) {
	root := evaluationFixture(t)
	cases := []struct {
		name   string
		mutate func(*AdmissionEvidence)
		status string
		want   string
	}{
		{"revoked", func(e *AdmissionEvidence) { e.Executor.Revoked = true }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_INACTIVE"},
		{"completed", func(e *AdmissionEvidence) { e.Executor.Completed = true }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_INACTIVE"},
		{"redelegated", func(e *AdmissionEvidence) { e.Executor.Redelegated = true }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_INACTIVE"},
		{"unauthorized_role", func(e *AdmissionEvidence) { e.Executor.Role = "AGENT_2" }, ConditionUnsatisfied, "EXECUTOR_ROLE_UNAUTHORIZED"},
		{"empty_role", func(e *AdmissionEvidence) { e.Executor.Role = "" }, ConditionUnsatisfied, "EXECUTOR_ROLE_UNAUTHORIZED"},
		{"wrong_delegation_ref", func(e *AdmissionEvidence) { e.Executor.DelegationRef = "other" }, ConditionUnsatisfied, "EXECUTOR_DELEGATION_REF_MISMATCH"},
		{"wrong_workflow_ref", func(e *AdmissionEvidence) { e.Executor.WorkflowRef = "refs/heads/0.3.8-rl1" }, ConditionUnsatisfied, "EXECUTOR_SCOPE_MISMATCH"},
		{"automatic_event", func(e *AdmissionEvidence) { e.Executor.Event = "push" }, ConditionUnsatisfied, "EXECUTOR_SCOPE_MISMATCH"},
		{"wrong_repository", func(e *AdmissionEvidence) { e.Executor.Repository = "fork/PTSIP" }, ConditionUnsatisfied, "EXECUTOR_SCOPE_MISMATCH"},
		{"missing_run_provenance", func(e *AdmissionEvidence) { e.Executor.RunID = 0 }, ConditionUnsatisfied, "EXECUTOR_RUNTIME_PROVENANCE_INCOMPLETE"},
		{"missing_run_attempt", func(e *AdmissionEvidence) { e.Executor.RunAttempt = 0 }, ConditionUnsatisfied, "EXECUTOR_RUNTIME_PROVENANCE_INCOMPLETE"},
		{"missing_actor_record", func(e *AdmissionEvidence) { e.Executor.ActorLogin = "" }, ConditionUnsatisfied, "EXECUTOR_RUNTIME_PROVENANCE_INCOMPLETE"},
		{"missing_executor_evidence", func(e *AdmissionEvidence) { e.Executor = nil }, ConditionUnresolved, "EXECUTOR_IDENTITY_EVIDENCE_ABSENT"},
		{"owner_revoked", func(e *AdmissionEvidence) { e.OwnerRevoked = true }, ConditionUnsatisfied, "OWNER_REVOKED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evidence := validEvidence(ServiceGitHub)
			tc.mutate(evidence)
			decision := EvaluatePublicationAdmission(root, evidence)
			if decision.Status == AdmissionStatusSatisfied || decision.PublicationAuthorized {
				t.Fatalf("inapplicable authority admitted: %+v", decision)
			}
			var got Condition
			if tc.name == "owner_revoked" {
				got = condition(decision, ConditionOwnerApproval)
			} else {
				got = condition(decision, ConditionExecutorAuthority)
			}
			if got.Status != tc.status || !strings.Contains(got.Detail, tc.want) {
				t.Fatalf("condition = %+v, want status %s containing %q", got, tc.status, tc.want)
			}
		})
	}
}

func TestAdmissionEvaluationRejectsRL1AsProductionSource(t *testing.T) {
	root := evaluationFixture(t)
	evidence := validEvidence(ServiceGitHub)
	evidence.Ref = "refs/heads/0.3.8-rl1"
	decision := EvaluatePublicationAdmission(root, evidence)
	if decision.Status == AdmissionStatusSatisfied {
		t.Fatal("evaluation branch admitted as production publication source")
	}
	c := condition(decision, ConditionExactIdentity)
	if c.Status != ConditionUnsatisfied || !strings.Contains(c.Detail, "EVALUATION_BRANCH_NOT_A_PRODUCTION_SOURCE") {
		t.Fatalf("evaluation branch condition = %+v", c)
	}
}

func TestAdmissionEvaluationRejectsIdentityAndEvidenceMismatch(t *testing.T) {
	root := evaluationFixture(t)
	cases := []struct {
		name      string
		condition string
		mutate    func(*AdmissionEvidence)
		want      string
	}{
		{"source_mismatch", ConditionExactIdentity, func(e *AdmissionEvidence) { e.MainSHA = strings.Repeat("c", 40) }, "SOURCE_IDENTITY_MISMATCH"},
		{"version_mismatch", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Version = "0.3.9" }, "RELEASE_TYPE_OR_VERSION_MISMATCH"},
		{"release_type_mismatch", ConditionExactIdentity, func(e *AdmissionEvidence) { e.ReleaseType = "ENGINE_ONLY" }, "RELEASE_TYPE_OR_VERSION_MISMATCH"},
		{"automatic_trigger_event", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Event = "push" }, "RELEASE_TARGET_MISMATCH"},
		{"github_not_zip", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Artifact.FileName = "ptsip-0.3.8.tar.gz" }, "GITHUB_ARTIFACT_NOT_NATIVE_ZIP"},
		{"pypi_not_wheel", ConditionExactIdentity, func(e *AdmissionEvidence) {
			e.Service = ServicePyPI
			e.Artifact.Service = ServicePyPI
			e.Artifact.FileName = "ptsip-0.3.8.tar.gz"
			for i := range e.Verification {
				e.Verification[i].Service = ServicePyPI
			}
		}, "PYPI_ARTIFACT_NOT_APPROVED_WHEEL"},
		{"artifact_digest_format", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Artifact.SHA256 = "not-a-digest" }, "ARTIFACT_IDENTITY_INCOMPLETE"},
		{"artifact_zero_size", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Artifact.SizeBytes = 0 }, "ARTIFACT_IDENTITY_INCOMPLETE"},
		{"artifact_source_mismatch", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Artifact.SourceSHA = strings.Repeat("d", 40) }, "ARTIFACT_SOURCE_OR_VERSION_MISMATCH"},
		{"published_stage_claim", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Artifact.Stage = "PUBLISHED" }, "UNPUBLISHED_ARTIFACT_REQUIRED"},
		{"missing_artifact", ConditionExactIdentity, func(e *AdmissionEvidence) { e.Artifact = nil }, "ARTIFACT_IDENTITY_ABSENT"},
		{"missing_evidence", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification = nil }, "MANDATORY_OBLIGATION_MISSING"},
		{"missing_install_obligation", ConditionMandatoryEvidence, func(e *AdmissionEvidence) {
			e.Verification = e.Verification[1:]
		}, "MANDATORY_OBLIGATION_MISSING"},
		{"workflow_artifact_listing_only", ConditionMandatoryEvidence, func(e *AdmissionEvidence) {
			e.Verification[0].Origin = "WORKFLOW_ARTIFACT_LISTING"
		}, "INSUFFICIENT_PRODUCING_JOB_PROVENANCE"},
		{"verification_failed", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification[0].Result = "FAIL" }, "MANDATORY_VERIFICATION_NOT_PASSED"},
		{"evidence_other_source", ConditionMandatoryEvidence, func(e *AdmissionEvidence) {
			e.Verification[0].SourceSHA = strings.Repeat("e", 40)
		}, "EVIDENCE_INAPPLICABLE"},
		{"evidence_other_artifact", ConditionMandatoryEvidence, func(e *AdmissionEvidence) {
			e.Verification[0].ArtifactSHA256 = strings.Repeat("f", 64)
		}, "EVIDENCE_INAPPLICABLE"},
		{"different_evidence_platform", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification[0].Platform = "linux-x64" }, "EVIDENCE_PLATFORM_MISMATCH"},
		{"missing_producing_job", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification[0].ProducingJob = "" }, "PRODUCING_JOB_PROVENANCE_INCOMPLETE"},
		{"missing_run_attempt", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification[0].WorkflowRunAttempt = 0 }, "PRODUCING_JOB_PROVENANCE_INCOMPLETE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evidence := validEvidence(ServiceGitHub)
			tc.mutate(evidence)
			decision := EvaluatePublicationAdmission(root, evidence)
			if decision.Status == AdmissionStatusSatisfied || decision.PublicationAuthorized {
				t.Fatalf("invalid candidate admitted: %+v", decision)
			}
			c := condition(decision, tc.condition)
			if c.Status != ConditionUnsatisfied || !strings.Contains(c.Detail, tc.want) {
				t.Fatalf("condition = %+v, want UNSATISFIED containing %q", c, tc.want)
			}
		})
	}
}

func TestOfficialRepositoryPlanAlignmentSatisfiedButAdmissionBlockedWithoutEvidence(t *testing.T) {
	root := testrepo.Root(t)
	// The identity binding registry withdrawn by the effective policy must not
	// exist in the production repository.
	if _, err := os.Stat(filepath.Join(root, ".ptsip/engine/developer/Distribution/release/verification/admission/identity-bindings.json")); !os.IsNotExist(err) {
		t.Fatalf("withdrawn identity binding registry unexpectedly present: %v", err)
	}
	decision := EvaluatePublicationAdmission(root, nil)
	if decision.Status == AdmissionStatusSatisfied || decision.PublicationAuthorized {
		t.Fatalf("official repository admitted publication: %+v", decision)
	}
	plan := condition(decision, ConditionPlanContractAligned)
	if plan.Status != ConditionSatisfied {
		t.Fatalf("aligned official plan condition = %+v", plan)
	}
	for _, name := range []string{ConditionOwnerApproval, ConditionExecutorAuthority, ConditionExactIdentity, ConditionMandatoryEvidence} {
		if c := condition(decision, name); c.Status != ConditionUnresolved {
			t.Fatalf("%s without runtime evidence = %+v", name, c)
		}
	}
	if decision.ExecutorIdentityRecording != ExecutorIdentityRecording || decision.DeclarationGrantsAuthority {
		t.Fatalf("executor identity recording = %s declaration_grants_authority=%v", decision.ExecutorIdentityRecording, decision.DeclarationGrantsAuthority)
	}
	if decision.EffectivePlanState != "HOLD" || decision.AutomaticPublication != "SUSPENDED" {
		t.Fatalf("official plan hold/suspension lost: %+v", decision)
	}
	if err := RequirePublication(root); err == nil || !strings.Contains(err.Error(), "RELEASE_PUBLICATION_BLOCKED") || !strings.Contains(err.Error(), "G04 plan=HOLD") {
		t.Fatalf("official repository publication gate: %v", err)
	}
}

func TestAdmissionCoverageCoordinatesAreNeverVerificationClaims(t *testing.T) {
	root := evaluationFixture(t)
	evidence := validEvidence(ServiceGitHub)
	evidence.TargetCoverage = []TargetVerificationCoordinate{
		{Platform: "windows-amd64", WorkflowRunID: 1, WorkflowRunAttempt: 1},
		{Platform: "linux-amd64", WorkflowRunID: 1, WorkflowRunAttempt: 1},
		{Platform: "linux-arm64", WorkflowRunID: 2, WorkflowRunAttempt: 1},
	}
	d := EvaluatePublicationAdmission(root, evidence)
	c := condition(d, ConditionMandatoryEvidence)
	if c.Status != ConditionUnresolved || !strings.Contains(c.Detail, "TARGET_COVERAGE_RUNTIME_OBSERVATION_REQUIRED") ||
		d.Status != AdmissionStatusBlocked || d.PublicationAuthorized {
		t.Fatalf("caller coordinates incorrectly established verification: %+v", d)
	}
	// A forged, incomplete, or unsupported coordinate set remains blocked.
	for _, tc := range []struct {
		name   string
		mutate func(*AdmissionEvidence)
	}{
		{"duplicate", func(e *AdmissionEvidence) { e.TargetCoverage[2].Platform = "linux-amd64" }},
		{"absent", func(e *AdmissionEvidence) { e.TargetCoverage = e.TargetCoverage[:2] }},
		{"unregistered", func(e *AdmissionEvidence) { e.TargetCoverage[2].Platform = "windows-arm64" }},
		{"invalid_run", func(e *AdmissionEvidence) { e.TargetCoverage[2].WorkflowRunID = 0 }},
		{"invalid_attempt", func(e *AdmissionEvidence) { e.TargetCoverage[2].WorkflowRunAttempt = 0 }},
		{"unrecognized_candidate", func(e *AdmissionEvidence) { e.Artifact.Platform = "other" }},
		{"missing_g06", func(e *AdmissionEvidence) { e.Verification = e.Verification[:3] }},
		{"failed_install", func(e *AdmissionEvidence) { e.Verification[1].Result = "FAIL" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := validEvidence(ServiceGitHub)
			e.TargetCoverage = append([]TargetVerificationCoordinate(nil), evidence.TargetCoverage...)
			tc.mutate(e)
			d := EvaluatePublicationAdmission(root, e)
			c := condition(d, ConditionMandatoryEvidence)
			if c.Status != ConditionUnsatisfied || d.PublicationAuthorized {
				t.Fatalf("invalid coverage accepted: %+v", d)
			}
		})
	}
}

func TestMAN038ManualReviewNeverPromotesCallerAuthority(t *testing.T) {
	root := evaluationFixture(t)
	for _, service := range []string{ServiceGitHub, ServicePyPI} {
		t.Run(service, func(t *testing.T) {
			e := validEvidence(service)
			e.Executor.Role = "PROJECT_OWNER"
			d := EvaluateManualPublicationReview(root, e)
			if d.ReviewRoute != "OWNER_DIRECT_MANUAL_INDEPENDENT_REVIEW" || d.Status != AdmissionStatusBlocked || d.PublicationAuthorized || d.DeclarationGrantsAuthority || len(d.Conditions) != 5 {
				t.Fatalf("manual report falsely authorizing: %+v", d)
			}
			for _, n := range []string{ConditionOwnerApproval, ConditionExecutorAuthority, ConditionExactIdentity, ConditionMandatoryEvidence} {
				if c := condition(d, n); c.Status != ConditionUnresolved {
					t.Fatalf("caller report promoted: %+v", c)
				}
			}
			if condition(d, ConditionPlanContractAligned).Status != ConditionSatisfied {
				t.Fatalf("plan alignment not established: %+v", d)
			}
			e.Executor.Role = "AGENT_1"
			if c := condition(EvaluateManualPublicationReview(root, e), ConditionExecutorAuthority); c.Status != ConditionUnsatisfied {
				t.Fatalf("delegated personal publication accepted: %+v", c)
			}
			e.Executor.Role = "PROJECT_OWNER"
			e.OwnerRevoked = true
			if c := condition(EvaluateManualPublicationReview(root, e), ConditionOwnerApproval); c.Status != ConditionUnsatisfied {
				t.Fatalf("revocation ignored: %+v", c)
			}
			e.OwnerRevoked = false
			e.Executor.Completed = true
			if c := condition(EvaluateManualPublicationReview(root, e), ConditionExecutorAuthority); c.Status != ConditionUnsatisfied {
				t.Fatalf("completed authority reused: %+v", c)
			}
			e.Executor.Completed = false
			e.MainSHA = strings.Repeat("e", 40)
			if c := condition(EvaluateManualPublicationReview(root, e), ConditionExactIdentity); c.Status != ConditionUnsatisfied {
				t.Fatalf("source mismatch accepted: %+v", c)
			}
			e.MainSHA = e.SourceSHA
			e.Verification = nil
			if c := condition(EvaluateManualPublicationReview(root, e), ConditionMandatoryEvidence); c.Status != ConditionUnsatisfied {
				t.Fatalf("missing mandatory evidence accepted: %+v", c)
			}
		})
	}
}
func TestMAN038ManualRoutePolicyAndPlanDriftFailsClosed(t *testing.T) {
	for _, tc := range []struct{ from, to string }{
		{"PROJECT_OWNER_ONLY_FOR_ACTUAL_DIRECT_MANUAL_PUBLICATION", "PROJECT_OWNER_OR_AGENT_1"},
		{"96eafd29cdd06fa72a08566b96ee8d075029f6e9", "0000000000000000000000000000000000000000"},
		{`"programmatic_publication": {"existing_contract": "PRESERVED", "execution": "HOLD"}`, `"programmatic_publication": {"existing_contract": "PRESERVED", "execution": "ALLOW"}`},
	} {
		root := evaluationFixture(t)
		path := filepath.Join(root, evalPlanPath)
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		changed := strings.Replace(string(raw), tc.from, tc.to, 1)
		if changed == string(raw) {
			t.Fatalf("fixture target missing %q", tc.from)
		}
		if err = os.WriteFile(path, []byte(changed), 0600); err != nil {
			t.Fatal(err)
		}
		d := EvaluateManualPublicationReview(root, nil)
		if condition(d, ConditionPlanContractAligned).Status != ConditionUnsatisfied || d.PublicationAuthorized {
			t.Fatalf("route drift admitted: %+v", d)
		}
	}
}
