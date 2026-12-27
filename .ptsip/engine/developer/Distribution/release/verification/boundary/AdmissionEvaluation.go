package boundary

import (
	"fmt"
	"regexp"
	"strings"
)

// The five required conditions are the exact effective SRC-0009 admission
// conditions projected in admission.json. Evaluation reports each condition
// separately and never grants publication: publication_authorized stays false,
// the governing plan records G04 HOLD, and automatic publication is suspended.
//
// Executor identity recording under the effective policy (identity
// simplification, 2026-12-25) is SELF_DECLARED with reuse of existing GitHub
// execution records. The declared role is recorded evidence only: it does not
// authenticate the caller, does not establish a platform account to agent role
// binding and does not create authority. Release-specific executor authority
// (PROJECT_OWNER or AGENT_1) is still enforced.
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

	// Effective executor_identity_recording projection. A self-declared role
	// is recorded by the admission decision; it never grants authority.
	ExecutorIdentityRecording = "SELF_DECLARED_ROLE_AND_EXISTING_GITHUB_EXECUTION_RECORDS"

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

// ExecutorIdentityEvidence is the runtime executor evidence presented for a
// release-scoped role. Role is SELF_DECLARED: it is recorded, not authenticated,
// and grants no authority on its own. The GitHub execution record identity
// (repository, workflow path/ref, event, run, attempt, producing job, actor) is
// the existing platform execution evidence reused for this release.
type ExecutorIdentityEvidence struct {
	Role          string `json:"role"`
	Repository    string `json:"repository"`
	WorkflowPath  string `json:"workflow_path"`
	WorkflowRef   string `json:"workflow_ref"`
	Event         string `json:"event"`
	RunID         int64  `json:"run_id"`
	RunAttempt    int64  `json:"run_attempt"`
	ProducingJob  string `json:"producing_job"`
	ActorLogin    string `json:"actor_login"`
	DelegationRef string `json:"delegation_ref"`
	Revoked       bool   `json:"revoked"`
	Completed     bool   `json:"completed"`
	Redelegated   bool   `json:"redelegated"`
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

// TargetVerificationCoordinate selects an existing workflow run for independent
// runtime observation. A coordinate is a lookup input, not verification evidence,
// nor a caller-supplied assertion that an obligation passed.
type TargetVerificationCoordinate struct {
	Platform           string `json:"platform"`
	WorkflowRunID      int64  `json:"workflow_run_id"`
	WorkflowRunAttempt int64  `json:"workflow_run_attempt"`
}

// AdmissionEvidence is supplied by the caller/evaluator and describes the
// release candidate being evaluated. Missing sections never become success:
// each absence is reported as an unsatisfied or unresolved condition.
type AdmissionEvidence struct {
	SchemaVersion  string                         `json:"schema_version"`
	Repository     string                         `json:"repository"`
	Ref            string                         `json:"ref"`
	Event          string                         `json:"event"`
	SourceSHA      string                         `json:"source_sha"`
	HeadSHA        string                         `json:"head_sha"`
	MainSHA        string                         `json:"main_sha"`
	ReleaseType    string                         `json:"release_type"`
	Version        string                         `json:"version"`
	Destination    string                         `json:"destination"`
	Service        string                         `json:"service"`
	OwnerRevoked   bool                           `json:"owner_revoked"`
	Executor       *ExecutorIdentityEvidence      `json:"executor"`
	Artifact       *ArtifactIdentity              `json:"artifact"`
	Verification   []VerificationEvidence         `json:"verification"`
	TargetCoverage []TargetVerificationCoordinate `json:"target_coverage,omitempty"`
}

// AdmissionDecision is the condition-by-condition evaluation result. It never
// sets publication_authorized: publication remains HOLD and this evaluator does
// not authorize it.
type AdmissionDecision struct {
	ReviewRoute                string      `json:"review_route"`
	SchemaVersion              string      `json:"schema_version"`
	Status                     string      `json:"status"`
	PublicationAuthorized      bool        `json:"publication_authorized"`
	EffectivePlanState         string      `json:"effective_plan_state"`
	AutomaticPublication       string      `json:"automatic_publication"`
	ExecutorIdentityRecording  string      `json:"executor_identity_recording"`
	DeclarationGrantsAuthority bool        `json:"declaration_grants_authority"`
	Conditions                 []Condition `json:"conditions"`
	Unsatisfied                []string    `json:"unsatisfied_conditions"`
}

var sha256Pattern = regexp.MustCompile("^[0-9a-f]{64}$")
var sha1Pattern = regexp.MustCompile("^[0-9a-f]{40}$")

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
	// Policy integrity and recorded implementation approval are not current
	// independent Owner execution approval for either route.
	if ev != nil && ev.OwnerRevoked {
		return fail("OWNER_REVOKED: explicit Owner revocation recorded")
	}
	return Condition{ConditionOwnerApproval, ConditionUnresolved,
		"CURRENT_OWNER_APPROVAL_UNVERIFIED: effective policy and plan establish requirements, not current authentic execution approval; programmatic activation remains HOLD"}
}

