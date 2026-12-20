// Package publisher owns the independent PyPI Wheel candidate entrypoint.
// Its result and error contracts are the existing PyPI owner contracts.
package publisher

import (
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// Run validates supplied Wheel bytes and matching independent PyPI evidence.
// A dry run does not replace the fresh index observation, staged-Wheel checks,
// authenticated provenance, or complete target evidence. Publication mode
// invokes the existing common gate, which remains HOLD; no upload transport or
// credential resolution is registered here.
func Run(root, mode string, scope boundary.ManualScope, request pypi.WheelProduction, candidate pypi.WheelFile, contents io.Reader, evidence pypi.IndependentlyCheckedWheel) (pypi.UploadPreview, error) {
	if mode != "dry-run" && mode != "publish" {
		return pypi.UploadPreview{}, pypi.Issue{Kind: "unknown-distribution-operation", Message: "unrecognized PyPI publisher action"}
	}
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return pypi.UploadPreview{}, err
	}
	handoff, err := pypi.ValidateWheelOutput(request, candidate, contents)
	if err != nil {
		return pypi.UploadPreview{}, err
	}
	result, err := scope.PreviewPyPI(root, handoff, evidence)
	if err != nil {
		return pypi.UploadPreview{}, err
	}
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return pypi.UploadPreview{}, err
	}
	if mode == "publish" {
		if err := boundary.RequirePublication(root); err != nil {
			return result, err
		}
		return result, fmt.Errorf("PyPI publisher has no admitted external execution binding")
	}
	return result, nil
}
