package releasecontroller

import (
	"bytes"
	"fmt"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// IndependentHistoryProducer reads only the producer/independent verification
// evidence of the selected artifact. It cannot claim a published event; the
// registered platform observer must separately authenticate actual publication.
func IndependentHistoryProducer(root, source, version string, selection IndependentSelection) (IndependentMaterialization, []byte, error) {
	return ObserveIndependentCandidate(root, source, version, selection, GitHubReleaseAPI, func(jobID int64) ([]byte, error) {
		return readRuntimeGH(root, 32*1024*1024, "--allow-escape-sequences", fmt.Sprintf("%s/jobs/%d/logs", provenanceRepo, jobID))
	}, func(id int64) ([]byte, error) {
		return readRuntimeGH(root, runtimeArchiveLimit, fmt.Sprintf("%s/artifacts/%d/zip", provenanceRepo, id))
	})
}

// GitHubHistoryProducer connects the authenticated current native producer to
// the existing platform History observer. Historical selectors outside the
// registered current producer route cannot be silently substituted.
func GitHubHistoryProducer(root, source, version, filename, digest string, selection IndependentSelection) (github.NativePackageHandoff, github.VerifiedReleasePackage, error) {
	var zero github.NativePackageHandoff
	var none github.VerifiedReleasePackage
	if selection.Service != boundary.ServiceGitHub {
		return zero, none, fmt.Errorf("unregistered GitHub source evidence")
	}
	result, raw, err := IndependentHistoryProducer(root, source, version, selection)
	if err != nil {
		return zero, none, err
	}
	g := result.Preview.GitHub
	if g == nil || g.Candidate.FileName != filename || g.Candidate.SHA256 != digest || result.PublicationAuthorized {
		return zero, none, fmt.Errorf("authenticated GitHub evidence differs")
	}
	request := github.NativePackageRequest{Target: g.Target, ArchiveFormat: g.ArchiveFormat, SourceRevision: g.SourceRevision, Version: g.Version}
	handoff, err := github.ValidateNativePackageOutput(request, g.Candidate, bytes.NewReader(raw))
	if err != nil {
		return zero, none, err
	}
	return handoff, github.VerifiedReleasePackage{Package: g.Candidate, ByteCount: g.Evidence.ByteCount, CompositionPassed: g.Evidence.CompositionPassed, InstallSmoke: g.Evidence.InstallSmoke}, nil
}

// PyPIHistoryProducer supplies the already independently authenticated producer
// and verifier bytes to the existing PyPI History observer callback.
func PyPIHistoryProducer(root, source, version, filename, digest string, selection IndependentSelection) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
	var zero pypi.WheelHandoff
	var none pypi.IndependentlyCheckedWheel
	if selection.Service != boundary.ServicePyPI {
		return zero, none, fmt.Errorf("unregistered PyPI source evidence")
	}
	result, raw, err := IndependentHistoryProducer(root, source, version, selection)
	if err != nil {
		return zero, none, err
	}
	p := result.Preview.PyPI
	if p == nil || p.Candidate.Filename != filename || p.Candidate.BytesSHA256 != digest || result.PublicationAuthorized {
		return zero, none, fmt.Errorf("authenticated PyPI evidence differs")
	}
	request := pypi.WheelProduction{Project: p.Project, Release: p.Release, GitCommit: p.GitCommit, RequestedTag: p.RequestedTag}
	handoff, err := pypi.ValidateWheelOutput(request, p.Candidate, bytes.NewReader(raw))
	if err != nil {
		return zero, none, err
	}
	return handoff, pypi.IndependentlyCheckedWheel{Wheel: p.Candidate, MeasuredSize: p.Evidence.MeasuredSize, ContentsPassed: p.Evidence.ContentsPassed, InstallResults: p.Evidence.InstallResults}, nil
}
