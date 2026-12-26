package pipeline_test

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestWheelWorkflowProofDependency protects the actual committed executor
// wiring. Current proof generation is independent of the historical Sync Run;
// both current derivations remain mandatory for Wheel consumption.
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
		Needs  yaml.Node `yaml:"needs"`
		If     string    `yaml:"if"`
		RunsOn string    `yaml:"runs-on"`
		Steps  []step    `yaml:"steps"`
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
	const zipIf = "${{ github.event_name == 'workflow_dispatch' && (inputs.mode == 'developer-build-release-contracts' || (inputs.mode == 'developer-native-amd64-github-zip' && github.ref == 'refs/heads/work/ptsip-0.3.8-br16-athena')) }}"
	proof := get("current-engine-proof")
	if !slices.Equal(dependencies(proof), []string{"current-engine-derivation"}) || proof.If != "" {
		t.Fatal("proof must depend on successful independent derivations")
	}
	published := false
	currentAssurance := false
	for _, s := range proof.Steps {
		if strings.Contains(s.Run, "verify-current-engine-proof") {
			currentAssurance = strings.Contains(s.Run, "cmp src/ptsip/engines/contracts/engines_registries/derived-snapshot.json") &&
				strings.Contains(s.Run, "cmp src/ptsip/engines/contracts/dependency-graph.json") &&
				strings.Contains(s.Run, "check-version") &&
				strings.Contains(s.Run, "CURRENT_SOURCE_ASSURANCE")
		}
		if strings.Contains(s.Run, "gh run download") || strings.Contains(s.Run, "prior-engine-run") ||
			strings.Contains(s.Run, "-sync-sha") || s.Env["ENGINE_VERIFICATION_RUN"] != "" {
			t.Fatal("current proof must not require a historic sync run")
		}
		if strings.HasPrefix(s.Uses, "actions/upload-artifact@") && s.With["name"] == proofName &&
			s.With["path"] == "${{ runner.temp }}/engine-source-verification.json" && s.With["if-no-files-found"] == "error" {
			published = true
		}
	}
	if !published || !currentAssurance {
		t.Fatal("proof job must independently verify current snapshot, graph, version and upload exact-source receipt or fail")
	}

	for _, name := range []string{"developer-windows-wheel-install", "developer-linux-wheel-install", "developer-linux-arm64-wheel-install"} {
		t.Run(name, func(t *testing.T) {
			j := get(name)
			if !slices.Equal(dependencies(j), []string{"current-engine-proof"}) || j.If != wheelIf {
				t.Fatal("Wheel must execute only after successful proof; no failure/always bypass")
			}
			var checkedOut, downloaded, consumed, armNative, armUpload bool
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
				if downloaded && (name == "developer-linux-wheel-install" || name == "developer-linux-arm64-wheel-install") && strings.Contains(s.Run, "--volume \"$RUNNER_TEMP/wheel-engine-proof:/engine-proof:ro\"") && strings.Contains(s.Run, "--env PTSIP_ENGINE_SOURCE_PROOF=/engine-proof/engine-source-verification.json") && strings.Contains(s.Run, "go -C developer/tests/build test") {
					consumed = true
				}
				if name == "developer-linux-arm64-wheel-install" {
					if strings.Contains(s.Run, `test "$RUNNER_ARCH" = ARM64`) &&
						strings.Contains(s.Run, `test "$(uname -m)" = aarch64`) &&
						strings.Contains(s.Run, `--platform linux/arm64`) &&
						strings.Contains(s.Run, `test "$(go env GOHOSTOS)/$(go env GOHOSTARCH)" = linux/arm64`) &&
						strings.Contains(s.Run, `test "$(go env GOOS)/$(go env GOARCH)" = linux/arm64`) &&
						strings.Contains(s.Run, `test "$(git rev-parse HEAD)" = "$PTSIP_NATIVE_BUILD_REVISION"`) &&
						strings.Contains(s.Run, `PTSIP_NATIVE_BUILD_WHEEL_TAG=manylinux_2_34_aarch64`) &&
						strings.Contains(s.Run, `auditwheel==6.8.1`) &&
						strings.Contains(s.Run, `--- PASS: TestPyPINativeBuildAndInstall (`) {
						armNative = true
					}
					if strings.HasPrefix(s.Uses, "actions/upload-artifact@") &&
						s.With["name"] == "wheel-verification-linux-arm64-attempt-${{ github.run_attempt }}" &&
						s.With["path"] == "${{ runner.temp }}/wheel-evidence/*.json" && s.With["if-no-files-found"] == "error" {
						armUpload = true
					}
				}
			}
			if name == "developer-linux-arm64-wheel-install" && (j.RunsOn != "ubuntu-24.04-arm" || !armNative || !armUpload) {
				t.Fatal("ARM64 Wheel must verify a real matching native runner, exact source, audit, installation, and per-attempt evidence")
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

func TestGitHubLinuxARM64WorkflowIsolation(t *testing.T) {
	raw, err := exec.CommandContext(t.Context(), "git", "show", "HEAD:.github/workflows/tooling-test.yml").Output()
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		Uses  string            `yaml:"uses"`
		Shell string            `yaml:"shell"`
		With  map[string]string `yaml:"with"`
		Env   map[string]string `yaml:"env"`
		Run   string            `yaml:"run"`
		If    string            `yaml:"if"`
	}
	type job struct {
		Needs       yaml.Node         `yaml:"needs"`
		If          string            `yaml:"if"`
		RunsOn      string            `yaml:"runs-on"`
		Permissions map[string]string `yaml:"permissions"`
		Steps       []step            `yaml:"steps"`
	}
	var workflow struct {
		On struct {
			Dispatch struct {
				Inputs map[string]struct {
					Type    string `yaml:"type"`
					Default string `yaml:"default"`
				} `yaml:"inputs"`
			} `yaml:"workflow_dispatch"`
		} `yaml:"on"`
		Jobs map[string]job `yaml:"jobs"`
	}
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	const mode = "developer-linux-arm64-github-zip"
	const condition = "${{ github.event_name == 'workflow_dispatch' && inputs.mode == 'developer-linux-arm64-github-zip' && (github.ref == 'refs/heads/work/ptsip-0.3.8-wheel-proof' || github.ref == 'refs/heads/work/ptsip-0.3.8-br16-athena' || github.ref == 'refs/heads/main') }}"
	j, ok := workflow.Jobs[mode]
	if !ok || j.If != condition || j.Needs.Kind != 0 || j.RunsOn != "ubuntu-24.04-arm" ||
		len(j.Permissions) != 1 || j.Permissions["contents"] != "read" {
		t.Fatal("ARM64 ZIP requires a standalone manual native runner job with read-only repository access")
	}
	if input := workflow.On.Dispatch.Inputs["github_zip_source_sha"]; input.Type != "string" || input.Default != "" {
		t.Fatal("ARM64 ZIP requires its own explicit source SHA input")
	}
	const preflight = "developer-linux-arm64-preflight"
	const preflightCondition = "${{ github.event_name == 'workflow_dispatch' && inputs.mode == 'developer-linux-arm64-preflight' && (github.ref == 'refs/heads/work/ptsip-0.3.8-wheel-proof' || github.ref == 'refs/heads/work/ptsip-0.3.8-br16-athena') }}"
	pf, ok := workflow.Jobs[preflight]
	if !ok || pf.If != preflightCondition || pf.Needs.Kind != 0 || pf.RunsOn != "ubuntu-24.04-arm" ||
		len(pf.Permissions) != 1 || pf.Permissions["contents"] != "read" || len(pf.Steps) == 0 {
		t.Fatal("ARM64 preflight requires an isolated manual native runner with read-only repository access")
	}
	if input := workflow.On.Dispatch.Inputs["preflight_source_sha"]; input.Type != "string" || input.Default != "" {
		t.Fatal("ARM64 preflight requires its own explicit source SHA input")
	}
	if !strings.Contains(workflow.Jobs["mode-selection"].If, " && inputs.mode != '"+preflight+"'") {
		t.Fatal("ARM64 preflight must not enter legacy registered release selection")
	}
	pfGuard := pf.Steps[0]
	if pfGuard.Uses != "" || pfGuard.If != "" || pfGuard.Shell != "bash" ||
		pfGuard.Env["REQUESTED_MODE"] != "${{ inputs.mode }}" || pfGuard.Env["EXPECTED_SHA"] != "${{ inputs.preflight_source_sha }}" {
		t.Fatal("preflight guard must bind input and revision before execution")
	}
	if !strings.Contains(workflow.Jobs["mode-selection"].If, " && inputs.mode != '"+mode+"'") {
		t.Fatal("ARM64 ZIP must not enter legacy registered release selection")
	}
	if len(j.Steps) == 0 || j.Steps[0].Uses != "" || j.Steps[0].If != "" || j.Steps[0].Shell != "bash" {
		t.Fatal("route guard must be the first unconditional Bash step")
	}
	guard := j.Steps[0]
	if guard.Env["REQUESTED_MODE"] != "${{ inputs.mode }}" || guard.Env["EXPECTED_SHA"] != "${{ inputs.github_zip_source_sha }}" {
		t.Fatal("route and source inputs must be bound through environment variables")
	}
	const routePrefix = `set -euo pipefail
case "$GITHUB_REF" in
  'refs/heads/work/ptsip-0.3.8-wheel-proof'|'refs/heads/work/ptsip-0.3.8-br16-athena'|'refs/heads/main') ;;
  *) exit 1 ;;
esac
test "$REQUESTED_MODE" = 'developer-linux-arm64-github-zip'
[[ "$EXPECTED_SHA" =~ ^[0-9a-f]{40}$ ]]
test "$EXPECTED_SHA" = "$GITHUB_SHA"
`
	if !strings.HasPrefix(guard.Run, routePrefix) {
		t.Fatal("case-sensitive route and exact-SHA guards must precede native checks")
	}
	pfPrefix := strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(routePrefix, mode, preflight), "set -euo pipefail", "set -euxo pipefail"), "|'refs/heads/main'", "")
	if !strings.HasPrefix(pfGuard.Run, pfPrefix) || !strings.Contains(pfGuard.Run, `test "$RUNNER_ARCH" = ARM64`) ||
		!strings.Contains(pfGuard.Run, `test "$(uname -m)" = aarch64`) {
		t.Fatal("preflight must use equivalent case-sensitive ref, mode, SHA, and native guards")
	}
	// Execute the actual committed guard prefix, without native host or Product execution.
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Fatal("Bash is required for executable route verification: ", err)
	}
	const ref = "refs/heads/work/ptsip-0.3.8-wheel-proof"
	const athenaRef = "refs/heads/work/ptsip-0.3.8-br16-athena"
	sha := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name, ref, mode, expected, actual string
		want                              bool
	}{
		{"exact", ref, mode, sha, sha, true},
		{"athena_exact", athenaRef, mode, sha, sha, true},
		{"athena_ref_case", strings.ToUpper(athenaRef), mode, sha, sha, false},
		{"athena_wrong_sha", athenaRef, mode, sha, strings.Repeat("b", 40), false},
		{"athena_tag", "refs/tags/work/ptsip-0.3.8-br16-athena", mode, sha, sha, false},
		{"athena_suffix", athenaRef + "-other", mode, sha, sha, false},
		{"ref_case", strings.ToUpper(ref), mode, sha, sha, false},
		{"mode_case", ref, strings.ToUpper(mode), sha, sha, false},
		{"main_exact", "refs/heads/main", mode, sha, sha, true},
		{"main_wrong_sha", "refs/heads/main", mode, sha, strings.Repeat("b", 40), false},
		{"main_tag", "refs/tags/main", mode, sha, sha, false},
		{"main_ref_case", "refs/heads/MAIN", mode, sha, sha, false},
		{"other_ref", "refs/heads/unapproved", mode, sha, sha, false},
		{"tag", "refs/tags/work/ptsip-0.3.8-wheel-proof", mode, sha, sha, false},
		{"other_mode", ref, "developer-build-release-contracts", sha, sha, false},
		{"empty_mode", ref, "", sha, sha, false},
		{"shell_input", ref, mode + "; exit 0", sha, sha, false},
		{"wrong_sha", ref, mode, sha, strings.Repeat("b", 40), false},
		{"uppercase_sha", ref, mode, strings.ToUpper(sha), strings.ToUpper(sha), false},
		{"short_sha", ref, mode, "abc", "abc", false},
		{"empty_sha", ref, mode, "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.CommandContext(t.Context(), bash, "--noprofile", "--norc", "-c", guard.Run[:len(routePrefix)]+"printf 'ROUTE_ACCEPTED\\n'\n")
			cmd.Env = append(cmd.Environ(), "BASH_ENV=", "GITHUB_REF="+tc.ref, "REQUESTED_MODE="+tc.mode, "EXPECTED_SHA="+tc.expected, "GITHUB_SHA="+tc.actual)
			output, err := cmd.CombinedOutput()
			if tc.want {
				if err != nil || string(output) != "ROUTE_ACCEPTED\n" {
					t.Fatalf("exact route rejected: %v %q", err, output)
				}
			} else if exit, ok := err.(*exec.ExitError); !ok || exit.ExitCode() != 1 || len(output) != 0 {
				t.Fatalf("invalid route did not fail closed: %v %q", err, output)
			}
		})
	}
	var bound, checkout, goSetup, rustSetup, build, upload bool
	for _, s := range j.Steps {
		if strings.HasPrefix(s.Uses, "actions/download-artifact@") || s.Env["PTSIP_ENGINE_SOURCE_PROOF"] != "" || strings.Contains(s.Run, "PTSIP_ENGINE_SOURCE_PROOF") {
			t.Fatal("ARM64 ZIP must not depend on Wheel proof")
		}
		if s.Env["EXPECTED_SHA"] == "${{ inputs.github_zip_source_sha }}" &&
			strings.Contains(s.Run, `test "$EXPECTED_SHA" = "$GITHUB_SHA"`) && strings.Contains(s.Run, `test "$RUNNER_ARCH" = ARM64`) {
			bound = true
		}
		if strings.HasPrefix(s.Uses, "actions/checkout@") && s.With["ref"] == "${{ github.sha }}" && s.With["persist-credentials"] == "false" {
			checkout = bound
		}
		if strings.HasPrefix(s.Uses, "actions/setup-go@") && s.With["architecture"] == "arm64" && s.With["go-version-file"] == "developer/tests/build/go.mod" {
			goSetup = true
		}
		if strings.HasPrefix(s.Uses, "dtolnay/rust-toolchain@") && s.With["targets"] == "aarch64-unknown-linux-gnu" {
			rustSetup = true
		}
		if s.Env["PTSIP_NATIVE_BUILD_PLATFORM"] == "github" && s.Env["PTSIP_NATIVE_BUILD_REVISION"] == "${{ github.sha }}" &&
			s.Env["PTSIP_GITHUB_NATIVE_TARGET"] == "linux/arm64" && s.Env["PTSIP_NATIVE_BUILD_OUTPUT"] == "${{ runner.temp }}/github-linux-arm64-zip/artifacts" &&
			strings.Contains(s.Run, `test "$(git rev-parse HEAD)" = "$GITHUB_SHA"`) &&
			strings.Contains(s.Run, `test "$(go env GOOS)/$(go env GOARCH)" = linux/arm64`) &&
			strings.Contains(s.Run, "set -euo pipefail") &&
			strings.Contains(s.Run, "-run '^TestGitHubNativeBuildAndInstall$' ./verification") &&
			strings.Contains(s.Run, "--- PASS: TestGitHubNativeBuildAndInstall (") &&
			strings.Contains(s.Run, "sha256sum") {
			build = checkout && goSetup && rustSetup
		}
		if strings.HasPrefix(s.Uses, "actions/upload-artifact@") && s.If == "" &&
			s.With["path"] == "${{ runner.temp }}/github-linux-arm64-zip" && s.With["if-no-files-found"] == "error" {
			upload = build
		}
	}
	if !bound || !checkout || !goSetup || !rustSetup || !build || !upload {
		t.Fatalf("incomplete ARM64 ZIP executor: bound=%t checkout=%t go=%t rust=%t build=%t upload=%t", bound, checkout, goSetup, rustSetup, build, upload)
	}
}
