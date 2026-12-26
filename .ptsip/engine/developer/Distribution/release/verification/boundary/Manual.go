package boundary

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	authoring "github.com/Kinirin/PTSIP/.ptsip/engine/developer/internal/contract_authoring"
	"gopkg.in/yaml.v3"
)

const (
	policyPath = "developer/policy/ARCH/MPD-ARCH-5000.yaml"
	planPath   = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
	// Exact effective SRC-0009 Owner decision (Option B executor identity
	// simplification, policy commit db0f6a3e) and its surrounding authority.
	// This detects drift, never authenticates the caller or lifts the plan hold.
	policyDigest = "9dbd1b78ef31e87d66c87fb6cf93d2238b66d4f19b38524cef412d47ecff8229"
	// Commit that recorded the effective SRC-0009 Owner decision. The governing
	// plan cites this revision as manual_publication.policy_revision.
	policyRevision = "db0f6a3e95c6c1e0c0919a194fe538281c78c08f"

	// Effective executor scope values from the effective policy.
	policyExecutor      = "PROJECT_OWNER_OR_AGENT_1"
	policyExecutorOwner = "PROJECT_OWNER"
	policyExecutorAgent = "AGENT_1"
	policyTrigger       = "workflow_dispatch"
	policyAutomatic     = "SUSPENDED"
	policyDecisionRef   = "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220"
	policyDelegationEnd = "RELEASE_COMPLETION_OR_OWNER_REVOCATION; NO_REDELEGATION_OR_FUTURE_INHERITANCE"
	policyReleaseScope  = "Kinirin/PTSIP main integrated PTSIP_PACKAGE 0.3.8; GitHub native ZIP and PyPI Wheel only"
	policyWorkflow      = ".github/workflows/tooling-release.yml"
	policyRepository    = "Kinirin/PTSIP"
	policyBranch        = "main"
	policyReleaseType   = "PTSIP_PACKAGE"
	policyVersion       = "0.3.8"

	policyDigestMismatch = "SRC-0009 Owner approval or delegation missing or changed"

	// Effective SRC-0009 executor_identity_recording projection. A declared
	// role is recorded evidence only; it does not authenticate the caller and
	// grants no authority. Independent role authentication is withdrawn for
	// this release; existing GitHub execution records are reused.
	ExecutorRoleDeclaration       = "SELF_DECLARED"
	PlatformExecutionEvidence     = "REUSE_EXISTING_GITHUB_EXECUTION_RECORDS"
	IndependentRoleAuthentication = "NOT_REQUIRED_FOR_THIS_RELEASE"
)

// AuthorizedExecutor reports whether a declared executor role is inside the
// effective release-specific executor authority. The declaration itself is
// never authority: this only rejects roles outside the approved set.
func AuthorizedExecutor(role string) bool {
	return role == policyExecutorOwner || role == policyExecutorAgent
}

