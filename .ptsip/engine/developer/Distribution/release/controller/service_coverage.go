package releasecontroller

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"go.yaml.in/yaml/v3"
)

// A coverage coordinate selects actual provider evidence; it never asserts PASS.
var approvedReleaseTargets = []string{"linux-amd64", "linux-arm64", "windows-amd64"}

type coverageTarget struct {
	OS           string `yaml:"os"`
	Architecture string `yaml:"architecture"`
}

func targetNames(targets []coverageTarget) []string {
	out := make([]string, 0, len(targets))
	for _, t := range targets {
		out = append(out, t.OS+"-"+t.Architecture)
	}
	slices.Sort(out)
	return out
}

// Verify the effective plan AND the canonical policy and runtime config agree;
// neither compiler-advertised inventory nor caller coordinates set obligations.
func verifyReleaseTargetScope(root, service, version string) error {
	if version != "0.3.8" {
		return fmt.Errorf("coverage outside release-specific version")
	}
	name := "github"
	if service == boundary.ServicePyPI {
		name = "pypi"
	} else if service != boundary.ServiceGitHub {
		return fmt.Errorf("unregistered coverage service")
	}
	type direction struct {
		ArchitectureScope string           `yaml:"architecture_scope"`
		ReleaseVersion    string           `yaml:"release_version"`
		SupportedTargets  []coverageTarget `yaml:"supported_targets"`
	}
	var plan struct {
		Work []struct {
			Value []struct {
				ID        string `yaml:"id"`
				Contracts struct {
					GitHub struct {
						Direction direction `yaml:"approved_distribution_direction"`
					} `yaml:"github"`
					PyPI struct {
						Direction direction `yaml:"approved_distribution_direction"`
					} `yaml:"pypi"`
				} `yaml:"platform_config_contracts"`
			} `yaml:"value"`
		} `yaml:"work_unit"`
	}
	raw, err := os.ReadFile(filepath.Join(root, "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"))
	if err != nil || yaml.Unmarshal(raw, &plan) != nil || len(plan.Work) != 1 {
		return fmt.Errorf("effective coverage plan unavailable")
	}
	var d direction
	count := 0
	for _, task := range plan.Work[0].Value {
		if task.ID == "S02" {
			d = task.Contracts.GitHub.Direction
			if name == "pypi" {
				d = task.Contracts.PyPI.Direction
			}
			count++
		}
	}
	if count != 1 || d.ReleaseVersion != version || d.ArchitectureScope != "OWNER_APPROVED_RELEASE_SPECIFIC_TARGET_MATRIX" || !slices.Equal(targetNames(d.SupportedTargets), approvedReleaseTargets) {
		return fmt.Errorf("effective plan coverage target scope mismatch")
	}
	var policy struct {
		Content struct {
			Items []struct {
				ID    string `yaml:"id"`
				Value struct {
					Distribution struct {
						Selection struct {
							Version string    `yaml:"package_version"`
							Scope   string    `yaml:"scope"`
							GitHub  direction `yaml:"github"`
							PyPI    direction `yaml:"pypi"`
						} `yaml:"distribution_format_and_target_selection_20261204"`
					} `yaml:"distribution_format"`
				} `yaml:"value"`
			} `yaml:"items"`
		} `yaml:"Policy_Content"`
	}
	raw, err = os.ReadFile(filepath.Join(root, "developer/policy/ARCH/MPD-ARCH-5000.yaml"))
	if err != nil || yaml.Unmarshal(raw, &policy) != nil {
		return fmt.Errorf("effective coverage policy unavailable")
	}
	count = 0
	for _, item := range policy.Content.Items {
		if item.ID != "SRC-0005" {
			continue
		}
		count++
		p := item.Value.Distribution.Selection
		pd := p.GitHub
		if name == "pypi" {
			pd = p.PyPI
		}
		if p.Version != version || p.Scope != "PTSIP_PACKAGE_0_3_8_ONLY" || pd.ArchitectureScope != d.ArchitectureScope || !slices.Equal(targetNames(pd.SupportedTargets), approvedReleaseTargets) {
			return fmt.Errorf("effective policy coverage target scope mismatch")
		}
	}
	if count != 1 {
		return fmt.Errorf("canonical coverage source item absent or ambiguous")
	}
	var configTargets []coverageTarget
	if name == "github" {
		c, e := github.LoadConfig(root, github.ConfigPath)
		if e != nil {
			return e
		}
		for _, t := range c.BuildInput().Targets {
			configTargets = append(configTargets, coverageTarget{t.OS, t.Architecture})
		}
	} else {
		c, e := pypi.LoadConfig(root, pypi.ConfigPath)
		if e != nil {
			return e
		}
		for _, t := range c.BuildInput().Targets {
			configTargets = append(configTargets, coverageTarget{t.NativeTarget.OS, t.NativeTarget.Architecture})
		}
	}
	if !slices.Equal(targetNames(configTargets), approvedReleaseTargets) {
		return fmt.Errorf("operating configuration differs from approved release targets")
	}
	return nil
}

