package boundary

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	authoring "github.com/Kinirin/PTSIP/.ptsip/engine/developer/internal/contract_authoring"
)

// The five required conditions are the exact effective SRC-0009 admission
// conditions projected in admission.json. Evaluation reports each condition
// separately and never grants publication: publication_authorized stays false
// while the governing plan records G04 HOLD and while the authenticated
// executor binding has no normative identity mapping.
const (
	ConditionOwnerApproval       = "VALID_EXPLICIT_OWNER_RELEASE_APPROVAL"
	ConditionExecutorAuthority   = "VALID_RELEASE_SPECIFIC_EXECUTOR_AUTHORITY"
	ConditionPlanContractAligned = "GOVERNING_PLAN_AND_EFFECTIVE_ADMISSION_CONTRACT_ALIGNED"
	ConditionExactIdentity       = "EXACT_RELEASE_TARGET_SOURCE_AND_ARTIFACT_IDENTITY"
	ConditionMandatoryEvidence   = "ALL_APPLICABLE_MANDATORY_VERIFICATION_AND_EVIDENCE_SATISFIED"

	ConditionSatisfied   = "SATISFIED"
	ConditionUnsatisfied = "UNSATISFIED"
	ConditionUnresolved  = "UNRESOLVED"

	AdmissionStatusSatisfied = "ADMISSION_CONDITIONS_SATISFIED"
	AdmissionStatusBlocked   = "ADMISSION_BLOCKED"

	// Proposed, non-normative technical projection of a release-scoped
	// authenticated identity binding registry. The effective repository has no
	// registered definition at this revision; its absence is the exact missing
	// normative condition reported as AUTHENTICATED_EXECUTOR_BINDING_UNRESOLVED.
	// This evaluation does not create this file in the repository.
	IdentityBindingRegistryPath = ".ptsip/engine/developer/Distribution/release/verification/admission/identity-bindings.json"

	ServiceGitHub = "GITHUB_NATIVE_ZIP"
	ServicePyPI   = "PYPI_WHEEL"

	ObligationBuild          = "G02_NATIVE_BUILD_VERIFICATION"
	ObligationInstall        = "G02_ISOLATED_INSTALL_VERIFICATION"
	ObligationTargetCoverage = "G02_TARGET_COVERAGE_ACCOUNTING"
	ObligationG06            = "G06_ARTIFACT_PROVENANCE"

	// Evidence produced by a workflow-level artifact listing alone is never
	// producing-job provenance.
	EvidenceOriginProducingJob = "PRODUCING_JOB"
)

const delegationRefExpected = policyDecisionRef + "#execution_delegation"

type Condition struct {
	Condition string `json:"condition"`
	Status    string `json:"status"`
	Detail    string `json:"detail"`
}

// ExecutorIdentityEvidence is the runtime identity evidence presented for a
// release-scoped role. ActorLogin is a display label only; authority requires
// an anchored AuthenticatedSubject bound by a registered identity binding.
type ExecutorIdentityEvidence struct {
	Role                 string `json:"role"`
	Repository           string `json:"repository"`
	WorkflowPath         string `json:"workflow_path"`
	WorkflowRef          string `json:"workflow_ref"`
	Event                string `json:"event"`
	RunID                int64  `json:"run_id"`
	RunAttempt           int64  `json:"run_attempt"`
	ProducingJob         string `json:"producing_job"`
	AuthenticatedSubject string `json:"authenticated_subject"`
	ActorLogin           string `json:"actor_login"`
	DelegationRef        string `json:"delegation_ref"`
	IssuedAt             string `json:"issued_at"`
	ExpiresAt            string `json:"expires_at"`
	Revoked              bool   `json:"revoked"`
	Completed            bool   `json:"completed"`
	Redelegated          bool   `json:"redelegated"`
}

type ArtifactIdentity struct {
	Service      string `json:"service"`
	FileName     string `json:"file_name"`
	SizeBytes    int64  `json:"size_bytes"`
	SHA256       string `json:"sha256"`
	SourceSHA    string `json:"source_sha"`
	Version      string `json:"version"`
	Platform     string `json:"platform"`
	Architecture string `json:"architecture"`
	// Stage distinguishes generated, staged and verified artifacts. A dry-run
	// evaluation can never present an artifact as published.
	Stage string `json:"stage"`
}

