package verification

import (
	"crypto/sha256"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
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
	root := testrepo.Root(t)
	requireCommittedReleaseConfig(t, root, source.Revision, github.ConfigPath)
	config, err := github.LoadConfig(root, github.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	settings := config.BuildInput()
	product, err := githubbuild.Build(t.Context(), source, settings, target, "zip", out)
	if err != nil {
		t.Fatal(err)
	}
	request, err := config.VerificationInput(product.Handoff)
	if err != nil {
		t.Fatal(err)
	}
	requireNativeSmokeChecks(t, checks, request.InstallSmokeKeys)
	t.Logf("artifact=%s sha256=%s source=%s", product.Path, request.Package.SHA256, source.Revision)
	selection := build.Composition{Excludes: settings.Composition.ExcludePaths}
	for _, ref := range settings.Composition.ResourceRefs {
		selection.Resources = append(selection.Resources, build.ResourceRef{Path: ref.Path, Pointer: ref.Pointer})
	}
	verified, err := GitHubInstalled(t.Context(), product.Path, request, source, selection)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("github archive and installed verification: %+v", verified)
	prepared, err := dispatch.PrepareGitHub(root, product.Handoff, verified)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.PublicationAction != "not_executed" || !prepared.BuildVerified || prepared.Package != product.Handoff.Package() {
		t.Fatalf("unexpected non-publishing GitHub preparation: %+v", prepared)
	}
	t.Logf("actual GitHub config and exact native artifact prepared, publication not executed: %+v", prepared)
	// The authenticated native artifact archive includes this existing log.
	// Emit the exact typed independent measurement, not reconstructed labels.
	raw, err := json.Marshal(verified)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("publisher-github-measurement=%s", raw)
}

// A prepared artifact is tied to a committed config for the same source.
// Merely supplying a config in a working directory never establishes this.
func requireCommittedReleaseConfig(t *testing.T, root, revision, path string) {
	t.Helper()
	for _, ref := range []string{path, strings.TrimSuffix(path, ".json") + ".schema.json"} {
		if err := exec.CommandContext(t.Context(), "git", "-C", root, "cat-file", "-e", revision+":"+ref).Run(); err != nil {
			t.Fatalf("operational configuration or schema absent at exact revision: %s", ref)
		}
		status, err := exec.CommandContext(t.Context(), "git", "-C", root, "status", "--porcelain", "--untracked-files=all", "--", ref).Output()
		if err != nil || len(status) != 0 {
			t.Fatalf("operational configuration or schema differs from checkout: %s", ref)
		}
	}
}

// The registered native verification obligations remain mandatory even if
// a changed operational configuration omits one of the checks.
func requireNativeSmokeChecks(t *testing.T, required, configured []string) {
	t.Helper()
	for _, check := range required {
		if !slices.Contains(configured, check) {
			t.Fatalf("operational configuration omits mandatory native check %s", check)
		}
	}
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
	root := testrepo.Root(t)
	requireCommittedReleaseConfig(t, root, source.Revision, pypi.ConfigPath)
	config, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	settings := config.BuildInput()
	product, err := pypibuild.Build(t.Context(), source, settings, target, out)
	if err != nil {
		t.Fatal(err)
	}
	request, err := config.VerificationInput(product.Handoff)
	if err != nil {
		t.Fatal(err)
	}
	requireNativeSmokeChecks(t, checks, request.InstallChecks)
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
	prepared, err := dispatch.PreparePyPI(root, product.Handoff, verified)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.UploadPerformed || prepared.Verification != "own-build-verified" || prepared.Candidate != product.Handoff.Wheel() {
		t.Fatalf("unexpected non-publishing PyPI preparation: %+v", prepared)
	}
	t.Logf("actual PyPI config and exact native artifact prepared, upload not performed: %+v", prepared)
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