func evaluateExecutorAuthority(ev *AdmissionEvidence) Condition {
	fail := func(detail string) Condition {
		return Condition{ConditionExecutorAuthority, ConditionUnsatisfied, detail}
	}
	if ev == nil || ev.Executor == nil {
		return Condition{ConditionExecutorAuthority, ConditionUnresolved,
			"EXECUTOR_IDENTITY_EVIDENCE_ABSENT: no self-declared executor role and existing GitHub execution record supplied"}
	}
	x := ev.Executor
	// The declared role is recorded evidence only; an unauthorized declared
	// role is still rejected against the effective authorized executor set.
	if !AuthorizedExecutor(x.Role) {
		return fail(fmt.Sprintf("EXECUTOR_ROLE_UNAUTHORIZED: declared role %q is not authorized by effective execution_delegation (authorized: PROJECT_OWNER, AGENT_1); a self-declared role grants no authority", x.Role))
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
	if x.RunID <= 0 || x.RunAttempt <= 0 || strings.TrimSpace(x.ProducingJob) == "" || strings.TrimSpace(x.ActorLogin) == "" {
		return fail("EXECUTOR_RUNTIME_PROVENANCE_INCOMPLETE: existing GitHub execution record run id, attempt, producing job and actor required")
	}
	return Condition{ConditionExecutorAuthority, ConditionSatisfied,
		fmt.Sprintf("self-declared role %s recorded (declaration grants no authority); existing GitHub execution record run %d attempt %d job %s actor %s reused as platform execution evidence; independent role authentication not required for this release",
			x.Role, x.RunID, x.RunAttempt, x.ProducingJob, x.ActorLogin)}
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
			" (effective MAN-038 requires owner-direct route and policy_revision " + manualPolicyRevision + ")")
	}
	if err := checkImplementationApproval(m); err != nil {
		return fail("IMPLEMENTATION_APPROVAL_INVALID: " + err.Error())
	}
	return Condition{ConditionPlanContractAligned, ConditionSatisfied,
		"governing plan and contract bind MAN-038 direct-manual scope and retain the separate held programmatic projection"}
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
	if len(ev.TargetCoverage) != 0 {
		// Operational coordinates are not PASS evidence. The runtime provider
		// independently resolves all three exact-service, exact-source targets.
		expected := map[string]bool{"windows-amd64": false, "linux-amd64": false, "linux-arm64": false}
		for _, coordinate := range ev.TargetCoverage {
			seen, registered := expected[coordinate.Platform]
			if !registered || seen || coordinate.WorkflowRunID <= 0 || coordinate.WorkflowRunAttempt <= 0 {
				return fail("INVALID_TARGET_COVERAGE_COORDINATE: distinct registered target and positive run/attempt required")
			}
			expected[coordinate.Platform] = true
		}
		for _, present := range expected {
			if !present {
				return fail("TARGET_COVERAGE_COORDINATES_INCOMPLETE")
			}
		}
		platform := ev.Artifact.Platform
		var candidateCoordinate string
		switch {
		case (platform == "windows-x64" || platform == "windows-amd64") && ev.Artifact.Architecture == "amd64":
			candidateCoordinate = "windows-amd64"
		case (platform == "linux-x64" || platform == "linux-amd64") && ev.Artifact.Architecture == "amd64":
			candidateCoordinate = "linux-amd64"
		case platform == "linux-arm64" && ev.Artifact.Architecture == "arm64":
			candidateCoordinate = "linux-arm64"
		}
		if candidateCoordinate == "" {
			return fail("TARGET_COVERAGE_CANDIDATE_MISMATCH")
		}
		required = []string{ObligationBuild, ObligationInstall, ObligationG06}
	}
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
			if item.Platform != ev.Artifact.Platform {
				return fail("EVIDENCE_PLATFORM_MISMATCH for " + obligation)
			}
		}
		if !found {
			return fail("MANDATORY_OBLIGATION_MISSING: " + obligation)
		}
	}
	if len(ev.TargetCoverage) != 0 {
		return Condition{ConditionMandatoryEvidence, ConditionUnresolved,
			"TARGET_COVERAGE_RUNTIME_OBSERVATION_REQUIRED: lookup coordinates and caller evidence are not operational verification"}
	}
	return Condition{ConditionMandatoryEvidence, ConditionSatisfied,
		fmt.Sprintf("mandatory G02 build/install/target-coverage accounting and G06 provenance evidence bound to source and artifact digest for %s", ev.Service)}
}

