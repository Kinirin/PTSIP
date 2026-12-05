package verification

import (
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
	target := github.NativeTarget{OS: runtime.GOOS, Architecture: runtime.GOARCH}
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

func TestPyPINativeBuildAndInstall(t *testing.T) {
	source, out, checks := nativeSmokeInputs(t, "pypi")
	python := os.Getenv("PTSIP_NATIVE_BUILD_PYTHON")
	tag := os.Getenv("PTSIP_NATIVE_BUILD_WHEEL_TAG")
	if python == "" || tag == "" {
		t.Fatal("an exact Python interpreter and platform tag are required")
	}
	target := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: tag,
		NativeTarget: pypi.NativeTarget{OS: runtime.GOOS, Architecture: runtime.GOARCH}}
	settings := pypi.BuildInput{ProjectNameRef: "pyproject.toml#project.name", RequiresPythonRef: "pyproject.toml#project.requires-python",
		VersionSource: build.PackageVersionRef, Targets: []pypi.WheelTarget{target}}
	product, err := pypibuild.Build(t.Context(), source, settings, target, out)
	if err != nil {
		t.Fatal(err)
	}
	request := pypi.WheelVerificationInput{Wheel: product.Handoff.Wheel(), InstallChecks: checks}
	t.Logf("artifact=%s sha256=%s source=%s", product.Path, request.Wheel.BytesSHA256, source.Revision)
	verified, err := PyPIInstalled(t.Context(), product.Path, python, request, source, build.Composition{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("PyPI wheel and installed verification: %+v", verified)
}
