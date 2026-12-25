// Package publisher owns the independent GitHub ZIP candidate entrypoint.
// Its result and error contracts are the existing GitHub owner contracts.
package publisher

import (
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// Run keeps the verified public entrypoint and has no transport by default.
// Publication remains HOLD; RunWithBinding may receive a platform-local
// transport only after the common admission gate allows publication.
func Run(root, mode string, scope boundary.ManualScope, request github.NativePackageRequest, candidate github.NativePackage, contents io.Reader, evidence github.VerifiedReleasePackage) (github.ReleasePreparation, error) {
	return RunWithBinding(root, mode, scope, request, candidate, contents, evidence, ExecutionBinding{})
}
