package releasecontroller

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	githubpublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pypipublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// PreviewSpec describes one isolated, non-publishing Publisher preview. It
// exercises the existing platform publisher dry-run path (boundary scope check,
// producer output validation, independent evidence consistency and the
// non-publishing Preview binding). It can never reach the publish binding.
type PreviewSpec struct {
	SchemaVersion string               `json:"schema_version"`
	Service       string               `json:"service"`
	Scope         boundary.ManualScope `json:"scope"`
	GitHub        *GitHubPreviewSpec   `json:"github,omitempty"`
	PyPI          *PyPIPreviewSpec     `json:"pypi,omitempty"`
}

type GitHubPreviewSpec struct {
	Target         github.NativeTarget   `json:"target"`
	ArchiveFormat  string                `json:"archive_format"`
	SourceRevision string                `json:"source_revision"`
	Version        string                `json:"version"`
	Candidate      github.NativePackage  `json:"candidate"`
	ContentsPath   string                `json:"contents_path"`
	Evidence       GitHubPreviewEvidence `json:"evidence"`
}

type GitHubPreviewEvidence struct {
	ByteCount         int64           `json:"byte_count"`
	CompositionPassed bool            `json:"composition_passed"`
	InstallSmoke      map[string]bool `json:"install_smoke"`
}

type PyPIPreviewSpec struct {
	Project      string              `json:"project"`
	Release      string              `json:"release"`
	GitCommit    string              `json:"git_commit"`
	RequestedTag pypi.WheelTarget    `json:"requested_tag"`
	Candidate    pypi.WheelFile      `json:"candidate"`
	ContentsPath string              `json:"contents_path"`
	Evidence     PyPIPreviewEvidence `json:"evidence"`
}

type PyPIPreviewEvidence struct {
	MeasuredSize   int64           `json:"measured_size"`
	ContentsPassed bool            `json:"contents_passed"`
	InstallResults map[string]bool `json:"install_results"`
}

// PublisherPreviewResult preserves the platform publisher result and records
// the isolated non-publishing nature of the preview.
type PublisherPreviewResult struct {
	SchemaVersion         string `json:"schema_version"`
	Service               string `json:"service"`
	Mode                  string `json:"mode"`
	PreviewExecuted       bool   `json:"preview_executed"`
	PublishExecuted       bool   `json:"publish_executed"`
	PublicationAuthorized bool   `json:"publication_authorized"`
	// ExecutorRoleDeclaration records the SELF_DECLARED executor role seen by
	// the preview. It grants no authority.
	ExecutorRoleDeclaration any    `json:"executor_role_declaration,omitempty"`
	Result                  any    `json:"result,omitempty"`
	Failure                 string `json:"failure,omitempty"`
}

func readPreviewContents(root, ref string) ([]byte, error) {
	path := ref
	if !filepath.IsAbs(ref) {
		path = filepath.Join(root, ref)
	}
	return os.ReadFile(path)
}

func digestOf(contents io.Reader) (string, int, error) {
	if contents == nil {
		return "", 0, fmt.Errorf("PUBLISHER_PREVIEW_BYTES_ABSENT")
	}
	raw, err := io.ReadAll(contents)
	if err != nil {
		return "", 0, err
	}
	return fmt.Sprintf("%x", sha256.Sum256(raw)), len(raw), nil
}

// PreviewGitHub runs the GitHub publisher in dry-run mode only. The Preview
// binding observes the checked candidate and its exact captured bytes; the
// Publish binding is intentionally nil and is unreachable in dry-run mode.
func PreviewGitHub(root string, spec PreviewSpec) (PublisherPreviewResult, error) {
	out := PublisherPreviewResult{SchemaVersion: "ptsip-publisher-preview/v1", Service: spec.Service, Mode: "dry-run", PublicationAuthorized: false, ExecutorRoleDeclaration: spec.Scope.RoleDeclaration()}
	if spec.GitHub == nil {
		return out, fmt.Errorf("GITHUB_PREVIEW_SPEC_ABSENT")
	}
	contents, err := readPreviewContents(root, spec.GitHub.ContentsPath)
	if err != nil {
		return out, err
	}
	request := github.NativePackageRequest{
		Target: spec.GitHub.Target, ArchiveFormat: spec.GitHub.ArchiveFormat,
		SourceRevision: spec.GitHub.SourceRevision, Version: spec.GitHub.Version,
	}
	evidence := github.VerifiedReleasePackage{
		Package: spec.GitHub.Candidate, ByteCount: spec.GitHub.Evidence.ByteCount,
		CompositionPassed: spec.GitHub.Evidence.CompositionPassed, InstallSmoke: spec.GitHub.Evidence.InstallSmoke,
	}
	binding := githubpublisher.ExecutionBinding{
		Preview: func(prepared github.ReleasePreparation, captured io.Reader) error {
			digest, size, err := digestOf(captured)
			if err != nil {
				return err
			}
			if digest != spec.GitHub.Candidate.SHA256 || size != len(contents) {
				return fmt.Errorf("GITHUB_PREVIEW_BYTES_MISMATCH: captured preview bytes differ from the checked candidate")
			}
			out.PreviewExecuted = true
			out.Result = prepared
			return nil
		},
		// Publish binding intentionally nil: dry-run never invokes it.
	}
	result, err := githubpublisher.RunWithBinding(root, "dry-run", spec.Scope, request, spec.GitHub.Candidate, bytes.NewReader(contents), evidence, binding)
	if err != nil {
		out.Failure = err.Error()
		return out, err
	}
	if !out.PreviewExecuted {
		out.Result = result
	}
	return out, nil
}

