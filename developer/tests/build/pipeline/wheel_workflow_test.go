package pipeline_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestWheelWorkflowProofDependency protects the actual committed executor
// wiring. A separate dispatch with missing engine_verification_run is needed
// to observe GitHub Actions' runtime failure propagation.
func TestWheelWorkflowProofDependency(t *testing.T) {
	raw, err := exec.CommandContext(t.Context(), "git", "show", "HEAD:.github/workflows/tooling-test.yml").Output()
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		Uses string            `yaml:"uses"`
		With map[string]string `yaml:"with"`
		Env  map[string]string `yaml:"env"`
		Run  string            `yaml:"run"`
	}
	type job struct {
		Needs yaml.Node `yaml:"needs"`
		If    string    `yaml:"if"`
		Steps []step    `yaml:"steps"`
	}
	var workflow struct {
		Jobs map[string]job `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	get := func(name string) job {
		t.Helper()
		j, ok := workflow.Jobs[name]
		if !ok {
			t.Fatalf("required workflow job missing: %s", name)
		}
		return j
	}
	dependencies := func(j job) []string {
		t.Helper()
		switch j.Needs.Kind {
		case 0:
			return nil
		case yaml.ScalarNode:
			return []string{j.Needs.Value}
		case yaml.SequenceNode:
			var names []string
			if err := j.Needs.Decode(&names); err != nil {
				t.Fatal(err)
			}
			return names
		default:
			t.Fatalf("unexpected job dependency shape: %v", j.Needs.Kind)
			return nil
		}
	}
	const proofName = "current-engine-source-verification"
	const mode = "github.event_name == 'workflow_dispatch' && inputs.mode == 'developer-build-release-contracts'"
	const wheelIf = "${{ success() && " + mode + " }}"
	const zipIf = "${{ " + mode + " }}"
	proof := get("current-engine-proof")
	if !slices.Equal(dependencies(proof), []string{"current-engine-derivation"}) || proof.If != "" {
		t.Fatal("proof must depend on successful independent derivations")
	}
	published := false
	for _, s := range proof.Steps {
		if strings.HasPrefix(s.Uses, "actions/upload-artifact@") && s.With["name"] == proofName &&
			s.With["path"] == "${{ runner.temp }}/engine-source-verification.json" && s.With["if-no-files-found"] == "error" {
			published = true
		}
	}
	if !published {
		t.Fatal("proof job must upload the exact-source receipt or fail")
	}

	for _, name := range []string{"developer-windows-wheel-install", "developer-linux-wheel-install"} {
		t.Run(name, func(t *testing.T) {
			j := get(name)
			if !slices.Equal(dependencies(j), []string{"current-engine-proof"}) || j.If != wheelIf {
				t.Fatal("Wheel must execute only after successful proof; no failure/always bypass")
			}
			var checkedOut, downloaded, consumed bool
			for _, s := range j.Steps {
				if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["ref"] == "${{ github.sha }}" && s.With["fetch-depth"] == "0" {
					checkedOut = true
				}
				if strings.HasPrefix(s.Uses, "actions/download-artifact@") && s.With["name"] == proofName && s.With["path"] == "${{ runner.temp }}/wheel-engine-proof" && s.With["run-id"] == "" {
					downloaded = true
				}
				if downloaded && name == "developer-windows-wheel-install" && s.Env["PTSIP_ENGINE_SOURCE_PROOF"] == "${{ runner.temp }}/wheel-engine-proof/engine-source-verification.json" && strings.Contains(s.Run, "go -C developer/tests/build test") {
					consumed = true
				}
				if downloaded && name == "developer-linux-wheel-install" && strings.Contains(s.Run, "--volume \"$RUNNER_TEMP/wheel-engine-proof:/engine-proof:ro\"") && strings.Contains(s.Run, "--env PTSIP_ENGINE_SOURCE_PROOF=/engine-proof/engine-source-verification.json") && strings.Contains(s.Run, "go -C developer/tests/build test") {
					consumed = true
				}
			}
			if !checkedOut || !downloaded || !consumed {
				t.Fatalf("exact checkout, same-run receipt and native test handoff required: %t %t %t", checkedOut, downloaded, consumed)
			}
		})
	}
	zip := get("developer-native-build-install")
	if len(dependencies(zip)) != 0 || zip.If != zipIf {
		t.Fatal("GitHub ZIP must remain independent of Wheel proof success")
	}
	for _, s := range zip.Steps {
		if strings.HasPrefix(s.Uses, "actions/download-artifact@") && s.With["name"] == proofName || s.Env["PTSIP_ENGINE_SOURCE_PROOF"] != "" || strings.Contains(s.Run, "PTSIP_ENGINE_SOURCE_PROOF") {
			t.Fatal("GitHub ZIP must not consume Wheel proof")
		}
	}
}
