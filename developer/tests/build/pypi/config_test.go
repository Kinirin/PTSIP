package pypi_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func distributionFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	testrepo.CopyFiles(t, testrepo.Open(root), ".github/release-config/pypi.schema.json")
	raw, err := os.ReadFile("testdata/pypi.json")
	if err != nil {
		t.Fatal(err)
	}
	return root, string(raw)
}

func saveSettings(t *testing.T, root, settings string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, pypi.ConfigPath), []byte(settings), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPyPIIndependentSettingsContract(t *testing.T) {
	root, fixture := distributionFixture(t)
	saveSettings(t, root, fixture)
	config, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	input, query := config.BuildInput(), config.QueryInput()
	if input.ProjectNameRef != "pyproject.toml#project.name" || len(input.Targets) != 1 || query.APIBaseURL != "https://test.pypi.org" {
		t.Fatalf("projection lost a configured field: %+v %+v", input, query)
	}
	projected, err := json.Marshal([]any{input, query})
	if err != nil || strings.Contains(string(projected), "FIXTURE_PYPI_REF") {
		t.Fatal("upload authentication reached another responsibility")
	}
	if config.UploadInput().Authentication.SecretRef != "secrets.FIXTURE_PYPI_REF" {
		t.Fatal("upload projection lost its authentication reference")
	}
	if err := os.WriteFile(filepath.Join(root, ".github/release-config/github.json"), []byte("{invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if check := pypi.InspectDistribution(root, pypi.ConfigPath, "validate"); check.ExitCode() != 0 || check.Validation != "accepted" {
		t.Fatalf("PyPI validation depended on GitHub config: %+v", check)
	}
	if _, err := pypi.LoadConfig(root, ".github/release-config/github.json"); err == nil {
		t.Fatal("PyPI accepted GitHub config selection")
	}
	for _, operation := range []string{"build", "verify", "publish", "api"} {
		check := pypi.InspectDistribution(root, pypi.ConfigPath, operation)
		if check.Validation != "accepted" || check.OperationPerformed || check.ExitCode() == 0 {
			t.Fatalf("unexecuted PyPI %s was reported as execution success: %+v", operation, check)
		}
	}
	for _, mutation := range []struct{ name, old, revised string }{
		{"sdist only", `["wheel"]`, `["sdist"]`},
		{"sdist alongside wheel", `["wheel"]`, `["wheel", "sdist"]`},
		{"missing wheel targets", `"wheel_targets"`, `"unrecognized_targets"`},
		{"missing native target", `"native_target"`, `"other_target"`},
		{"macOS excluded", `"windows"`, `"macos"`},
		{"platform-independent tag", "win_amd64", "any"},
		{"mismatched platform", "win_amd64", "manylinux_2_17_x86_64"},
		{"mismatched architecture", "win_amd64", "win_arm64"},
		{"malformed tag", `"py3"`, `"p y3"`},
		{"wrong query index", "https://test.pypi.org", "https://pypi.org"},
		{"credential literal", "secrets.FIXTURE_PYPI_REF", "fixture-literal"},
		{"wrong platform field", `"composition": {`, `"release": {}, "composition": {`},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			saveSettings(t, root, strings.Replace(fixture, mutation.old, mutation.revised, 1))
			if check := pypi.InspectDistribution(root, pypi.ConfigPath, "validate"); check.ExitCode() == 0 || check.Validation != "rejected" {
				t.Fatalf("invalid PyPI settings accepted: %+v", check)
			}
		})
	}
	linux := strings.NewReplacer("windows", "linux", "win_amd64", "manylinux_2_17_x86_64.manylinux2014_x86_64").Replace(fixture)
	saveSettings(t, root, linux)
	if _, err := pypi.LoadConfig(root, pypi.ConfigPath); err != nil {
		t.Fatalf("matching compressed Linux tags were rejected: %v", err)
	}
}

