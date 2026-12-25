package boundary_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

const (
	evalPolicyPath = "developer/policy/ARCH/MPD-ARCH-5000.yaml"
	evalPlanPath   = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
	// Local test fixture values only; none of these exist in the effective repository.
	evalSourceSHA     = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	evalArtifactSHA   = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	evalOwnerSubject  = "github-user-id:1001"
	evalAgentSubject  = "github-oidc:repository:Kinirin/PTSIP:ref:refs/heads/main:job_workflow_ref:Kinirin/PTSIP/.github/workflows/tooling-release.yml@refs/heads/main"
	evalDelegationRef = "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220#execution_delegation"
)

func evalNow() time.Time { return time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC) }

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

// alignFixturePlan applies the Option B plan projection to an isolated test
// fixture copy only. The official plan is never modified by this evaluation.
func alignFixturePlan(t *testing.T, root string) {
	t.Helper()
	path := filepath.Join(root, evalPlanPath)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	plan := string(raw)
	aligned := strings.Replace(plan, `executor: "AGENT_1"`, `executor: "PROJECT_OWNER_OR_AGENT_1"`, 1)
	aligned = strings.Replace(aligned, `policy_revision: "d88453daf5f686d9e6e80cc5303b526ab4394224"`, `policy_revision: "284463559e294c12407d22620b9693f5480c335c"`, 1)
	if aligned == plan || !strings.Contains(aligned, `executor: "PROJECT_OWNER_OR_AGENT_1"`) {
		t.Fatal("fixture plan Option B alignment replacement absent")
	}
	if err := os.WriteFile(path, []byte(aligned), 0644); err != nil {
		t.Fatal(err)
	}
}

func writeEvalRegistry(t *testing.T, root string) {
	t.Helper()
	registry := `{
  "schema_version": "ptsip-release-executor-identity-bindings/v1",
  "decision_ref": "` + evalDelegationRef + `",
  "repository": "Kinirin/PTSIP",
  "release_type": "PTSIP_PACKAGE",
  "version": "0.3.8",
  "workflow_path": ".github/workflows/tooling-release.yml",
  "workflow_ref": "refs/heads/main",
  "event": "workflow_dispatch",
  "bindings": [
    {"role": "PROJECT_OWNER", "authenticated_subject": "` + evalOwnerSubject + `"},
    {"role": "AGENT_1", "authenticated_subject": "` + evalAgentSubject + `"}
  ]
}`
	path := filepath.Join(root, IdentityBindingRegistryPath)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(registry), 0644); err != nil {
		t.Fatal(err)
	}
}

// evaluationFixture builds an isolated, non-production root with the effective
// policy and an Option B aligned fixture plan. withRegistry controls whether the
// non-normative identity binding fixture is present.
func evaluationFixture(t *testing.T, withRegistry bool) string {
	t.Helper()
	root := fixture(t)
	copyEvalFile(t, root, evalPolicyPath)
	copyEvalFile(t, root, evalPlanPath)
	alignFixturePlan(t, root)
	if withRegistry {
		writeEvalRegistry(t, root)
	}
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
			ProducingJob: "github-admission", AuthenticatedSubject: evalAgentSubject, ActorLogin: "Kinirin",
			DelegationRef: evalDelegationRef, IssuedAt: "2026-12-25T00:00:00Z", ExpiresAt: "2026-12-26T00:00:00Z",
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
			root := evaluationFixture(t, true)
			decision := EvaluatePublicationAdmissionAt(root, validEvidence(service), evalNow())
			if decision.Status != AdmissionStatusSatisfied {
				t.Fatalf("fixture evaluation blocked: %+v", decision.Unsatisfied)
			}
			if decision.PublicationAuthorized {
				t.Fatal("evaluation must never authorize publication")
			}
			if decision.EffectivePlanState != "HOLD" || decision.AutomaticPublication != "SUSPENDED" {
				t.Fatalf("plan hold/suspension lost: %+v", decision)
			}
			if decision.NormativeIdentityBinding != "REGISTERED_IDENTITY_BINDING_PRESENT" {
				t.Fatalf("fixture identity binding not observed: %s", decision.NormativeIdentityBinding)
			}
		})
	}
}