func validateCoverageCoordinates(coords []boundary.TargetVerificationCoordinate, selected string, runID, attempt int64) error {
	if len(coords) != len(approvedReleaseTargets) {
		return fmt.Errorf("exact three selected target coordinates required")
	}
	actual := make([]string, 0, len(coords))
	matched := false
	for _, v := range coords {
		if v.WorkflowRunID <= 0 || v.WorkflowRunAttempt <= 0 {
			return fmt.Errorf("invalid target producing coordinates")
		}
		actual = append(actual, v.Platform)
		if v.Platform == selected && v.WorkflowRunID == runID && v.WorkflowRunAttempt == attempt {
			matched = true
		}
	}
	slices.Sort(actual)
	if !slices.Equal(actual, approvedReleaseTargets) || !matched {
		return fmt.Errorf("target coordinates duplicate, incomplete, outside scope or selected artifact producer mismatch")
	}
	return nil
}

// CheckServiceCoverageSelection is structural and non-authorizing; runtime
// consumers must still independently observe actual artifact and job records.
func CheckServiceCoverageSelection(root, service, version, selected string, runID, attempt int64, coords []boundary.TargetVerificationCoordinate) error {
	if err := verifyReleaseTargetScope(root, service, version); err != nil {
		return err
	}
	return validateCoverageCoordinates(coords, selected, runID, attempt)
}

// ObserveServiceCoverage is read-only diagnostic evidence. Injected readers
// cannot create authority or feed results into a publication permit.
func ObserveServiceCoverage(root string, ev *boundary.AdmissionEvidence, candidatePath string, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error)) error {
	return observeServiceCoverage(root, ev, candidatePath, api, jobLog, archive)
}

// observeServiceCoverage re-observes actual provider bytes for all three targets
// of ONE service using the registered materializer. The submitted coordinates
// select records only; their result labels never establish mandatory evidence.
func observeServiceCoverage(root string, ev *boundary.AdmissionEvidence, candidatePath string, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error)) error {
	if ev == nil || ev.Artifact == nil || candidatePath == "" {
		return fmt.Errorf("coverage candidate absent")
	}
	if err := verifyReleaseTargetScope(root, ev.Service, ev.Version); err != nil {
		return err
	}
	a := ev.Artifact
	selected := a.Platform
	if selected == "windows-x64" {
		selected = "windows-amd64"
	}
	if selected == "linux-x64" {
		selected = "linux-amd64"
	}
	var g06 []boundary.VerificationEvidence
	for _, v := range ev.Verification {
		if v.Obligation == boundary.ObligationG06 && v.Service == ev.Service && v.ArtifactSHA256 == a.SHA256 && v.SourceSHA == ev.SourceSHA {
			g06 = append(g06, v)
		}
	}
	if len(g06) != 1 {
		return fmt.Errorf("selected artifact provenance absent or ambiguous")
	}
	if err := validateCoverageCoordinates(ev.TargetCoverage, selected, g06[0].WorkflowRunID, g06[0].WorkflowRunAttempt); err != nil {
		return err
	}
	for _, v := range ev.TargetCoverage {
		obs, raw, err := ObserveIndependentCandidate(root, ev.SourceSHA, ev.Version, IndependentSelection{Service: ev.Service, Platform: v.Platform, RunID: v.WorkflowRunID, Attempt: v.WorkflowRunAttempt}, api, jobLog, archive)
		if err != nil {
			return fmt.Errorf("%s: %w", v.Platform, err)
		}
		if obs.Evidence.Artifact == nil || obs.PublicationAuthorized || obs.Status != "PARTIAL_EXACT_TARGET_VERIFIED" || len(raw) == 0 {
			return fmt.Errorf("actual target verification not observed: %s", v.Platform)
		}
		if v.Platform != selected {
			continue
		}
		expected := *a
		expected.Platform = selected
		if *obs.Evidence.Artifact != expected {
			return fmt.Errorf("selected service artifact differs from authenticated measurement")
		}
		if !filepath.IsAbs(candidatePath) {
			candidatePath = filepath.Join(root, candidatePath)
		}
		stat, err := os.Lstat(candidatePath)
		if err != nil || !stat.Mode().IsRegular() || stat.Size() != a.SizeBytes || stat.Size() > runtimeMemberLimit {
			return fmt.Errorf("selected local artifact path or size invalid")
		}
		local, err := os.ReadFile(candidatePath)
		if err != nil || !bytes.Equal(local, raw) {
			return fmt.Errorf("selected local artifact differs from authenticated bytes")
		}
		for _, required := range []string{boundary.ObligationBuild, boundary.ObligationInstall, boundary.ObligationG06} {
			count := 0
			for _, m := range obs.Evidence.Verification {
				if m.Obligation == required && m.Result == "PASS" && m.Origin == boundary.EvidenceOriginProducingJob && m.ArtifactSHA256 == a.SHA256 {
					for _, submitted := range ev.Verification {
						if submitted.Obligation == required && submitted.Service == m.Service && submitted.SourceSHA == m.SourceSHA && submitted.ArtifactSHA256 == m.ArtifactSHA256 && submitted.WorkflowRunID == m.WorkflowRunID && submitted.WorkflowRunAttempt == m.WorkflowRunAttempt && submitted.ProducingJob == m.ProducingJob && submitted.Result == m.Result && submitted.Origin == m.Origin && strings.TrimSpace(submitted.Platform) == a.Platform {
							count++
						}
					}
				}
			}
			if count != 1 {
				return fmt.Errorf("submitted selected obligation not independently matched: %s", required)
			}
		}
	}
	return nil
}