// EvaluatePublicationAdmission evaluates the five required conditions. It never
// authorizes publication: publication_authorized stays false and the declared
// executor role never grants authority.
func EvaluatePublicationAdmission(root string, ev *AdmissionEvidence) AdmissionDecision {
	decision := AdmissionDecision{
		SchemaVersion:              "ptsip-release-admission-decision/v1",
		ReviewRoute:                "HELD_PROGRAMMATIC_DIAGNOSTIC",
		Status:                     AdmissionStatusBlocked,
		PublicationAuthorized:      false,
		EffectivePlanState:         "UNRECOGNIZED",
		AutomaticPublication:       "UNRECOGNIZED",
		ExecutorIdentityRecording:  ExecutorIdentityRecording,
		DeclarationGrantsAuthority: false,
		Conditions: []Condition{
			evaluateOwnerApproval(root, ev),
			evaluateExecutorAuthority(ev),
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

// EvaluateManualPublicationReview is a non-authorizing independent-review
// worksheet. Runtime publisher records, role labels, caller reports and
// policy digests cannot authenticate a human Owner act. Independent review
// must establish actual current approval and personal execution outside
// this machine projection. It never issues a Permit or claims completion.
func EvaluateManualPublicationReview(root string, ev *AdmissionEvidence) AdmissionDecision {
	d := EvaluatePublicationAdmission(root, ev)
	d.ReviewRoute = "OWNER_DIRECT_MANUAL_INDEPENDENT_REVIEW"
	d.ExecutorIdentityRecording = "OWNER_PERSONAL_EXECUTION_INDEPENDENT_CONFIRMATION_REQUIRED"
	for i := range d.Conditions {
		c := &d.Conditions[i]
		switch c.Condition {
		case ConditionExecutorAuthority:
			if ev != nil && ev.Executor != nil && (ev.Executor.Role != "PROJECT_OWNER" || ev.Executor.Revoked || ev.Executor.Completed || ev.Executor.Redelegated ||
				(ev.Executor.Repository != "" && ev.Executor.Repository != policyRepository) ||
				(ev.Executor.WorkflowRef != "" && ev.Executor.WorkflowRef != "refs/heads/"+policyBranch)) {
				c.Status = ConditionUnsatisfied
				c.Detail = "OWNER_PERSONAL_SCOPE_INVALID: delegated, inactive or non-Owner execution is excluded"
			} else {
				c.Status = ConditionUnresolved
				c.Detail = "OWNER_PERSONAL_EXECUTION_UNVERIFIED: workflow records, account, role and caller declarations are not independent evidence"
			}
		case ConditionExactIdentity, ConditionMandatoryEvidence:
			if c.Status == ConditionSatisfied {
				c.Status = ConditionUnresolved
				c.Detail = "INDEPENDENT_OBSERVATION_REQUIRED: caller report is not authenticated producer or artifact evidence"
			}
		}
	}
	d.Status = AdmissionStatusBlocked
	d.Unsatisfied = nil
	for _, c := range d.Conditions {
		if c.Status != ConditionSatisfied {
			d.Unsatisfied = append(d.Unsatisfied, c.Condition+": "+c.Status+": "+c.Detail)
		}
	}
	return d
}
