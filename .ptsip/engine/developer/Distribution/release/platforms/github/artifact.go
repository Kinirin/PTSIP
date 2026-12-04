package github

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/contractfile"
)

// NativePackage describes the build owner's candidate output.
type NativePackage struct {
	FileName       string       `json:"file_name"`
	Target         NativeTarget `json:"target"`
	ArchiveFormat  string       `json:"archive_format"`
	SourceRevision string       `json:"source_revision"`
	Version        string       `json:"version"`
	SHA256         string       `json:"sha256"`
}

type NativePackageRequest struct {
	Target         NativeTarget
	ArchiveFormat  string
	SourceRevision string
	Version        string
}

type PackageOutputCheck struct {
	ContentDigestMatched bool `json:"content_digest_matched"`
	SourceAndTargetMatch bool `json:"source_and_target_match"`
}

// NativePackageHandoff can be obtained only through the GitHub producer check.
// It proves the output contract coordinates and the digest of the supplied
// bytes. The independent verifier separately assesses package content and
// installed execution.
type NativePackageHandoff struct {
	candidate NativePackage
	check     PackageOutputCheck
	size      int64
}

func (handoff NativePackageHandoff) Package() NativePackage { return handoff.candidate }
func (handoff NativePackageHandoff) Size() int64            { return handoff.size }
func (handoff NativePackageHandoff) OutputCheck() PackageOutputCheck {
	return handoff.check
}

func ValidateNativePackageOutput(request NativePackageRequest, candidate NativePackage, contents io.Reader) (NativePackageHandoff, error) {
	if contents == nil || !contractfile.RelativePath(candidate.FileName) || strings.Contains(candidate.FileName, "/") ||
		(request.Target.OS != "windows" && request.Target.OS != "linux") || request.Target.Architecture == "" ||
		request.ArchiveFormat == "" || request.Version == "" || !gitRevision(request.SourceRevision) ||
		candidate.Target != request.Target || candidate.ArchiveFormat != request.ArchiveFormat ||
		candidate.SourceRevision != request.SourceRevision || candidate.Version != request.Version {
		return NativePackageHandoff{}, Failure{Code: "GITHUB_PACKAGE_COORDINATES_MISMATCH", Detail: "candidate does not match the native package build request"}
	}
	digest := sha256.New()
	count, err := io.Copy(digest, contents)
	if err != nil || count == 0 || hex.EncodeToString(digest.Sum(nil)) != candidate.SHA256 {
		return NativePackageHandoff{}, Failure{Code: "GITHUB_PACKAGE_DIGEST_MISMATCH", Detail: "candidate digest does not identify the supplied bytes"}
	}
	return NativePackageHandoff{candidate: candidate, check: PackageOutputCheck{true, true}, size: count}, nil
}

func gitRevision(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 20 && hex.EncodeToString(decoded) == value
}

type VerificationInput struct {
	Package          NativePackage
	BuilderCheck     PackageOutputCheck
	InstallSmokeKeys []string
}

func (c Config) VerificationInput(handoff NativePackageHandoff) (VerificationInput, error) {
	candidate := handoff.Package()
	check := handoff.OutputCheck()
	if !check.ContentDigestMatched || !check.SourceAndTargetMatch ||
		!slices.Contains(c.document.Build.Targets, candidate.Target) ||
		!slices.Contains(c.document.Build.ArtifactFormats, candidate.ArchiveFormat) {
		return VerificationInput{}, Failure{Code: "GITHUB_PACKAGE_HANDOFF_REJECTED", Detail: "no checked package for a configured GitHub target and archive format"}
	}
	return VerificationInput{candidate, check, slices.Clone(c.document.Verification.SmokeChecks)}, nil
}
