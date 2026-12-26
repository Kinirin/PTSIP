package operationalgrant

import (
	"encoding/json"
	"strings"
	"testing"
)

func fixture(service string) (Binding, []Condition) {
	binding := Binding{
		Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch",
		Role: "PROJECT_OWNER", ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8",
		SourceSHA: strings.Repeat("a", 40), Service: service, SHA256: strings.Repeat("b", 64),
		Platform: "windows-amd64", Architecture: "amd64", Stage: "VERIFIED",
		FileName: "ptsip-0.3.8-windows-amd64.zip", SizeBytes: 4096, RunID: 123, RunAttempt: 1,
		ProducingJob: "github-publication", ActorLogin: "Kinirin",
	}
	if service == "PYPI_WHEEL" {
		binding.FileName = "ptsip-0.3.8-py3-none-win_amd64.whl"
		binding.ProducingJob = "pypi-publication"
	}
	return binding, []Condition{
		{"VALID_EXPLICIT_OWNER_RELEASE_APPROVAL", "SATISFIED"},
		{"VALID_RELEASE_SPECIFIC_EXECUTOR_AUTHORITY", "SATISFIED"},
		{"GOVERNING_PLAN_AND_EFFECTIVE_ADMISSION_CONTRACT_ALIGNED", "SATISFIED"},
		{"EXACT_RELEASE_TARGET_SOURCE_AND_ARTIFACT_IDENTITY", "SATISFIED"},
		{"ALL_APPLICABLE_MANDATORY_VERIFICATION_AND_EVIDENCE_SATISFIED", "SATISFIED"},
	}
}

func TestOperationalEligibilityIsNotAuthority(t *testing.T) {
	for _, service := range []string{"GITHUB_NATIVE_ZIP", "PYPI_WHEEL"} {
		t.Run(service, func(t *testing.T) {
			b, c := fixture(service)
			if err := CheckEligibility(c, b); err != nil {
				t.Fatal(err)
			}
			// Positive isolated eligibility must not construct any usable
			// grant with a current HOLD or unknown purported activation.
			for _, state := range []string{"HOLD", "", "ALLOW", "ACTIVE", "PASS"} {
				permit, err := Issue(c, b, state)
				if err == nil || permit.Check(b) == nil {
					t.Fatalf("activation %q manufactured permit", state)
				}
			}
		})
	}
}

func TestOperationalEligibilityRejectsIncompleteConditionSetAndMismatchedBinding(t *testing.T) {
	for _, tc := range []struct {
		name   string
		mutate func(*Binding, *[]Condition)
	}{
		{"missing_condition", func(b *Binding, c *[]Condition) { *c = (*c)[:4] }},
		{"duplicate_condition", func(b *Binding, c *[]Condition) { *c = append(*c, (*c)[0]) }},
		{"failed_condition", func(b *Binding, c *[]Condition) { (*c)[4].Status = "UNSATISFIED" }},
		{"unresolved_condition", func(b *Binding, c *[]Condition) { (*c)[4].Status = "UNRESOLVED" }},
		{"wrong_branch", func(b *Binding, c *[]Condition) { b.Ref = "refs/heads/0.3.8-rl1" }},
		{"wrong_event", func(b *Binding, c *[]Condition) { b.Event = "push" }},
		{"wrong_role", func(b *Binding, c *[]Condition) { b.Role = "AGENT_2" }},
		{"wrong_version", func(b *Binding, c *[]Condition) { b.Version = "0.3.9" }},
		{"wrong_service", func(b *Binding, c *[]Condition) { b.Service = "PYPI_WHEEL" }},
		{"wrong_target", func(b *Binding, c *[]Condition) { b.Platform = "windows-arm64" }},
		{"wrong_name", func(b *Binding, c *[]Condition) { b.FileName = "other.zip" }},
		{"wrong_digest", func(b *Binding, c *[]Condition) { b.SHA256 = "present" }},
		{"wrong_source", func(b *Binding, c *[]Condition) { b.SourceSHA = "main" }},
		{"wrong_stage", func(b *Binding, c *[]Condition) { b.Stage = "STAGED" }},
		{"missing_artifact_size", func(b *Binding, c *[]Condition) { b.SizeBytes = 0 }},
		{"missing_execution_record", func(b *Binding, c *[]Condition) { b.RunAttempt = 0 }},
		{"missing_actor", func(b *Binding, c *[]Condition) { b.ActorLogin = "" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, c := fixture("GITHUB_NATIVE_ZIP")
			tc.mutate(&b, &c)
			if err := CheckEligibility(c, b); err == nil {
				t.Fatal("inapplicable evidence was eligible")
			}
		})
	}
}

func TestPermitExactBinding(t *testing.T) {
	b, _ := fixture("GITHUB_NATIVE_ZIP")
	// The package-local construction below is a nonpublication unit test
	// only; no real activation or public minting path has been granted.
	permit := Permit{bound: b, granted: true}
	if err := permit.Check(b); err != nil {
		t.Fatal(err)
	}
	for _, m := range []func(*Binding){
		func(b *Binding) { b.SourceSHA = strings.Repeat("c", 40) },
		func(b *Binding) { b.SHA256 = strings.Repeat("c", 64) },
		func(b *Binding) { b.RunAttempt++ },
		func(b *Binding) { b.Service = "PYPI_WHEEL" },
		func(b *Binding) { b.SizeBytes++ },
		func(b *Binding) { b.FileName = "other.zip" },
		func(b *Binding) { b.Role = "AGENT_1" },
	} {
		changed := b
		m(&changed)
		if err := permit.Check(changed); err == nil {
			t.Fatal("permit accepted a mismatched binding")
		}
	}
	if err := (Permit{}).Check(b); err == nil {
		t.Fatal("zero-value permit accepted")
	}
}

func TestPermitCannotBeSerialized(t *testing.T) {
	b, _ := fixture("GITHUB_NATIVE_ZIP")
	if _, err := json.Marshal(Permit{bound: b, granted: true}); err == nil {
		t.Fatal("permit serialized")
	}
	var p Permit
	if err := json.Unmarshal([]byte(`{}`), &p); err == nil {
		t.Fatal("permit deserialized")
	}
	if p.Check(b) == nil {
		t.Fatal("deserialized permit usable")
	}
}

func TestIsolatedConditionalGrantConstruction(t *testing.T) {
	for _, service := range []string{"GITHUB_NATIVE_ZIP", "PYPI_WHEEL"} {
		t.Run(service, func(t *testing.T) {
			b, c := fixture(service)
			called := 0
			permit, e := issueAfterActivation(c, b, func() error { called++; return nil })
			if e != nil || called != 1 || permit.Check(b) != nil {
				t.Fatalf("isolated positive rejected: %v", e)
			}
			c[0].Status = "UNRESOLVED"
			if p, e := issueAfterActivation(c, b, func() error { called++; return nil }); e == nil || p.Check(b) == nil || called != 1 {
				t.Fatal("missing Owner condition reached activation")
			}
			b, c = fixture(service)
			if p, e := issueAfterActivation(c, b, nil); e == nil || p.Check(b) == nil {
				t.Fatal("absent activation accepted")
			}
			if p, e := Issue(c, b, "HOLD"); e == nil || p.Check(b) == nil {
				t.Fatal("actual HOLD accepted")
			}
		})
	}
}
