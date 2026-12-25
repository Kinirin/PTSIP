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
	// Exact SRC-0009 owner decision and its surrounding authority at d88453da.
	// This detects drift, never authenticates the caller or lifts the plan hold.
	policyDigest = "9bbad238d61749a44eef05e4fc5cb4c4b2bf1d238c0a07c633f42872b323927e"
)

func manualPlan(root string) (map[string]any, error) {
	if err := CheckAdmissionContract(root); err != nil {
		return nil, err
	}
	read := func(ref string) ([]byte, error) {
		p, err := authoring.LocalFile(root, ref)
		if err != nil {
			return nil, err
		}
		return os.ReadFile(p)
	}
	raw, err := read(policyPath)
	if err != nil || fmt.Sprintf("%x", sha256.Sum256(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n")))) != policyDigest {
		return nil, fmt.Errorf("SRC-0009 Owner approval or delegation missing or changed")
	}
	raw, err = read(planPath)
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
	if plan.Identity.ID != "plan-BR16" ||
		len(plan.Units) != 1 ||
		plan.Units[0].ID != "WU-BR-016" ||
		m["task"] != "S08" ||
		m["executor"] != "AGENT_1" ||
		m["owner"] != "PROJECT_OWNER" ||
		m["trigger"] != "workflow_dispatch" ||
		m["automatic_trigger"] != "SUSPENDED" ||
		m["workflow"] != ".github/workflows/tooling-release.yml" ||
		m["decision_ref"] != "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220" ||
		m["policy_revision"] != "d88453daf5f686d9e6e80cc5303b526ab4394224" ||
		m["delegation_end"] != "RELEASE_COMPLETION_OR_OWNER_REVOCATION; NO_REDELEGATION_OR_FUTURE_INHERITANCE" ||
		m["release_scope"] != "Kinirin/PTSIP main integrated PTSIP_PACKAGE 0.3.8; GitHub native ZIP and PyPI Wheel only" {
		return nil, fmt.Errorf("G04 manual plan differs from approved scope")
	}
	return m, nil
}

// ManualScope is a dry-run comparison against independently observed facts.
// Never accept a workflow input, actor label or verification success as a grant.
type ManualScope struct {
	Repository, Ref, Event, Executor, ReleaseType, Version string
	Head, Main, Source                                     string
	Revoked, Completed, Redelegated                        bool
}

func (s ManualScope) Check() error {
	if s.Repository != "Kinirin/PTSIP" || s.Ref != "refs/heads/main" || s.Event != "workflow_dispatch" || s.Executor != "AGENT_1" || s.ReleaseType != "PTSIP_PACKAGE" || s.Version != "0.3.8" || s.Revoked || s.Completed || s.Redelegated {
		return fmt.Errorf("outside temporary Agent 1 delegation")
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
