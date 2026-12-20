// Package publisher owns the independent PyPI Wheel candidate entrypoint.
// Its result and error contracts are the existing PyPI owner contracts.
package publisher

import (
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// Run preserves the verified entrypoint with no production upload transport.
func Run(root, mode string, scope boundary.ManualScope, request pypi.WheelProduction, candidate pypi.WheelFile, contents io.Reader, evidence pypi.IndependentlyCheckedWheel) (pypi.UploadPreview, error) {
	return RunWithBinding(root, mode, scope, request, candidate, contents, evidence, ExecutionBinding{})
}
