package github_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func configFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	testrepo.CopyFiles(t, testrepo.Open(root), ".github/release-config/github.schema.json")
	raw, err := os.ReadFile("testdata/github.json")
	if err != nil {
		t.Fatal(err)
	}
	return root, string(raw)
}

func writeConfig(t *testing.T, root, contents string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, github.ConfigPath), []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestGitHubConfigContract(t *testing.T) {
	root, fixture := configFixture(t)
	writeConfig(t, root, fixture)
	config, err := github.LoadConfig(root, github.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	build := config.BuildInput()
	query := config.QueryInput()
	if build.VersionSource != "src/VERSION#package.version" || len(build.Targets) != 1 || query.Repository.Repo != "PTSIP" {
		t.Fatalf("input projection lost a configured field: %+v %+v", build, query)
	}
	transferred, err := json.Marshal([]any{build, query})
	if err != nil || strings.Contains(string(transferred), "FIXTURE_GITHUB_REF") {
		t.Fatal("irrelevant inputs received publication authentication")
	}
	if config.PublicationInput().CredentialRef != "secrets.FIXTURE_GITHUB_REF" {
		t.Fatal("publication projection lost its secret reference")
	}
	if err := os.WriteFile(filepath.Join(root, ".github/release-config/pypi.json"), []byte("{invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	if check := github.CheckConfiguration(root, github.ConfigPath, "validate"); check.ExitCode() != 0 || !check.ConfigurationValid {
		t.Fatalf("GitHub validation depended on PyPI config: %+v", check)
	}
	if _, err := github.LoadConfig(root, ".github/release-config/pypi.json"); err == nil {
		t.Fatal("GitHub accepted PyPI config selection")
	}
	for _, operation := range []string{"build", "verify", "publish", "api"} {
		check := github.CheckConfiguration(root, github.ConfigPath, operation)
		if !check.ConfigurationValid || check.ReleaseAction != "not_executed" || check.ExitCode() == 0 {
			t.Fatalf("unexecuted GitHub %s was reported as execution success: %+v", operation, check)
		}
	}
	for _, mutation := range []struct{ name, old, revised string }{
		{"missing required", `"repo": "PTSIP"`, `"extra": "PTSIP"`},
		{"credential literal", "secrets.FIXTURE_GITHUB_REF", "fixture-literal"},
		{"unsupported OS", `"windows"`, `"macos"`},
		{"resource escape", "src/ptsip/engines/index.json", "../outside.json"},
		{"resource drive path", "src/ptsip/engines/index.json", "C:/outside.json"},
		{"invalid date", "2022-11-28", "2022-02-30"},
		{"duplicate field", `"owner": "Kinirin"`, `"owner": "Kinirin", "owner": "Kinirin"`},
		{"wrong platform field", `"build": {`, `"distributions": ["wheel"], "build": {`},
	} {
		t.Run(mutation.name, func(t *testing.T) {
			writeConfig(t, root, strings.Replace(fixture, mutation.old, mutation.revised, 1))
			if check := github.CheckConfiguration(root, github.ConfigPath, "validate"); check.ExitCode() == 0 || check.ConfigurationValid {
				t.Fatalf("invalid GitHub config accepted: %+v", check)
			}
		})
	}
}

func TestGitHubProducerContractHandoff(t *testing.T) {
	root, fixture := configFixture(t)
	writeConfig(t, root, fixture)
	config, err := github.LoadConfig(root, github.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	artifactBytes := "fixture-native-package"
	build := config.BuildInput()
	request := github.NativePackageRequest{Target: build.Targets[0], ArchiveFormat: "zip", SourceRevision: strings.Repeat("a", 40), Version: "0.3.8"}
	pkg := github.NativePackage{
		FileName: "fixture.zip", Target: request.Target, ArchiveFormat: request.ArchiveFormat,
		SourceRevision: request.SourceRevision, Version: request.Version, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(artifactBytes))),
	}
	handoff, err := github.ValidateNativePackageOutput(request, pkg, strings.NewReader(artifactBytes))
	if err != nil {
		t.Fatal(err)
	}
	input, err := config.VerificationInput(handoff)
	if err != nil || input.Package != pkg || len(input.InstallSmokeKeys) != 1 {
		t.Fatalf("producer check did not preserve independent verification inputs: %+v %v", input, err)
	}
	if _, err := config.VerificationInput(github.NativePackageHandoff{}); err == nil {
		t.Fatal("unvalidated package reached verification input")
	}
	if _, err := github.ValidateNativePackageOutput(request, pkg, strings.NewReader("different")); err == nil {
		t.Fatal("different bytes passed the builder output check")
	}
	t.Run("non-publishing preparation", func(t *testing.T) {
		if err := os.WriteFile(filepath.Join(root, ".github/release-config/pypi.json"), []byte("invalid PyPI settings"), 0600); err != nil {
			t.Fatal(err)
		}
		evidence := github.VerifiedReleasePackage{
			Package: pkg, ByteCount: int64(len(artifactBytes)), CompositionPassed: true,
			InstallSmoke: map[string]bool{"fixture-native-start": true},
		}
		preview, err := github.DryRunRelease(root, github.ConfigPath, handoff, evidence)
		if err != nil || !preview.BuildVerified || preview.Package != pkg || preview.Repository != config.QueryInput().Repository ||
			preview.PublicationAction != "not_executed" || preview.Admission.Code != "GITHUB_PUBLICATION_ADMISSION_PENDING" {
			t.Fatalf("wrong GitHub preview or missing admission check: %+v %v", preview, err)
		}
		encoded, err := json.Marshal(preview)
		if err != nil || strings.Contains(string(encoded), "FIXTURE_GITHUB_REF") {
			t.Fatalf("preview emitted a credential reference: %s, %v", encoded, err)
		}
		for _, change := range []struct {
			name   string
			mutate func(*github.VerifiedReleasePackage)
		}{
			{"wrong revision", func(ev *github.VerifiedReleasePackage) { ev.Package.SourceRevision = strings.Repeat("b", 40) }},
			{"wrong digest", func(ev *github.VerifiedReleasePackage) { ev.Package.SHA256 = strings.Repeat("b", 64) }},
			{"wrong size", func(ev *github.VerifiedReleasePackage) { ev.ByteCount++ }},
			{"failed composition", func(ev *github.VerifiedReleasePackage) { ev.CompositionPassed = false }},
			{"missing install smoke", func(ev *github.VerifiedReleasePackage) { ev.InstallSmoke = nil }},
			{"failed install smoke", func(ev *github.VerifiedReleasePackage) {
				ev.InstallSmoke = map[string]bool{"fixture-native-start": false}
			}},
		} {
			t.Run(change.name, func(t *testing.T) {
				altered := evidence
				change.mutate(&altered)
				if result, err := github.DryRunRelease(root, github.ConfigPath, handoff, altered); err == nil || result.BuildVerified {
					t.Fatalf("invalid GitHub Build evidence was accepted: %+v %v", result, err)
				}
			})
		}
	})
	pkg.Version = "0.3.9"
	if _, err := github.ValidateNativePackageOutput(request, pkg, strings.NewReader(artifactBytes)); err == nil {
		t.Fatal("different artifact identity passed the builder output check")
	}
}