// PreviewPyPI runs the PyPI publisher in dry-run mode only.
func PreviewPyPI(root string, spec PreviewSpec) (PublisherPreviewResult, error) {
	out := PublisherPreviewResult{SchemaVersion: "ptsip-publisher-preview/v1", Service: spec.Service, Mode: "dry-run", PublicationAuthorized: false, ExecutorRoleDeclaration: spec.Scope.RoleDeclaration()}
	if spec.PyPI == nil {
		return out, fmt.Errorf("PYPI_PREVIEW_SPEC_ABSENT")
	}
	contents, err := readPreviewContents(root, spec.PyPI.ContentsPath)
	if err != nil {
		return out, err
	}
	request := pypi.WheelProduction{
		Project: spec.PyPI.Project, Release: spec.PyPI.Release,
		GitCommit: spec.PyPI.GitCommit, RequestedTag: spec.PyPI.RequestedTag,
	}
	evidence := pypi.IndependentlyCheckedWheel{
		Wheel: spec.PyPI.Candidate, MeasuredSize: spec.PyPI.Evidence.MeasuredSize,
		ContentsPassed: spec.PyPI.Evidence.ContentsPassed, InstallResults: spec.PyPI.Evidence.InstallResults,
	}
	binding := pypipublisher.ExecutionBinding{
		Preview: func(prepared pypi.UploadPreview, captured io.Reader) error {
			digest, size, err := digestOf(captured)
			if err != nil {
				return err
			}
			if digest != spec.PyPI.Candidate.BytesSHA256 || size != len(contents) {
				return fmt.Errorf("PYPI_PREVIEW_BYTES_MISMATCH: captured preview bytes differ from the checked candidate")
			}
			out.PreviewExecuted = true
			out.Result = prepared
			return nil
		},
	}
	result, err := pypipublisher.RunWithBinding(root, "dry-run", spec.Scope, request, spec.PyPI.Candidate, bytes.NewReader(contents), evidence, binding)
	if err != nil {
		out.Failure = err.Error()
		return out, err
	}
	if !out.PreviewExecuted {
		out.Result = result
	}
	return out, nil
}

// PreviewPublication dispatches the isolated non-publishing preview for the
// registered service. Unknown services fail closed.
func PreviewPublication(root string, spec PreviewSpec) (PublisherPreviewResult, error) {
	if spec.SchemaVersion != "ptsip-publisher-preview-spec/v1" {
		return PublisherPreviewResult{}, fmt.Errorf("UNREGISTERED_PREVIEW_SPEC")
	}
	switch spec.Service {
	case boundary.ServiceGitHub:
		return PreviewGitHub(root, spec)
	case boundary.ServicePyPI:
		return PreviewPyPI(root, spec)
	default:
		return PublisherPreviewResult{}, fmt.Errorf("UNREGISTERED_PREVIEW_SERVICE")
	}
}

// ReadPreviewSpec reads the preview request from the repository root.
func ReadPreviewSpec(root, ref string) (PreviewSpec, error) {
	var spec PreviewSpec
	if ref == "" {
		return spec, fmt.Errorf("PREVIEW_SPEC_REQUIRED")
	}
	path := ref
	if !filepath.IsAbs(ref) {
		path = filepath.Join(root, ref)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return spec, err
	}
	if err := json.Unmarshal(raw, &spec); err != nil {
		return spec, fmt.Errorf("PREVIEW_SPEC_INVALID: %w", err)
	}
	return spec, nil
}
