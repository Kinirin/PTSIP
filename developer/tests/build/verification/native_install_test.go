package verification

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	pypi "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	githubbuild "github.com/Kinirin/PTSIP/developer/build/github"
	pypibuild "github.com/Kinirin/PTSIP/developer/build/pypi"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func nativeSmokeInputs(t *testing.T, platform string) (*build.Source, string, []string) {
	t.Helper()
	if os.Getenv("PTSIP_NATIVE_BUILD_PLATFORM") != platform {
		t.Skipf("explicitly select the %s exact-source build in PTSIP_NATIVE_BUILD_PLATFORM", platform)
	}
	revision := os.Getenv("PTSIP_NATIVE_BUILD_REVISION")
	commit, err := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD").Output()
	if err != nil || revision == "" || strings.TrimSpace(string(commit)) != revision {
		t.Fatalf("the selected full source revision must equal the current exact Git commit: %v", err)
	}
	source, err := build.OpenSource(t.Context(), ".", revision)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })
	out := os.Getenv("PTSIP_NATIVE_BUILD_OUTPUT")
	if out == "" {
		out = t.TempDir()
	} else if !filepath.IsAbs(out) {
		t.Fatal("PTSIP_NATIVE_BUILD_OUTPUT must identify an absolute artifact directory")
	}
	return source, out, []string{"installed-version", "official-engine-installation", "common-contract-lookup", "registered-profile-verification"}
}

func TestGitHubNativeBuildAndInstall(t *testing.T) {
	source, out, checks := nativeSmokeInputs(t, "github")
	// A ZIP build and installation must not require a Wheel receipt.
	t.Setenv("PTSIP_ENGINE_SOURCE_PROOF", "")
	t.Logf("GitHub ZIP proof input absent; source=%s", source.Revision)
	target := github.NativeTarget{OS: runtime.GOOS, Architecture: runtime.GOARCH}
	if expected := os.Getenv("PTSIP_GITHUB_NATIVE_TARGET"); expected != "" && expected != target.OS+"/"+target.Architecture {
		t.Fatalf("selected GitHub target %s differs from native test host %s/%s", expected, target.OS, target.Architecture)
	}
	t.Logf("GitHub native target=%s/%s", target.OS, target.Architecture)
	settings := github.BuildInput{
		VersionSource: build.PackageVersionRef, Targets: []github.NativeTarget{target}, ArtifactFormats: []string{"zip"},
	}
	product, err := githubbuild.Build(t.Context(), source, settings, target, "zip", out)
	if err != nil {
		t.Fatal(err)
	}
	request := github.VerificationInput{Package: product.Handoff.Package(), InstallSmokeKeys: checks}
	t.Logf("artifact=%s sha256=%s source=%s", product.Path, request.Package.SHA256, source.Revision)
	verified, err := GitHubInstalled(t.Context(), product.Path, request, source, build.Composition{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("github archive and installed verification: %+v", verified)
}

// Use the independent PyPI configuration fixture for the selected runner.
// Build and verification receive only their respective configuration fields.
func nativeWheelConfig(t *testing.T, target pypi.WheelTarget, checks []string) pypi.Config {
	t.Helper()
	root := t.TempDir()
	testrepo.CopyFiles(t, testrepo.Open(root), ".github/release-config/pypi.schema.json")
	raw, err := os.ReadFile("../pypi/testdata/pypi.json")
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	doc["wheel_targets"] = []pypi.WheelTarget{target}
	doc["verification"] = map[string][]string{"install_smoke_checks": checks}
	raw, err = json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, pypi.ConfigPath), raw, 0600); err != nil {
		t.Fatal(err)
	}
	config, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	return config
}

func TestPyPINativeBuildAndInstall(t *testing.T) {
	source, out, checks := nativeSmokeInputs(t, "pypi")
	// Consume the real receipt downloaded by the successful CI proof job.
	// Never synthesize a receipt in the native installation test.
	proof := os.Getenv("PTSIP_ENGINE_SOURCE_PROOF")
	if err := source.RequireWheelSourceProof(t.Context(), proof); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(proof)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("independent proof accepted for source=%s receipt_sha256=%x", source.Revision, sha256.Sum256(raw))
	python := os.Getenv("PTSIP_NATIVE_BUILD_PYTHON")
	tag := os.Getenv("PTSIP_NATIVE_BUILD_WHEEL_TAG")
	if python == "" || tag == "" {
		t.Fatal("an exact Python interpreter and platform tag are required")
	}
	target := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: tag,
		NativeTarget: pypi.NativeTarget{OS: runtime.GOOS, Architecture: runtime.GOARCH}}
	config := nativeWheelConfig(t, target, checks)
	settings := config.BuildInput()
	product, err := pypibuild.Build(t.Context(), source, settings, target, out)
	if err != nil {
		t.Fatal(err)
	}
	request, err := config.VerificationInput(product.Handoff)
	if err != nil {
		t.Fatal(err)
	}
	if request.Wheel.Revision != source.Revision {
		t.Fatalf("Wheel revision %s differs from proof-verified source %s", request.Wheel.Revision, source.Revision)
	}
	t.Logf("artifact=%s sha256=%s source=%s", product.Path, request.Wheel.BytesSHA256, source.Revision)
	selection := build.Composition{Excludes: settings.Composition.ExcludePaths}
	for _, ref := range settings.Composition.ResourceRefs {
		selection.Resources = append(selection.Resources, build.ResourceRef{Path: ref.Path, Pointer: ref.Pointer})
	}
	verified, err := PyPIInstalled(t.Context(), product.Path, python, request, source, selection)
	if err != nil {
		t.Fatal(err)
	}
	if err := config.CheckIndependentWheel(product.Handoff, verified); err != nil {
		t.Fatal(err)
	}
	if dir := os.Getenv("PTSIP_WHEEL_EVIDENCE_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		for name, report := range map[string]any{"producer.json": product, "independent.json": verified} {
			raw, err := json.MarshalIndent(report, "", "  ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, name), raw, 0644); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Logf("PyPI wheel and installed verification: %+v", verified)
}