func TestPyPIWheelProducerContractHandoff(t *testing.T) {
	root, fixture := distributionFixture(t)
	saveSettings(t, root, fixture)
	config, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	contents := "fixture-wheel-bytes"
	request := pypi.WheelProduction{
		Project: "PTSIP", Release: "0.3.8", GitCommit: strings.Repeat("b", 40),
		RequestedTag: config.BuildInput().Targets[0],
	}
	candidate := pypi.WheelFile{
		Filename: "ptsip-0.3.8-py3-none-win_amd64.whl", Compatibility: request.RequestedTag,
		Revision: request.GitCommit, Version: request.Release, BytesSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(contents))),
	}
	handoff, err := pypi.ValidateWheelOutput(request, candidate, strings.NewReader(contents))
	if err != nil {
		t.Fatal(err)
	}
	input, err := config.VerificationInput(handoff)
	if err != nil || input.Wheel != candidate || len(input.InstallChecks) != 1 {
		t.Fatalf("producer check did not preserve independent install verification: %+v %v", input, err)
	}
	if _, err := config.VerificationInput(pypi.WheelHandoff{}); err == nil {
		t.Fatal("unverified wheel reached the verification input")
	}
	if _, err := pypi.ValidateWheelOutput(request, candidate, strings.NewReader("different")); err == nil {
		t.Fatal("different bytes passed the wheel output check")
	}
	t.Run("offline upload preparation", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(root, ".github/release-config/github.json"), []byte("invalid GitHub settings"), 0600); err != nil {
			t.Fatal(err)
		}
		evidence := pypi.IndependentlyCheckedWheel{
			Wheel: candidate, MeasuredSize: int64(len(contents)), ContentsPassed: true,
			InstallResults: map[string]bool{"fixture-wheel-start": true},
		}
		preview, err := pypi.DryRunUpload(root, pypi.ConfigPath, handoff, evidence)
		if err != nil || preview.Candidate != candidate || preview.Index != "testpypi" || preview.Verification != "own-build-verified" ||
			preview.UploadPerformed || preview.UnresolvedGateway.Kind != "upload-admission-unresolved" {
			t.Fatalf("wrong preview or missing PyPI upload control: %+v %v", preview, err)
		}
		encoded, err := json.Marshal(preview)
		if err != nil || strings.Contains(string(encoded), "FIXTURE_PYPI_REF") {
			t.Fatalf("preview emitted a credential reference: %s, %v", encoded, err)
		}
		for _, change := range []struct {
			name   string
			mutate func(*pypi.IndependentlyCheckedWheel)
		}{
			{"wrong compatibility", func(ev *pypi.IndependentlyCheckedWheel) { ev.Wheel.Compatibility.ABITag = "abi3" }},
			{"wrong digest", func(ev *pypi.IndependentlyCheckedWheel) { ev.Wheel.BytesSHA256 = strings.Repeat("b", 64) }},
			{"wrong size", func(ev *pypi.IndependentlyCheckedWheel) { ev.MeasuredSize-- }},
			{"failed package checks", func(ev *pypi.IndependentlyCheckedWheel) { ev.ContentsPassed = false }},
			{"missing install smoke", func(ev *pypi.IndependentlyCheckedWheel) { ev.InstallResults = nil }},
			{"failed install smoke", func(ev *pypi.IndependentlyCheckedWheel) {
				ev.InstallResults = map[string]bool{"fixture-wheel-start": false}
			}},
		} {
			t.Run(change.name, func(t *testing.T) {
				altered := evidence
				change.mutate(&altered)
				if result, err := pypi.DryRunUpload(root, pypi.ConfigPath, handoff, altered); err == nil || result.Verification != "" {
					t.Fatalf("invalid PyPI Build evidence was accepted: %+v %v", result, err)
				}
			})
		}
	})
	candidate.Filename = strings.Replace(candidate.Filename, "win_amd64", "win_arm64", 1)
	if _, err := pypi.ValidateWheelOutput(request, candidate, strings.NewReader(contents)); err == nil {
		t.Fatal("different compatibility tag passed the wheel output check")
	}
}
