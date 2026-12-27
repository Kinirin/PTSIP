// Package operationalgrant confines the in-memory publication capability to
// release implementation packages. Configuration and JSON decision reports
// cannot construct a permit. Eligibility alone is never publication authority.
package operationalgrant

import (
	"fmt"
	"regexp"
	"strings"
)

type Binding struct {
	Repository, Ref, Event, Role, ReleaseType, Version, SourceSHA string
	Service, FileName, SHA256, Platform, Architecture, Stage      string
	SizeBytes, RunID, RunAttempt                                  int64
	ProducingJob, ActorLogin                                      string
}

type Condition struct {
	Name, Status string
}

// Permit has no exported fields or JSON representation. Its zero value is
// invalid. A permit must bind exactly one verified artifact to an observed
// release invocation, not an entire service, branch, or future release.
type Permit struct {
	bound   Binding
	granted bool
}

// MarshalJSON and UnmarshalJSON reject serialization in both directions.
// A grant is process-local, never a file, a workflow output or a CLI input.
func (Permit) MarshalJSON() ([]byte, error) {
	return nil, fmt.Errorf("OPERATIONAL_ADMISSION_PERMIT_NOT_SERIALIZABLE")
}

func (*Permit) UnmarshalJSON([]byte) error {
	return fmt.Errorf("OPERATIONAL_ADMISSION_PERMIT_NOT_DESERIALIZABLE")
}

var sourceDigest = regexp.MustCompile("^[0-9a-f]{40}$")
var artifactDigest = regexp.MustCompile("^[0-9a-f]{64}$")

// CheckEligibility is an isolated condition predicate, not a permit factory.
// The caller is responsible for independently observing every input condition;
// values from a caller's JSON document are not actual observations.
func CheckEligibility(conditions []Condition, binding Binding) error {
	expected := map[string]bool{
		"VALID_EXPLICIT_OWNER_RELEASE_APPROVAL":                        false,
		"VALID_RELEASE_SPECIFIC_EXECUTOR_AUTHORITY":                    false,
		"GOVERNING_PLAN_AND_EFFECTIVE_ADMISSION_CONTRACT_ALIGNED":      false,
		"EXACT_RELEASE_TARGET_SOURCE_AND_ARTIFACT_IDENTITY":            false,
		"ALL_APPLICABLE_MANDATORY_VERIFICATION_AND_EVIDENCE_SATISFIED": false,
	}
	for _, condition := range conditions {
		seen, known := expected[condition.Name]
		if !known || seen || condition.Status != "SATISFIED" {
			return fmt.Errorf("OPERATIONAL_ADMISSION_CONDITION_UNSATISFIED: %s", condition.Name)
		}
		expected[condition.Name] = true
	}
	for name, present := range expected {
		if !present {
			return fmt.Errorf("OPERATIONAL_ADMISSION_CONDITION_MISSING: %s", name)
		}
	}
	if binding.Repository != "Kinirin/PTSIP" ||
		binding.Ref != "refs/heads/main" ||
		binding.Event != "workflow_dispatch" ||
		(binding.Role != "PROJECT_OWNER" && binding.Role != "AGENT_1") ||
		binding.ReleaseType != "PTSIP_PACKAGE" ||
		binding.Version != "0.3.8" ||
		!sourceDigest.MatchString(binding.SourceSHA) ||
		!artifactDigest.MatchString(binding.SHA256) ||
		binding.Stage != "VERIFIED" ||
		binding.SizeBytes <= 0 || binding.RunID <= 0 || binding.RunAttempt <= 0 ||
		strings.TrimSpace(binding.ProducingJob) == "" || strings.TrimSpace(binding.ActorLogin) == "" ||
		strings.TrimSpace(binding.FileName) == "" {
		return fmt.Errorf("OPERATIONAL_ADMISSION_BINDING_INVALID")
	}
	if binding.Service != "GITHUB_NATIVE_ZIP" && binding.Service != "PYPI_WHEEL" {
		return fmt.Errorf("OPERATIONAL_ADMISSION_SERVICE_INVALID")
	}
	var osName, wheelTag string
	switch {
	case (binding.Platform == "windows-x64" || binding.Platform == "windows-amd64") && binding.Architecture == "amd64":
		osName, wheelTag = "windows", "win_amd64"
	case (binding.Platform == "linux-x64" || binding.Platform == "linux-amd64") && binding.Architecture == "amd64":
		osName, wheelTag = "linux", "manylinux_2_34_x86_64"
	case binding.Platform == "linux-arm64" && binding.Architecture == "arm64":
		osName, wheelTag = "linux", "manylinux_2_34_aarch64"
	default:
		return fmt.Errorf("OPERATIONAL_ADMISSION_TARGET_INVALID")
	}
	var filename string
	if binding.Service == "GITHUB_NATIVE_ZIP" {
		filename = fmt.Sprintf("ptsip-%s-%s-%s.zip", binding.Version, osName, binding.Architecture)
	} else {
		filename = fmt.Sprintf("ptsip-%s-py3-none-%s.whl", binding.Version, wheelTag)
	}
	if binding.FileName != filename {
		return fmt.Errorf("OPERATIONAL_ADMISSION_ARTIFACT_NAME_MISMATCH")
	}
	return nil
}

// Issue is reachable only inside the release implementation. It evaluates
// exact conditions and identity but cannot mint a capability until the canonical
// governing plan defines and records an explicit applicable activation. The
// presently recognized HOLD projection is not that activation. Unknown values
// must not be interpreted as approval, even if all five conditions pass.
func Issue(conditions []Condition, binding Binding, currentPlanState string) (Permit, error) {
	return issueAfterActivation(conditions, binding, func() error {
		if currentPlanState == "HOLD" {
			return fmt.Errorf("OPERATIONAL_ADMISSION_ACTIVATION_HOLD")
		}
		return fmt.Errorf("OPERATIONAL_ADMISSION_ACTIVATION_UNRECOGNIZED")
	})
}

// issueAfterActivation is private to this package. Only a trusted activation
// verifier may reach grant construction; production Issue has no applicable
// active representation yet. Positive tests can exercise the same constructor
// without exposing an activation flag, external mutation, or operational permit.
func issueAfterActivation(conditions []Condition, binding Binding, verifyActivation func() error) (Permit, error) {
	if err := CheckEligibility(conditions, binding); err != nil {
		return Permit{}, err
	}
	if verifyActivation == nil {
		return Permit{}, fmt.Errorf("OPERATIONAL_ADMISSION_ACTIVATION_ABSENT")
	}
	if err := verifyActivation(); err != nil {
		return Permit{}, err
	}
	return Permit{bound: binding, granted: true}, nil
}

// Check enforces exact invocation/artifact binding and rejects absent permits.
func (p Permit) Check(expected Binding) error {
	if !p.granted || p.bound != expected {
		return fmt.Errorf("OPERATIONAL_ADMISSION_PERMIT_ABSENT_OR_MISMATCHED")
	}
	return nil
}
