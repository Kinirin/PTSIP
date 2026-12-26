package router_test

import (
	"errors"
	"io"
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
		readFailure       bool
		invalidSize       bool
		previewError      bool
	}{
		{name: "own_preview_only", mode: "dry-run", bytes: "fixture-native-package", wantPreview: true},
		{name: "other_platform_failure_independent", mode: "dry-run", bytes: "fixture-native-package", breakOther: true, wantPreview: true},
		{name: "held_publish_transport_not_called", mode: "publish", bytes: "fixture-native-package"},
		{name: "preview_error_propagates", mode: "dry-run", bytes: "fixture-native-package", wantPreview: true, previewError: true},
		{name: "same_size_wrong_digest", mode: "dry-run", bytes: strings.Repeat("x", len("fixture-native-package"))},
		{name: "overlong_stream", mode: "dry-run", bytes: "fixture-native-packagex"},
		{name: "empty_stream", mode: "dry-run"},
		{name: "read_error_after_exact_bytes", mode: "dry-run", bytes: "fixture-native-package", readFailure: true},
		{name: "invalid_independent_size", mode: "dry-run", bytes: "fixture-native-package", invalidSize: true},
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
				Preview: func(out github.ReleasePreparation, contents io.Reader) error {
					previewCalls++
					assertPublisherBytes(t, contents, tc.bytes)
					if out.Package != candidate || out.PublicationAction != "not_executed" {
						t.Fatalf("GitHub binding received a different/unpublished candidate: %+v", out)
					}
					if tc.previewError {
						return errPublisherPreview
					}
					return nil
				},
				Publish: func(out github.ReleasePreparation, _ io.Reader) (github.ReleasePreparation, error) {
					publishCalls++
					return out, nil
				},
			}
			// Expose only Read, as with a non-seekable transport input.
			var contents io.Reader = struct{ io.Reader }{strings.NewReader(tc.bytes)}
			if tc.readFailure {
				contents = io.MultiReader(contents, publisherReadFailure{})
			}
			if tc.invalidSize {
				evidence.ByteCount = 0
			}
			out, err := githubpublisher.RunWithBinding(root, tc.mode, publisherScope(candidate.SourceRevision), req, candidate, contents, evidence, binding)
			if tc.wantPreview {
				if tc.previewError {
					if !errors.Is(err, errPublisherPreview) {
						t.Fatalf("GitHub preview callback error lost: %v", err)
					}
					assertGitHubPreview(t, out, nil)
				} else {
					assertGitHubPreview(t, out, err)
				}
				if previewCalls != 1 {
					t.Fatalf("GitHub dry-run binding count = %d, want 1", previewCalls)
				}
			} else {
				if err == nil {
					t.Fatalf("GitHub request was not rejected: %+v", out)
				}
				if tc.invalidSize {
					var failure github.Failure
					if !errors.As(err, &failure) || failure.Code != "GITHUB_BUILD_EVIDENCE_MISMATCH" {
						t.Fatalf("independent measurement error lost: %v", err)
					}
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
		readFailure       bool
		invalidSize       bool
		previewError      bool
	}{
		{name: "own_preview_only", mode: "dry-run", bytes: "fixture-wheel-bytes", wantPreview: true},
		{name: "other_platform_failure_independent", mode: "dry-run", bytes: "fixture-wheel-bytes", breakOther: true, wantPreview: true},
		{name: "held_publish_transport_not_called", mode: "publish", bytes: "fixture-wheel-bytes"},
		{name: "preview_error_propagates", mode: "dry-run", bytes: "fixture-wheel-bytes", wantPreview: true, previewError: true},
		{name: "same_size_wrong_digest", mode: "dry-run", bytes: strings.Repeat("x", len("fixture-wheel-bytes"))},
		{name: "overlong_stream", mode: "dry-run", bytes: "fixture-wheel-bytesx"},
		{name: "empty_stream", mode: "dry-run"},
		{name: "read_error_after_exact_bytes", mode: "dry-run", bytes: "fixture-wheel-bytes", readFailure: true},
		{name: "invalid_independent_size", mode: "dry-run", bytes: "fixture-wheel-bytes", invalidSize: true},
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
				Preview: func(out pypi.UploadPreview, contents io.Reader) error {
					previewCalls++
					assertPublisherBytes(t, contents, tc.bytes)
					if out.Candidate != candidate || out.UploadPerformed {
						t.Fatalf("PyPI binding received a different/uploaded candidate: %+v", out)
					}
					if tc.previewError {
						return errPublisherPreview
					}
					return nil
				},
				Publish: func(out pypi.UploadPreview, _ io.Reader) (pypi.UploadPreview, error) {
					publishCalls++
					return out, nil
				},
			}
			// Expose only Read, as with a non-seekable transport input.
			var contents io.Reader = struct{ io.Reader }{strings.NewReader(tc.bytes)}
			if tc.readFailure {
				contents = io.MultiReader(contents, publisherReadFailure{})
			}
			if tc.invalidSize {
				evidence.MeasuredSize = 0
			}
			out, err := pypipublisher.RunWithBinding(root, tc.mode, publisherScope(candidate.Revision), req, candidate, contents, evidence, binding)
			if tc.wantPreview {
				if tc.previewError {
					if !errors.Is(err, errPublisherPreview) {
						t.Fatalf("PyPI preview callback error lost: %v", err)
					}
					assertPyPIPreview(t, out, nil)
				} else {
					assertPyPIPreview(t, out, err)
				}
				if previewCalls != 1 {
					t.Fatalf("PyPI dry-run binding count = %d, want 1", previewCalls)
				}
			} else {
				if err == nil {
					t.Fatalf("PyPI request was not rejected: %+v", out)
				}
				if tc.invalidSize {
					var failure pypi.Issue
					if !errors.As(err, &failure) || failure.Kind != "wheel-verification-mismatch" {
						t.Fatalf("independent measurement error lost: %v", err)
					}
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

// The callback must see the exact bytes from offset zero, not a consumed
// producer stream or a mutable path/file handle.
func assertPublisherBytes(t *testing.T, contents io.Reader, expected string) {
	t.Helper()
	if contents == nil {
		t.Fatal("publisher callback did not receive candidate bytes")
	}
	if _, ok := contents.(io.Writer); ok {
		t.Fatal("publisher callback received a writable stream")
	}
	if _, ok := contents.(interface{ Name() string }); ok {
		t.Fatal("publisher callback received a source path")
	}
	got, err := io.ReadAll(contents)
	if err != nil || string(got) != expected {
		t.Fatalf("publisher callback bytes = %q, error = %v, want %q", got, err, expected)
	}
}

var errPublisherPreview = errors.New("fixture preview failed")

type publisherReadFailure struct{}

func (publisherReadFailure) Read([]byte) (int, error) {
	return 0, errors.New("fixture stream failed after expected bytes")
}
