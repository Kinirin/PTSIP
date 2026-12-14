package router_test

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

// Keep the call boundary typed: neither platform accepts the other's producer
// handoff or independent verifier result, nor a shared serialized envelope.
var (
	_ func(string, github.NativePackageHandoff, github.VerifiedReleasePackage) (github.ReleasePreparation, error) = dispatch.PrepareGitHub
	_ func(string, pypi.WheelHandoff, pypi.IndependentlyCheckedWheel) (pypi.UploadPreview, error)                 = dispatch.PreparePyPI
)

func installPreparationFixture(t *testing.T, root, platform, config string) {
	t.Helper()
	testrepo.CopyFiles(t, testrepo.Open(root), ".github/release-config/"+platform+".schema.json")
	path := filepath.Join(testrepo.Root(t), "developer/tests/build", platform, "testdata", platform+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, config), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func githubPreparationFixture(t *testing.T, root string) (github.NativePackageHandoff, github.VerifiedReleasePackage) {
	t.Helper()
	installPreparationFixture(t, root, "github", github.ConfigPath)
	config, err := github.LoadConfig(root, github.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	const contents = "fixture-native-package"
	request := github.NativePackageRequest{Target: config.BuildInput().Targets[0], ArchiveFormat: "zip", SourceRevision: strings.Repeat("a", 40), Version: "0.3.8"}
	pkg := github.NativePackage{FileName: "fixture.zip", Target: request.Target, ArchiveFormat: request.ArchiveFormat,
		SourceRevision: request.SourceRevision, Version: request.Version, SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))}
	handoff, err := github.ValidateNativePackageOutput(request, pkg, strings.NewReader(contents))
	if err != nil {
		t.Fatal(err)
	}
	return handoff, github.VerifiedReleasePackage{Package: pkg, ByteCount: int64(len(contents)), CompositionPassed: true,
		InstallSmoke: map[string]bool{"fixture-native-start": true}}
}

func pypiPreparationFixture(t *testing.T, root string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel) {
	t.Helper()
	installPreparationFixture(t, root, "pypi", pypi.ConfigPath)
	config, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	const contents = "fixture-wheel-bytes"
	request := pypi.WheelProduction{Project: "PTSIP", Release: "0.3.8", GitCommit: strings.Repeat("b", 40), RequestedTag: config.BuildInput().Targets[0]}
	wheel := pypi.WheelFile{Filename: "ptsip-0.3.8-py3-none-win_amd64.whl", Compatibility: request.RequestedTag,
		Revision: request.GitCommit, Version: request.Release, BytesSHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))}
	handoff, err := pypi.ValidateWheelOutput(request, wheel, strings.NewReader(contents))
	if err != nil {
		t.Fatal(err)
	}
	return handoff, pypi.IndependentlyCheckedWheel{Wheel: wheel, MeasuredSize: int64(len(contents)), ContentsPassed: true,
		InstallResults: map[string]bool{"fixture-wheel-start": true}}
}

func writeInvalidPreparationConfig(t *testing.T, root, path string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, path), []byte("invalid settings"), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestPreparationInvocationIndependence(t *testing.T) {
	t.Run("github", func(t *testing.T) {
		root, route := routerFixture(t)
		handoff, evidence := githubPreparationFixture(t, root)
		want, err := github.DryRunRelease(root, github.ConfigPath, handoff, evidence)
		if err != nil || !want.BuildVerified || want.PublicationAction != "not_executed" || want.Admission.Code != "GITHUB_PUBLICATION_ADMISSION_PENDING" {
			t.Fatalf("invalid positive control: %+v %v", want, err)
		}
		check := func(t *testing.T) {
			t.Helper()
			got, err := dispatch.PrepareGitHub(root, handoff, evidence)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("GitHub preparation differs from owner: %+v %v", got, err)
			}
		}
		t.Run("other_config_and_evidence_absent", check)
		t.Run("other_config_invalid", func(t *testing.T) {
			writeInvalidPreparationConfig(t, root, pypi.ConfigPath)
			if _, err := dispatch.PreparePyPI(root, pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}); err == nil {
				t.Fatal("invalid PyPI control accepted")
			}
			check(t)
		})
		t.Run("other_verification_failed", func(t *testing.T) {
			other, failed := pypiPreparationFixture(t, root)
			failed.ContentsPassed = false
			if _, err := dispatch.PreparePyPI(root, other, failed); err == nil {
				t.Fatal("failed PyPI evidence control accepted")
			}
			check(t)
		})
		t.Run("other_route_invalid", func(t *testing.T) {
			changed := strings.Replace(route, "pypi.InspectDistribution", "github.CheckConfiguration", 1)
			if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			check(t)
		})
	})
	t.Run("pypi", func(t *testing.T) {
		root, route := routerFixture(t)
		handoff, evidence := pypiPreparationFixture(t, root)
		want, err := pypi.DryRunUpload(root, pypi.ConfigPath, handoff, evidence)
		if err != nil || want.Verification != "own-build-verified" || want.UploadPerformed || want.UnresolvedGateway.Kind != "upload-admission-unresolved" {
			t.Fatalf("invalid positive control: %+v %v", want, err)
		}
		check := func(t *testing.T) {
			t.Helper()
			got, err := dispatch.PreparePyPI(root, handoff, evidence)
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("PyPI preparation differs from owner: %+v %v", got, err)
			}
		}
		t.Run("other_config_and_evidence_absent", check)
		t.Run("other_config_invalid", func(t *testing.T) {
			writeInvalidPreparationConfig(t, root, github.ConfigPath)
			if _, err := dispatch.PrepareGitHub(root, github.NativePackageHandoff{}, github.VerifiedReleasePackage{}); err == nil {
				t.Fatal("invalid GitHub control accepted")
			}
			check(t)
		})
		t.Run("other_verification_failed", func(t *testing.T) {
			other, failed := githubPreparationFixture(t, root)
			failed.CompositionPassed = false
			if _, err := dispatch.PrepareGitHub(root, other, failed); err == nil {
				t.Fatal("failed GitHub evidence control accepted")
			}
			check(t)
		})
		t.Run("other_route_invalid", func(t *testing.T) {
			changed := strings.Replace(route, "github.CheckConfiguration", "pypi.InspectDistribution", 1)
			if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			check(t)
		})
	})
}