func TestTrustedOwnerAndAgent1AuthorityEvaluation(t *testing.T) {
	root := evaluationFixture(t, true)
	agent := validEvidence(ServiceGitHub)
	if d := EvaluatePublicationAdmissionAt(root, agent, evalNow()); d.Status != AdmissionStatusSatisfied {
		t.Fatalf("trusted Agent 1 fixture rejected: %+v", d.Unsatisfied)
	}
	owner := validEvidence(ServiceGitHub)
	owner.Executor.Role = "PROJECT_OWNER"
	owner.Executor.AuthenticatedSubject = evalOwnerSubject
	d := EvaluatePublicationAdmissionAt(root, owner, evalNow())
	if d.Status != AdmissionStatusSatisfied {
		t.Fatalf("trusted Owner fixture rejected: %+v", d.Unsatisfied)
	}
	if c := condition(d, ConditionExecutorAuthority); !strings.Contains(c.Detail, "PROJECT_OWNER") {
		t.Fatalf("owner role not reflected in condition detail: %+v", c)
	}
}

func TestAdmissionEvaluationRejectsInapplicableAuthority(t *testing.T) {
	root := evaluationFixture(t, true)
	cases := []struct {
		name   string
		mutate func(*AdmissionEvidence)
		status string
		want   string
	}{
		{"revoked", func(e *AdmissionEvidence) { e.Executor.Revoked = true }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_INACTIVE"},
		{"completed", func(e *AdmissionEvidence) { e.Executor.Completed = true }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_INACTIVE"},
		{"redelegated", func(e *AdmissionEvidence) { e.Executor.Redelegated = true }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_INACTIVE"},
		{"expired", func(e *AdmissionEvidence) { e.Executor.ExpiresAt = "2026-12-25T11:59:59Z" }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_EXPIRED"},
		{"not_yet_effective", func(e *AdmissionEvidence) { e.Executor.IssuedAt = "2026-12-25T12:00:01Z" }, ConditionUnsatisfied, "EXECUTOR_AUTHORITY_NOT_YET_EFFECTIVE"},
		{"unauthorized_role", func(e *AdmissionEvidence) { e.Executor.Role = "AGENT_2" }, ConditionUnsatisfied, "EXECUTOR_ROLE_UNAUTHORIZED"},
		{"unbound_subject", func(e *AdmissionEvidence) {
			e.Executor.AuthenticatedSubject = "github-oidc:repository:Kinirin/PTSIP:ref:refs/heads/main:workflow:other"
		}, ConditionUnsatisfied, "EXECUTOR_SUBJECT_NOT_BOUND"},
		{"unanchored_actor_label", func(e *AdmissionEvidence) { e.Executor.AuthenticatedSubject = "Kinirin" }, ConditionUnsatisfied, "EXECUTOR_SUBJECT_UNANCHORED"},
		{"wrong_role_subject_pairing", func(e *AdmissionEvidence) {
			e.Executor.Role = "PROJECT_OWNER"
			e.Executor.AuthenticatedSubject = evalAgentSubject
		}, ConditionUnsatisfied, "EXECUTOR_SUBJECT_NOT_BOUND"},
		{"wrong_delegation_ref", func(e *AdmissionEvidence) { e.Executor.DelegationRef = "other" }, ConditionUnsatisfied, "EXECUTOR_DELEGATION_REF_MISMATCH"},
		{"wrong_workflow_ref", func(e *AdmissionEvidence) { e.Executor.WorkflowRef = "refs/heads/0.3.8-rl1" }, ConditionUnsatisfied, "EXECUTOR_SCOPE_MISMATCH"},
		{"automatic_event", func(e *AdmissionEvidence) { e.Executor.Event = "push" }, ConditionUnsatisfied, "EXECUTOR_SCOPE_MISMATCH"},
		{"missing_run_provenance", func(e *AdmissionEvidence) { e.Executor.RunID = 0 }, ConditionUnsatisfied, "EXECUTOR_RUNTIME_PROVENANCE_INCOMPLETE"},
		{"missing_executor_evidence", func(e *AdmissionEvidence) { e.Executor = nil }, ConditionUnresolved, "EXECUTOR_IDENTITY_EVIDENCE_ABSENT"},
		{"owner_revoked", func(e *AdmissionEvidence) { e.OwnerRevoked = true }, ConditionUnsatisfied, "OWNER_REVOKED"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evidence := validEvidence(ServiceGitHub)
			tc.mutate(evidence)
			decision := EvaluatePublicationAdmissionAt(root, evidence, evalNow())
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
	root := evaluationFixture(t, true)
	evidence := validEvidence(ServiceGitHub)
	evidence.Ref = "refs/heads/0.3.8-rl1"
	decision := EvaluatePublicationAdmissionAt(root, evidence, evalNow())
	if decision.Status == AdmissionStatusSatisfied {
		t.Fatal("evaluation branch admitted as production publication source")
	}
	c := condition(decision, ConditionExactIdentity)
	if c.Status != ConditionUnsatisfied || !strings.Contains(c.Detail, "EVALUATION_BRANCH_NOT_A_PRODUCTION_SOURCE") {
		t.Fatalf("evaluation branch condition = %+v", c)
	}
}

func TestAdmissionEvaluationRejectsIdentityAndEvidenceMismatch(t *testing.T) {
	root := evaluationFixture(t, true)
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
		{"missing_producing_job", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification[0].ProducingJob = "" }, "PRODUCING_JOB_PROVENANCE_INCOMPLETE"},
		{"missing_run_attempt", ConditionMandatoryEvidence, func(e *AdmissionEvidence) { e.Verification[0].WorkflowRunAttempt = 0 }, "PRODUCING_JOB_PROVENANCE_INCOMPLETE"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			evidence := validEvidence(ServiceGitHub)
			tc.mutate(evidence)
			decision := EvaluatePublicationAdmissionAt(root, evidence, evalNow())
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

func TestMissingNormativeIdentityBindingIsUnresolvedAndBlocks(t *testing.T) {
	// Fixture with aligned plan/contract but without the non-normative identity
	// binding registry: the technical evaluation still blocks on the exact
	// missing normative condition.
	root := evaluationFixture(t, false)
	decision := EvaluatePublicationAdmissionAt(root, validEvidence(ServiceGitHub), evalNow())
	if decision.Status == AdmissionStatusSatisfied || decision.PublicationAuthorized {
		t.Fatalf("evaluation without registered binding admitted: %+v", decision)
	}
	c := condition(decision, ConditionExecutorAuthority)
	if c.Status != ConditionUnresolved || !strings.Contains(c.Detail, "AUTHENTICATED_EXECUTOR_BINDING_UNRESOLVED") {
		t.Fatalf("executor condition = %+v", c)
	}
	if decision.NormativeIdentityBinding != "UNRESOLVED_NO_NORMATIVE_IDENTITY_MAPPING" {
		t.Fatalf("normative binding = %s", decision.NormativeIdentityBinding)
	}
}

func TestOfficialRepositoryPlanAlignmentPendingBlocksAdmission(t *testing.T) {
	root := testrepo.Root(t)
	// The official repository carries no identity binding registry and its
	// official plan still records the previous Agent-1-only scope.
	if _, err := os.Stat(filepath.Join(root, IdentityBindingRegistryPath)); !os.IsNotExist(err) {
		t.Fatalf("production repository unexpectedly carries an identity binding registry: %v", err)
	}
	decision := EvaluatePublicationAdmission(root, nil)
	if decision.Status == AdmissionStatusSatisfied || decision.PublicationAuthorized {
		t.Fatalf("official repository admitted publication: %+v", decision)
	}
	plan := condition(decision, ConditionPlanContractAligned)
	if plan.Status != ConditionUnsatisfied || !strings.Contains(plan.Detail, "GOVERNING_PLAN_NOT_ALIGNED") {
		t.Fatalf("plan alignment condition = %+v", plan)
	}
	if decision.NormativeIdentityBinding != "UNRESOLVED_NO_NORMATIVE_IDENTITY_MAPPING" {
		t.Fatalf("normative binding = %s", decision.NormativeIdentityBinding)
	}
	if decision.EffectivePlanState != "HOLD" || decision.AutomaticPublication != "SUSPENDED" {
		t.Fatalf("official plan hold/suspension lost: %+v", decision)
	}
	if err := RequirePublication(root); err == nil || !strings.Contains(err.Error(), "RELEASE_PUBLICATION_BLOCKED") || !strings.Contains(err.Error(), "manual plan differs from approved scope") {
		t.Fatalf("official repository publication gate: %v", err)
	}
}