// checkPolicy fixes the exact effective SRC-0009 policy bytes. It detects
// drift only; it does not authenticate any caller or lift the plan hold.
func checkPolicy(root string) error {
	p, err := authoring.LocalFile(root, policyPath)
	if err != nil {
		return fmt.Errorf("%s: %w", policyDigestMismatch, err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return fmt.Errorf("%s: %w", policyDigestMismatch, err)
	}
	normalized := bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
	if fmt.Sprintf("%x", sha256.Sum256(normalized)) != policyDigest {
		return fmt.Errorf("%s", policyDigestMismatch)
	}
	return nil
}

// readPlan reads the released plan document's manual_publication section and
// checks only the immutable plan identity. Alignment to the effective policy is
// checked separately by planAlignment so callers can report which condition is
// unsatisfied without bypassing the alignment requirement.
func readPlan(root string) (map[string]any, error) {
	p, err := authoring.LocalFile(root, planPath)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var plan struct {
		Identity struct {
			ID string `yaml:"plan_id"`
		} `yaml:"Plan_Identity"`
		Units      []struct{ ID string } `yaml:"work_unit"`
		Resolution struct {
			Manual map[string]any `yaml:"manual_publication"`
		} `yaml:"release_blocker_resolution_20261211"`
	}
	if err := yaml.Unmarshal(raw, &plan); err != nil {
		return nil, err
	}
	m := plan.Resolution.Manual
	if plan.Identity.ID != "plan-BR16" || len(plan.Units) != 1 || plan.Units[0].ID != "WU-BR-016" || m == nil {
		return nil, fmt.Errorf("G04 manual plan differs from approved scope")
	}
	return m, nil
}

// planAlignment requires the governing plan to project the effective Option B
// decision: executor PROJECT_OWNER_OR_AGENT_1 and the current policy revision.
func planAlignment(m map[string]any) error {
	if m["task"] != "S08" ||
		m["executor"] != policyExecutor ||
		m["owner"] != policyExecutorOwner ||
		m["trigger"] != policyTrigger ||
		m["automatic_trigger"] != policyAutomatic ||
		m["workflow"] != policyWorkflow ||
		m["decision_ref"] != policyDecisionRef ||
		m["policy_revision"] != policyRevision ||
		m["delegation_end"] != policyDelegationEnd ||
		m["release_scope"] != policyReleaseScope {
		return fmt.Errorf("G04 manual plan differs from approved scope")
	}
	return nil
}

func manualPlan(root string) (map[string]any, error) {
	if err := CheckAdmissionContract(root); err != nil {
		return nil, err
	}
	if err := checkPolicy(root); err != nil {
		return nil, err
	}
	m, err := readPlan(root)
	if err != nil {
		return nil, err
	}
	if err := planAlignment(m); err != nil {
		return nil, err
	}
	return m, nil
}

// ManualScope is a dry-run comparison against independently observed facts.
// Never accept a workflow input, actor label or verification success as a grant.
// Executor is the SELF_DECLARED executor role: it is recorded, grants no
// authority, and is checked only for membership in the authorized executor set.
type ManualScope struct {
	Repository  string `json:"repository"`
	Ref         string `json:"ref"`
	Event       string `json:"event"`
	Executor    string `json:"executor"`
	ReleaseType string `json:"release_type"`
	Version     string `json:"version"`
	Head        string `json:"head"`
	Main        string `json:"main"`
	Source      string `json:"source"`
	Revoked     bool   `json:"revoked"`
	Completed   bool   `json:"completed"`
	Redelegated bool   `json:"redelegated"`
}

// RoleDeclaration records the self-declared executor role. It is evidence of
// declaration only: it does not authenticate the caller, does not prove the
// platform account to agent role binding and does not create authority.
// Existing GitHub execution records remain the platform execution evidence.
func (s ManualScope) RoleDeclaration() map[string]any {
	return map[string]any{
		"executor_role":                   s.Executor,
		"role_declaration":                ExecutorRoleDeclaration,
		"platform_execution_evidence":     PlatformExecutionEvidence,
		"independent_role_authentication": IndependentRoleAuthentication,
		"declaration_grants_authority":    false,
	}
}

func (s ManualScope) Check() error {
	if s.Repository != policyRepository || s.Ref != "refs/heads/"+policyBranch || s.Event != policyTrigger ||
		!AuthorizedExecutor(s.Executor) ||
		s.ReleaseType != policyReleaseType || s.Version != policyVersion || s.Revoked || s.Completed || s.Redelegated {
		return fmt.Errorf("outside temporary Owner or Agent 1 delegation")
	}
	if !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(s.Source) || s.Source != s.Head || s.Source != s.Main {
		return fmt.Errorf("exact checkout and main revision required")
	}
	return nil
}

// CheckGitHub and CheckPyPI consume the existing independent platform checks.
// Success covers this artifact only. G02 inventory and G06 provenance remain
// separate prerequisites, including the Wheel-specific fresh snapshot.
func (s ManualScope) CheckGitHub(root string, h github.NativePackageHandoff, v github.VerifiedReleasePackage) error {
	_, err := s.PreviewGitHub(root, h, v)
	return err
}

func (s ManualScope) PreviewGitHub(root string, h github.NativePackageHandoff, v github.VerifiedReleasePackage) (github.ReleasePreparation, error) {
	if _, err := manualPlan(root); err != nil {
		return github.ReleasePreparation{}, err
	}
	if err := s.Check(); err != nil {
		return github.ReleasePreparation{}, err
	}
	p, err := dispatch.PrepareGitHub(root, h, v)
	if err != nil {
		return github.ReleasePreparation{}, err
	}
	if !p.BuildVerified || p.Repository.Owner != "Kinirin" || p.Repository.Repo != "PTSIP" || p.Package.SourceRevision != s.Source || p.Package.Version != s.Version || p.Package.ArchiveFormat != "zip" || !strings.HasSuffix(p.Package.FileName, ".zip") {
		return github.ReleasePreparation{}, fmt.Errorf("GitHub native ZIP outside approved candidate")
	}
	return p, nil
}

func (s ManualScope) CheckPyPI(root string, h pypi.WheelHandoff, v pypi.IndependentlyCheckedWheel) error {
	_, err := s.PreviewPyPI(root, h, v)
	return err
}

func (s ManualScope) PreviewPyPI(root string, h pypi.WheelHandoff, v pypi.IndependentlyCheckedWheel) (pypi.UploadPreview, error) {
	if _, err := manualPlan(root); err != nil {
		return pypi.UploadPreview{}, err
	}
	if err := s.Check(); err != nil {
		return pypi.UploadPreview{}, err
	}
	p, err := dispatch.PreparePyPI(root, h, v)
	if err != nil {
		return pypi.UploadPreview{}, err
	}
	if p.Index != "pypi" || p.Candidate.Revision != s.Source || p.Candidate.Version != s.Version || !strings.HasPrefix(p.Candidate.Filename, "ptsip-0.3.8-") || !strings.HasSuffix(p.Candidate.Filename, ".whl") {
		return pypi.UploadPreview{}, fmt.Errorf("PyPI Wheel outside approved candidate")
	}
	return p, nil
}