// VerificationEvidence binds one mandatory verification obligation to the
// producing workflow run, job, attempt, platform, artifact and digest.
type VerificationEvidence struct {
	Obligation         string `json:"obligation"`
	Service            string `json:"service"`
	Platform           string `json:"platform"`
	SourceSHA          string `json:"source_sha"`
	ArtifactSHA256     string `json:"artifact_sha256"`
	WorkflowRunID      int64  `json:"workflow_run_id"`
	WorkflowRunAttempt int64  `json:"workflow_run_attempt"`
	ProducingJob       string `json:"producing_job"`
	Result             string `json:"result"`
	Origin             string `json:"origin"`
}

// AdmissionEvidence is supplied by the caller/evaluator and describes the
// release candidate being evaluated. Missing sections never become success:
// each absence is reported as an unsatisfied or unresolved condition.
type AdmissionEvidence struct {
	SchemaVersion string                    `json:"schema_version"`
	Repository    string                    `json:"repository"`
	Ref           string                    `json:"ref"`
	Event         string                    `json:"event"`
	SourceSHA     string                    `json:"source_sha"`
	HeadSHA       string                    `json:"head_sha"`
	MainSHA       string                    `json:"main_sha"`
	ReleaseType   string                    `json:"release_type"`
	Version       string                    `json:"version"`
	Destination   string                    `json:"destination"`
	Service       string                    `json:"service"`
	OwnerRevoked  bool                      `json:"owner_revoked"`
	Executor      *ExecutorIdentityEvidence `json:"executor"`
	Artifact      *ArtifactIdentity         `json:"artifact"`
	Verification  []VerificationEvidence    `json:"verification"`
}

type identityBinding struct {
	Role                 string `json:"role"`
	AuthenticatedSubject string `json:"authenticated_subject"`
}

type identityBindingRegistry struct {
	SchemaVersion string            `json:"schema_version"`
	DecisionRef   string            `json:"decision_ref"`
	Repository    string            `json:"repository"`
	ReleaseType   string            `json:"release_type"`
	Version       string            `json:"version"`
	WorkflowPath  string            `json:"workflow_path"`
	WorkflowRef   string            `json:"workflow_ref"`
	Event         string            `json:"event"`
	Bindings      []identityBinding `json:"bindings"`
}

// AdmissionDecision is the condition-by-condition evaluation result. It never
// sets publication_authorized: publication remains HOLD and this evaluator does
// not authorize it.
type AdmissionDecision struct {
	SchemaVersion            string      `json:"schema_version"`
	Status                   string      `json:"status"`
	PublicationAuthorized    bool        `json:"publication_authorized"`
	EffectivePlanState       string      `json:"effective_plan_state"`
	AutomaticPublication     string      `json:"automatic_publication"`
	NormativeIdentityBinding string      `json:"normative_identity_binding"`
	Conditions               []Condition `json:"conditions"`
	Unsatisfied              []string    `json:"unsatisfied_conditions"`
}

var sha256Pattern = regexp.MustCompile("^[0-9a-f]{64}$")
var sha1Pattern = regexp.MustCompile("^[0-9a-f]{40}$")

const (
	subjectAnchorOIDC   = "github-oidc:"
	subjectAnchorUserID = "github-user-id:"
)

