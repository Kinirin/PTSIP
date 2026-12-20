package router_test

import (
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	githubpublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pypipublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher"
)

// These tests use observers and counting transports only. The effective G04
// publication gate remains HOLD and no external transport is reachable.
func TestPublisherBindingGitHub(t *testing.T) {
	for _, tc := range []struct {
		name, mode, bytes string
		breakOther        bool
		wantPreview       bool
	}{
		{name: "own_preview_only", mode: "dry-run", bytes: "fixture-native-package", wantPreview: true},
		{name: "other_platform_failure_independent", mode: "dry-run", bytes: "fixture-native-package", breakOther: true, wantPreview: true},
		{name: "held_publish_transport_not_called", mode: "publish", bytes: "fixture-native-package"},
		{name: "tampered_bytes_transport_not_called", mode: "publish", bytes: "tampered"},
		{name: "tampered_preview_not_called", mode: "dry-run", bytes: "tampered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := publisherFixture(t)
			_, evidence := githubPreparationFixture(t, root)
			candidate := evidence.Package
			req := github.NativePackageRequest{Target: candidate.Target, ArchiveFormat: candidate.ArchiveFormat, SourceRevision: candidate.SourceRevision, Version: candidate.Version}
			if tc.breakOther {
				writeInvalidPreparationConfig(t, root, pypi.ConfigPath)
			}
			previewCalls, publishCalls := 0, 0
			binding := githubpublisher.ExecutionBinding{
				Preview: func(out github.ReleasePreparation) error {
					previewCalls++
					if out.Package != candidate || out.PublicationAction != "not_executed" {
						t.Fatalf("GitHub binding received a different/unpublished candidate: %+v", out)
					}
					return nil
				},
				Publish: func(out github.ReleasePreparation) (github.ReleasePreparation, error) {
					publishCalls++
					return out, nil
				},
			}
			out, err := githubpublisher.RunWithBinding(root, tc.mode, publisherScope(candidate.SourceRevision), req, candidate, strings.NewReader(tc.bytes), evidence, binding)
			if tc.wantPreview {
				assertGitHubPreview(t, out, err)
				if previewCalls != 1 {
					t.Fatalf("GitHub dry-run binding count = %d, want 1", previewCalls)
				}
			} else {
				if err == nil {
					t.Fatalf("GitHub request was not rejected: %+v", out)
				}
				if previewCalls != 0 {
					t.Fatalf("rejected GitHub request reached preview binding: %d", previewCalls)
				}
				if tc.mode == "publish" && tc.bytes == "fixture-native-package" && !strings.Contains(err.Error(), "G04 plan=HOLD") {
					t.Fatalf("GitHub publication bypassed expected admission hold: %v", err)
				}
			}
			if publishCalls != 0 {
				t.Fatalf("held/rejected GitHub request reached publishing transport: %d", publishCalls)
			}
		})
	}
}

func TestPublisherBindingPyPI(t *testing.T) {
	for _, tc := range []struct {
		name, mode, bytes string
		breakOther        bool
		wantPreview       bool
	}{
		{name: "own_preview_only", mode: "dry-run", bytes: "fixture-wheel-bytes", wantPreview: true},
		{name: "other_platform_failure_independent", mode: "dry-run", bytes: "fixture-wheel-bytes", breakOther: true, wantPreview: true},
		{name: "held_publish_transport_not_called", mode: "publish", bytes: "fixture-wheel-bytes"},
		{name: "tampered_bytes_transport_not_called", mode: "publish", bytes: "tampered"},
		{name: "tampered_preview_not_called", mode: "dry-run", bytes: "tampered"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, _ := publisherFixture(t)
			_, evidence := pypiPreparationFixture(t, root)
			candidate := evidence.Wheel
			req := pypi.WheelProduction{Project: "PTSIP", Release: candidate.Version, GitCommit: candidate.Revision, RequestedTag: candidate.Compatibility}
			replacePublisherFile(t, root, pypi.ConfigPath, "testpypi", "pypi")
			replacePublisherFile(t, root, pypi.ConfigPath, "test.pypi.org", "pypi.org")
			if tc.breakOther {
				writeInvalidPreparationConfig(t, root, github.ConfigPath)
			}
			previewCalls, publishCalls := 0, 0
			binding := pypipublisher.ExecutionBinding{
				Preview: func(out pypi.UploadPreview) error {
					previewCalls++
					if out.Candidate != candidate || out.UploadPerformed {
						t.Fatalf("PyPI binding received a different/uploaded candidate: %+v", out)
					}
					return nil
				},
				Publish: func(out pypi.UploadPreview) (pypi.UploadPreview, error) {
					publishCalls++
					return out, nil
				},
			}
			out, err := pypipublisher.RunWithBinding(root, tc.mode, publisherScope(candidate.Revision), req, candidate, strings.NewReader(tc.bytes), evidence, binding)
			if tc.wantPreview {
				assertPyPIPreview(t, out, err)
				if previewCalls != 1 {
					t.Fatalf("PyPI dry-run binding count = %d, want 1", previewCalls)
				}
			} else {
				if err == nil {
					t.Fatalf("PyPI request was not rejected: %+v", out)
				}
				if previewCalls != 0 {
					t.Fatalf("rejected PyPI request reached preview binding: %d", previewCalls)
				}
				if tc.mode == "publish" && tc.bytes == "fixture-wheel-bytes" && !strings.Contains(err.Error(), "G04 plan=HOLD") {
					t.Fatalf("PyPI publication bypassed expected admission hold: %v", err)
				}
			}
			if publishCalls != 0 {
				t.Fatalf("held/rejected PyPI request reached publishing transport: %d", publishCalls)
			}
		})
	}
}