func TestPreparationInvocationPreservesOwnerFailures(t *testing.T) {
	t.Run("github", func(t *testing.T) {
		root, route := routerFixture(t)
		handoff, evidence := githubPreparationFixture(t, root)
		check := func(t *testing.T, handoff github.NativePackageHandoff, ev github.VerifiedReleasePackage) {
			t.Helper()
			want, ownerErr := github.DryRunRelease(root, github.ConfigPath, handoff, ev)
			got, err := dispatch.PrepareGitHub(root, handoff, ev)
			if ownerErr == nil || err == nil || !reflect.DeepEqual(err, ownerErr) || !reflect.DeepEqual(got, want) || got.BuildVerified {
				t.Fatalf("GitHub owner failure changed: got %+v %v, want %+v %v", got, err, want, ownerErr)
			}
		}
		t.Run("producer_only", func(t *testing.T) { check(t, handoff, github.VerifiedReleasePackage{}) })
		t.Run("missing_producer", func(t *testing.T) { check(t, github.NativePackageHandoff{}, evidence) })
		t.Run("mismatched_evidence", func(t *testing.T) { ev := evidence; ev.ByteCount++; check(t, handoff, ev) })
		t.Run("failed_verification", func(t *testing.T) { ev := evidence; ev.CompositionPassed = false; check(t, handoff, ev) })
		t.Run("failed_install", func(t *testing.T) {
			ev := evidence
			ev.InstallSmoke = map[string]bool{"fixture-native-start": false}
			check(t, handoff, ev)
		})
		t.Run("selected_config_invalid", func(t *testing.T) {
			writeInvalidPreparationConfig(t, root, github.ConfigPath)
			check(t, handoff, evidence)
			installPreparationFixture(t, root, "github", github.ConfigPath)
		})
		t.Run("cross_platform_route", func(t *testing.T) {
			changed := strings.Replace(route, github.ConfigPath, pypi.ConfigPath, 1)
			if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := dispatch.PrepareGitHub(root, handoff, evidence); err == nil || got.BuildVerified {
				t.Fatalf("wrong route accepted: %+v %v", got, err)
			}
		})
	})
	t.Run("pypi", func(t *testing.T) {
		root, route := routerFixture(t)
		handoff, evidence := pypiPreparationFixture(t, root)
		check := func(t *testing.T, handoff pypi.WheelHandoff, ev pypi.IndependentlyCheckedWheel) {
			t.Helper()
			want, ownerErr := pypi.DryRunUpload(root, pypi.ConfigPath, handoff, ev)
			got, err := dispatch.PreparePyPI(root, handoff, ev)
			if ownerErr == nil || err == nil || !reflect.DeepEqual(err, ownerErr) || !reflect.DeepEqual(got, want) || got.Verification != "" || got.UploadPerformed {
				t.Fatalf("PyPI owner failure changed: got %+v %v, want %+v %v", got, err, want, ownerErr)
			}
		}
		t.Run("producer_only", func(t *testing.T) { check(t, handoff, pypi.IndependentlyCheckedWheel{}) })
		t.Run("missing_producer", func(t *testing.T) { check(t, pypi.WheelHandoff{}, evidence) })
		t.Run("mismatched_evidence", func(t *testing.T) { ev := evidence; ev.MeasuredSize++; check(t, handoff, ev) })
		t.Run("failed_verification", func(t *testing.T) { ev := evidence; ev.ContentsPassed = false; check(t, handoff, ev) })
		t.Run("failed_install", func(t *testing.T) {
			ev := evidence
			ev.InstallResults = map[string]bool{"fixture-wheel-start": false}
			check(t, handoff, ev)
		})
		t.Run("selected_config_invalid", func(t *testing.T) {
			writeInvalidPreparationConfig(t, root, pypi.ConfigPath)
			check(t, handoff, evidence)
			installPreparationFixture(t, root, "pypi", pypi.ConfigPath)
		})
		t.Run("cross_platform_route", func(t *testing.T) {
			changed := strings.Replace(route, pypi.ConfigPath, github.ConfigPath, 1)
			if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			if got, err := dispatch.PreparePyPI(root, handoff, evidence); err == nil || got.Verification != "" || got.UploadPerformed {
				t.Fatalf("wrong route accepted: %+v %v", got, err)
			}
		})
	})
}
