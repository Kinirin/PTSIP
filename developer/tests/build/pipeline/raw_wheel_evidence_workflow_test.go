package pipeline_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"gopkg.in/yaml.v3"
)

type wheelRetentionStep struct {
	Name, Uses, Run, Shell, If string
	ContinueOnError            string `yaml:"continue-on-error"`
	Env, With                  map[string]string
}

// Match the reviewed fail-closed guard as executable statements, not a command-name
// substring that could also occur in comments, incorrect algorithms or bypasses.
// Keep platform-specific algorithms/paths and the complete comparison/failure path.
const windowsWheelGuard = `$ErrorActionPreference = 'Stop'
$wheels = @(Get-ChildItem -LiteralPath (Join-Path $env:RUNNER_TEMP 'wheel-artifacts') -File -Filter '*.whl')
if ($wheels.Count -ne 1) { throw "Expected exactly one native Wheel" }
$digest = (Get-FileHash -LiteralPath $wheels[0].FullName -Algorithm SHA256).Hash.ToLowerInvariant()
$evidence = Join-Path $env:RUNNER_TEMP 'wheel-evidence'
$binding = "sha256=$digest source=$env:GITHUB_SHA"
if (-not (Select-String -LiteralPath (Join-Path $evidence 'native-install-test.log') -SimpleMatch $binding -Quiet)) {
  throw "Installed-test log does not bind exact Wheel bytes and source"
}
foreach ($name in @('producer.json','independent.json')) {
  $file = Get-Item -LiteralPath (Join-Path $evidence $name)
  if ($file.PSIsContainer -or $file.Length -le 0) { throw "Required measurement missing: $name" }
}
Write-Output $binding`

const linuxWheelGuard = `set -euo pipefail
shopt -s nullglob
wheels=("$RUNNER_TEMP/wheel-artifacts"/*.whl)
test "${#wheels[@]}" -eq 1
digest=$(sha256sum "${wheels[0]}")
digest=${digest%% *}
grep -F "sha256=$digest source=$GITHUB_SHA" "$RUNNER_TEMP/wheel-evidence/native-install-test.log"
test -s "$RUNNER_TEMP/wheel-evidence/producer.json"
test -s "$RUNNER_TEMP/wheel-evidence/independent.json"`