func loadIdentityBindings(root string) (identityBindingRegistry, error) {
	var registry identityBindingRegistry
	path, err := authoring.LocalFile(root, IdentityBindingRegistryPath)
	if err != nil {
		return registry, fmt.Errorf("IDENTITY_BINDING_REGISTRY_ABSENT: %s", IdentityBindingRegistryPath)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return registry, fmt.Errorf("IDENTITY_BINDING_REGISTRY_UNREADABLE: %s", IdentityBindingRegistryPath)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&registry); err != nil {
		return registry, fmt.Errorf("IDENTITY_BINDING_REGISTRY_INVALID: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return registry, fmt.Errorf("IDENTITY_BINDING_REGISTRY_TRAILING_JSON")
	}
	if registry.SchemaVersion != "ptsip-release-executor-identity-bindings/v1" ||
		registry.DecisionRef != delegationRefExpected ||
		registry.Repository != policyRepository ||
		registry.ReleaseType != policyReleaseType ||
		registry.Version != policyVersion ||
		registry.WorkflowPath != policyWorkflow ||
		registry.WorkflowRef != "refs/heads/"+policyBranch ||
		registry.Event != policyTrigger ||
		len(registry.Bindings) == 0 {
		return registry, fmt.Errorf("IDENTITY_BINDING_REGISTRY_SCOPE_INVALID")
	}
	for _, binding := range registry.Bindings {
		if (binding.Role != policyExecutorOwner && binding.Role != policyExecutorAgent) || !hasTrustedSubjectAnchor(binding.AuthenticatedSubject) {
			return registry, fmt.Errorf("IDENTITY_BINDING_REGISTRY_BINDING_INVALID")
		}
	}
	return registry, nil
}

func hasTrustedSubjectAnchor(subject string) bool {
	return strings.HasPrefix(subject, subjectAnchorOIDC) && len(subject) > len(subjectAnchorOIDC) ||
		strings.HasPrefix(subject, subjectAnchorUserID) && len(subject) > len(subjectAnchorUserID)
}

func evaluateOwnerApproval(root string, ev *AdmissionEvidence) Condition {
	fail := func(detail string) Condition {
		return Condition{ConditionOwnerApproval, ConditionUnsatisfied, detail}
	}
	if err := CheckAdmissionContract(root); err != nil {
		return fail("ADMISSION_CONTRACT_INVALID: " + err.Error())
	}
	if err := checkPolicy(root); err != nil {
		return fail(err.Error())
	}
	m, err := readPlan(root)
	if err != nil {
		return fail("GOVERNING_PLAN_INVALID: " + err.Error())
	}
	if err := checkImplementationApproval(m); err != nil {
		return fail(err.Error())
	}
	if ev != nil && ev.OwnerRevoked {
		return fail("OWNER_REVOKED: explicit Owner revocation recorded")
	}
	return Condition{ConditionOwnerApproval, ConditionSatisfied,
		"effective SRC-0009 policy digest, Option B admission projection and recorded implementation approval match"}
}

func evaluateExecutorAuthority(root string, ev *AdmissionEvidence, now time.Time) Condition {
	fail := func(detail string) Condition {
		return Condition{ConditionExecutorAuthority, ConditionUnsatisfied, detail}
	}
	if ev == nil || ev.Executor == nil {
		return Condition{ConditionExecutorAuthority, ConditionUnresolved,
			"EXECUTOR_IDENTITY_EVIDENCE_ABSENT: no authenticated runtime executor identity evidence supplied"}
	}
	x := ev.Executor
	if x.Role != policyExecutorOwner && x.Role != policyExecutorAgent {
		return fail(fmt.Sprintf("EXECUTOR_ROLE_UNAUTHORIZED: %q is not authorized by effective execution_delegation (authorized: PROJECT_OWNER, AGENT_1)", x.Role))
	}
	if x.Repository != policyRepository || x.WorkflowPath != policyWorkflow || x.WorkflowRef != "refs/heads/"+policyBranch || x.Event != policyTrigger {
		return fail("EXECUTOR_SCOPE_MISMATCH: repository/workflow/ref/event does not match the release-scoped delegation")
	}
	if x.DelegationRef != delegationRefExpected {
		return fail("EXECUTOR_DELEGATION_REF_MISMATCH")
	}
	if x.Revoked || x.Completed || x.Redelegated {
		return fail("EXECUTOR_AUTHORITY_INACTIVE: revoked, completed or redelegated authority cannot be used")
	}
	if x.RunID <= 0 || x.RunAttempt <= 0 || strings.TrimSpace(x.ProducingJob) == "" {
		return fail("EXECUTOR_RUNTIME_PROVENANCE_INCOMPLETE: run id, attempt and producing job required")
	}
	if !hasTrustedSubjectAnchor(x.AuthenticatedSubject) {
		return fail("EXECUTOR_SUBJECT_UNANCHORED: authenticated subject with trusted anchor required; actor login label alone is not authority")
	}
	issued, err := time.Parse(time.RFC3339, x.IssuedAt)
	if err != nil {
		return fail("EXECUTOR_ISSUED_AT_INVALID")
	}
	expires, err := time.Parse(time.RFC3339, x.ExpiresAt)
	if err != nil {
		return fail("EXECUTOR_EXPIRES_AT_INVALID")
	}
	if now.Before(issued) {
		return fail("EXECUTOR_AUTHORITY_NOT_YET_EFFECTIVE")
	}
	if !now.Before(expires) {
		return fail("EXECUTOR_AUTHORITY_EXPIRED")
	}
	registry, err := loadIdentityBindings(root)
	if err != nil {
		return Condition{ConditionExecutorAuthority, ConditionUnresolved,
			"AUTHENTICATED_EXECUTOR_BINDING_UNRESOLVED: runtime identity evidence is structurally consistent, but no normative definition maps GitHub runtime identity to PROJECT_OWNER or AGENT_1 (" + err.Error() + ")"}
	}
	for _, binding := range registry.Bindings {
		if binding.Role == x.Role && binding.AuthenticatedSubject == x.AuthenticatedSubject {
			return Condition{ConditionExecutorAuthority, ConditionSatisfied,
				fmt.Sprintf("authenticated subject bound to release-scoped role %s; run %d attempt %d job %s", x.Role, x.RunID, x.RunAttempt, x.ProducingJob)}
		}
	}
	return fail("EXECUTOR_SUBJECT_NOT_BOUND: authenticated subject is not bound to the claimed role in the registered release-scoped identity bindings")
}

func evaluatePlanContractAlignment(root string) Condition {
	fail := func(detail string) Condition {
		return Condition{ConditionPlanContractAligned, ConditionUnsatisfied, detail}
	}
	if err := CheckAdmissionContract(root); err != nil {
		return fail("ADMISSION_CONTRACT_INVALID: " + err.Error())
	}
	if err := checkPolicy(root); err != nil {
		return fail(err.Error())
	}
	m, err := readPlan(root)
	if err != nil {
		return fail("GOVERNING_PLAN_INVALID: " + err.Error())
	}
	if err := planAlignment(m); err != nil {
		return fail("GOVERNING_PLAN_NOT_ALIGNED: " + err.Error() +
			" (effective Option B requires executor PROJECT_OWNER_OR_AGENT_1 and policy_revision " + policyRevision + "; official plan alignment is retained by Agent 3)")
	}
	return Condition{ConditionPlanContractAligned, ConditionSatisfied,
		"governing plan projects Option B executor scope and the effective SRC-0009 policy revision"}
}

func evaluateExactIdentity(ev *AdmissionEvidence) Condition {
	fail := func(detail string) Condition {
		return Condition{ConditionExactIdentity, ConditionUnsatisfied, detail}
	}
	if ev == nil {
		return Condition{ConditionExactIdentity, ConditionUnresolved,
			"RELEASE_IDENTITY_EVIDENCE_ABSENT: no release target, source or artifact evidence supplied"}
	}
	if ev.Repository != policyRepository {
		return fail("REPOSITORY_MISMATCH")
	}
	if ev.Ref == "refs/heads/0.3.8-rl1" {
		return fail("EVALUATION_BRANCH_NOT_A_PRODUCTION_SOURCE: refs/heads/0.3.8-rl1 cannot be a production publication source")
	}
	if ev.Ref != "refs/heads/"+policyBranch || ev.Event != policyTrigger {
		return fail("RELEASE_TARGET_MISMATCH: refs/heads/main and workflow_dispatch required")
	}
	if ev.ReleaseType != policyReleaseType || ev.Version != policyVersion {
		return fail("RELEASE_TYPE_OR_VERSION_MISMATCH")
	}
	if ev.Service != ServiceGitHub && ev.Service != ServicePyPI {
		return fail("RELEASE_SERVICE_UNREGISTERED")
	}
	if !sha1Pattern.MatchString(ev.SourceSHA) || ev.SourceSHA != ev.HeadSHA || ev.SourceSHA != ev.MainSHA {
		return fail("SOURCE_IDENTITY_MISMATCH: exact checked-out HEAD and main revision must equal source SHA")
	}
	if ev.Artifact == nil {
		return fail("ARTIFACT_IDENTITY_ABSENT")
	}
	a := ev.Artifact
	if a.Service != ev.Service || a.SourceSHA != ev.SourceSHA || a.Version != ev.Version {
		return fail("ARTIFACT_SOURCE_OR_VERSION_MISMATCH")
	}
	if !sha256Pattern.MatchString(a.SHA256) || a.SizeBytes <= 0 || strings.TrimSpace(a.FileName) == "" || strings.TrimSpace(a.Platform) == "" || strings.TrimSpace(a.Architecture) == "" {
		return fail("ARTIFACT_IDENTITY_INCOMPLETE: file name, size, sha256, platform and architecture required")
	}
	switch ev.Service {
	case ServiceGitHub:
		if !strings.HasSuffix(a.FileName, ".zip") {
			return fail("GITHUB_ARTIFACT_NOT_NATIVE_ZIP")
		}
	case ServicePyPI:
		if !strings.HasPrefix(a.FileName, "ptsip-0.3.8-") || !strings.HasSuffix(a.FileName, ".whl") {
			return fail("PYPI_ARTIFACT_NOT_APPROVED_WHEEL")
		}
	}
	switch a.Stage {
	case "GENERATED", "STAGED", "VERIFIED":
	case "PUBLISHED":
		return fail("UNPUBLISHED_ARTIFACT_REQUIRED: admission evaluation cannot treat a published artifact as the candidate")
	default:
		return fail("ARTIFACT_STAGE_UNRECOGNIZED")
	}
	return Condition{ConditionExactIdentity, ConditionSatisfied,
		fmt.Sprintf("exact source %s, %s %s, artifact %s (%d bytes, sha256 %s, %s/%s, stage %s)",
			ev.SourceSHA, ev.Service, ev.Version, a.FileName, a.SizeBytes, a.SHA256, a.Platform, a.Architecture, a.Stage)}
}

func evaluateMandatoryEvidence(ev *AdmissionEvidence) Condition {
	fail := func(detail string) Condition {
		return Condition{ConditionMandatoryEvidence, ConditionUnsatisfied, detail}
	}
	if ev == nil || ev.Artifact == nil || ev.Service == "" {
		return Condition{ConditionMandatoryEvidence, ConditionUnresolved,
			"MANDATORY_EVIDENCE_ABSENT: no verification evidence supplied"}
	}
	required := []string{ObligationBuild, ObligationInstall, ObligationTargetCoverage, ObligationG06}
	for _, obligation := range required {
		found := false
		for _, item := range ev.Verification {
			if item.Obligation != obligation || item.Service != ev.Service {
				continue
			}
			found = true
			if item.Origin == "WORKFLOW_ARTIFACT_LISTING" {
				return fail("INSUFFICIENT_PRODUCING_JOB_PROVENANCE: workflow-level artifact listing alone is not producing-job provenance for " + obligation)
			}
			if item.Origin != EvidenceOriginProducingJob || strings.TrimSpace(item.ProducingJob) == "" || item.WorkflowRunID <= 0 || item.WorkflowRunAttempt <= 0 {
				return fail("PRODUCING_JOB_PROVENANCE_INCOMPLETE for " + obligation)
			}
			if item.Result != "PASS" {
				return fail("MANDATORY_VERIFICATION_NOT_PASSED: " + obligation + " result " + item.Result)
			}
			if item.SourceSHA != ev.SourceSHA || item.ArtifactSHA256 != ev.Artifact.SHA256 {
				return fail("EVIDENCE_INAPPLICABLE: " + obligation + " source or artifact digest differs from candidate")
			}
			if strings.TrimSpace(item.Platform) == "" {
				return fail("EVIDENCE_PLATFORM_ABSENT for " + obligation)
			}
		}
		if !found {
			return fail("MANDATORY_OBLIGATION_MISSING: " + obligation)
		}
	}
	return Condition{ConditionMandatoryEvidence, ConditionSatisfied,
		fmt.Sprintf("mandatory G02 build/install/target-coverage accounting and G06 provenance evidence bound to source and artifact digest for %s", ev.Service)}
}

// EvaluatePublicationAdmissionAt evaluates the five required conditions with
// an explicit evaluation time (deterministic for tests and evidence replay).
func EvaluatePublicationAdmissionAt(root string, ev *AdmissionEvidence, now time.Time) AdmissionDecision {
	decision := AdmissionDecision{
		SchemaVersion:            "ptsip-release-admission-decision/v1",
		Status:                   AdmissionStatusBlocked,
		PublicationAuthorized:    false,
		EffectivePlanState:       "UNRECOGNIZED",
		AutomaticPublication:     "UNRECOGNIZED",
		NormativeIdentityBinding: "UNRESOLVED_NO_NORMATIVE_IDENTITY_MAPPING",
		Conditions: []Condition{
			evaluateOwnerApproval(root, ev),
			evaluateExecutorAuthority(root, ev, now),
			evaluatePlanContractAlignment(root),
			evaluateExactIdentity(ev),
			evaluateMandatoryEvidence(ev),
		},
	}
	if m, err := readPlan(root); err == nil {
		if value, ok := m["current_dispatch_and_publication"].(string); ok {
			decision.EffectivePlanState = value
		}
		if value, ok := m["automatic_trigger"].(string); ok {
			decision.AutomaticPublication = value
		}
	}
	if _, err := loadIdentityBindings(root); err == nil {
		decision.NormativeIdentityBinding = "REGISTERED_IDENTITY_BINDING_PRESENT"
	}
	allSatisfied := true
	for _, condition := range decision.Conditions {
		if condition.Status != ConditionSatisfied {
			allSatisfied = false
			decision.Unsatisfied = append(decision.Unsatisfied, condition.Condition+": "+condition.Status+": "+condition.Detail)
		}
	}
	if allSatisfied {
		decision.Status = AdmissionStatusSatisfied
	}
	// Evaluation is never publication authorization.
	decision.PublicationAuthorized = false
	return decision
}

func EvaluatePublicationAdmission(root string, ev *AdmissionEvidence) AdmissionDecision {
	return EvaluatePublicationAdmissionAt(root, ev, time.Now().UTC())
}