func loadWheelRetentionJobs(t *testing.T) map[string]struct{ Steps []wheelRetentionStep } {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(testrepo.Root(t), ".github", "workflows", "tooling-test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	var wf struct {
		Jobs map[string]struct{ Steps []wheelRetentionStep }
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	return wf.Jobs
}

func validateWheelRetention(target string, steps []wheelRetentionStep) error {
	build, guard, report, upload := -1, -1, -1, -1
	for i, s := range steps {
		// These steps must run only on success and may not tolerate an error.
		normal := s.If == "" && (s.ContinueOnError == "" || s.ContinueOnError == "false")
		if strings.Contains(s.Run, "go -C developer/tests/build test") && (s.Env["PTSIP_NATIVE_BUILD_OUTPUT"] != "" || strings.Contains(s.Run, "PTSIP_NATIVE_BUILD_OUTPUT=/wheel-artifacts")) {
			if build >= 0 || !normal {
				return fmt.Errorf("ambiguous or bypassable build step")
			}
			build = i
		}
		if s.Name == "Bind exact native Wheel bytes to the successful verification" {
			shell, expected := "bash", linuxWheelGuard
			if target == "windows-amd64" {
				shell, expected = "pwsh", windowsWheelGuard
			}
			if guard >= 0 || !normal || s.Shell != shell || strings.TrimSpace(s.Run) != expected {
				return fmt.Errorf("%s digest guard does not retain the reviewed fail-closed target/algorithm/comparison/report checks", target)
			}
			guard = i
		}
		if s.With["name"] == "wheel-verification-"+target+"-attempt-${{ github.run_attempt }}" {
			if report >= 0 || !normal || s.Uses != "actions/upload-artifact@v7" || s.With["path"] != "${{ runner.temp }}/wheel-evidence/*.json" || s.With["if-no-files-found"] != "error" {
				return fmt.Errorf("invalid or bypassable original report upload")
			}
			report = i
		}
		if s.With["name"] == "wheel-distribution-"+target+"-attempt-${{ github.run_attempt }}" {
			if upload >= 0 || !normal || s.Uses != "actions/upload-artifact@v7" || s.With["if-no-files-found"] != "error" || strings.TrimSpace(s.With["path"]) != "${{ runner.temp }}/wheel-artifacts/*.whl\n${{ runner.temp }}/wheel-evidence/native-install-test.log" {
				return fmt.Errorf("invalid or bypassable raw Wheel upload")
			}
			upload = i
		}
	}
	if build < 0 || guard <= build || report <= guard || upload <= guard {
		return fmt.Errorf("missing ordered raw bytes or original reports: %d %d %d %d", build, guard, report, upload)
	}
	return nil
}

func TestRawWheelEvidenceRetention(t *testing.T) {
	jobs := loadWheelRetentionJobs(t)
	for job, target := range map[string]string{"developer-windows-wheel-install": "windows-amd64", "developer-linux-wheel-install": "linux-amd64", "developer-linux-arm64-wheel-install": "linux-arm64"} {
		t.Run(target, func(t *testing.T) {
			j, ok := jobs[job]
			if !ok {
				t.Fatal("missing native Wheel job")
			}
			if err := validateWheelRetention(target, j.Steps); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRawWheelEvidenceRetentionRejectsRegression(t *testing.T) {
	jobs := loadWheelRetentionJobs(t)
	for _, tc := range []struct{ target, job, name, old, new string }{
		{"windows-amd64", "developer-windows-wheel-install", "wrong-algorithm", "-Algorithm SHA256", "-Algorithm SHA1"},
		{"windows-amd64", "developer-windows-wheel-install", "wrong-target", "$wheels[0].FullName", "$evidence"},
		{"windows-amd64", "developer-windows-wheel-install", "wrong-source", "source=$env:GITHUB_SHA", "source=unknown"},
		{"windows-amd64", "developer-windows-wheel-install", "ignore-mismatch", "throw \"Installed-test log does not bind exact Wheel bytes and source\"", "Write-Output 'ignored'"},
		{"windows-amd64", "developer-windows-wheel-install", "missing-measurement", "'producer.json','independent.json'", "'producer.json'"},
		{"linux-amd64", "developer-linux-wheel-install", "wrong-algorithm", "sha256sum", "sha1sum"},
		{"linux-amd64", "developer-linux-wheel-install", "ignore-mismatch", "grep -F", "echo"},
		{"linux-arm64", "developer-linux-arm64-wheel-install", "missing-measurement", "test -s \"$RUNNER_TEMP/wheel-evidence/independent.json\"", "true"},
	} {
		t.Run(tc.target+"/"+tc.name, func(t *testing.T) {
			steps := append([]wheelRetentionStep(nil), jobs[tc.job].Steps...)
			changed := false
			for i := range steps {
				if steps[i].Name == "Bind exact native Wheel bytes to the successful verification" {
					before := steps[i].Run
					steps[i].Run = strings.Replace(before, tc.old, tc.new, 1)
					changed = before != steps[i].Run
				}
			}
			if !changed {
				t.Fatal("negative case did not mutate guard")
			}
			if validateWheelRetention(tc.target, steps) == nil {
				t.Fatal("accepted defective guard")
			}
		})
	}
	for _, name := range []string{"continue-on-error", "upload-always", "report-before-guard"} {
		t.Run(name, func(t *testing.T) {
			steps := append([]wheelRetentionStep(nil), jobs["developer-windows-wheel-install"].Steps...)
			guard, report := -1, -1
			for i, s := range steps {
				if s.Name == "Bind exact native Wheel bytes to the successful verification" {
					guard = i
				}
				if s.Name == "Preserve producer and independent Wheel measurements" {
					report = i
				}
			}
			if guard < 0 || report < 0 {
				t.Fatal("fixture missing")
			}
			switch name {
			case "continue-on-error":
				steps[guard].ContinueOnError = "true"
			case "upload-always":
				steps[report].If = "always()"
			case "report-before-guard":
				steps[guard], steps[report] = steps[report], steps[guard]
			}
			if validateWheelRetention("windows-amd64", steps) == nil {
				t.Fatal("accepted bypassed guard or report")
			}
		})
	}
}

// Temporary release 0.3.8 execution workaround, not a provenance acceptance rule.
// Remove this check together with the delay after exact step log extraction is available.
func TestWheelUploadTimingWorkaround(t *testing.T) {
	jobs := loadWheelRetentionJobs(t)
	for job, target := range map[string]string{"developer-windows-wheel-install": "windows-amd64", "developer-linux-wheel-install": "linux-amd64", "developer-linux-arm64-wheel-install": "linux-arm64"} {
		t.Run(target, func(t *testing.T) {
			steps := jobs[job].Steps
			report, delay, upload := -1, -1, -1
			for i, s := range steps {
				switch s.Name {
				case "Preserve producer and independent Wheel measurements":
					report = i
				case "Separate Wheel upload log windows (temporary)":
					shell, run := "bash", "sleep 3"
					if target == "windows-amd64" {
						shell, run = "pwsh", "Start-Sleep -Seconds 3"
					}
					if delay >= 0 || s.Shell != shell || strings.TrimSpace(s.Run) != run || s.If != "" || (s.ContinueOnError != "" && s.ContinueOnError != "false") {
						t.Fatal("temporary log-window separation missing or bypassable")
					}
					delay = i
				case "Preserve exact verified Wheel bytes":
					upload = i
				}
			}
			if report < 0 || delay != report+1 || upload != delay+1 {
				t.Fatalf("expected report, delay, raw upload in order: %d %d %d", report, delay, upload)
			}
		})
	}
}
