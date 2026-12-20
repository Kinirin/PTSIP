// Package publisher owns the independent GitHub ZIP candidate entrypoint.
// Its result and error contracts are the existing GitHub owner contracts.
package publisher

import (
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// Run validates the supplied ZIP bytes and the exact independent GitHub Build
// evidence. A successful dry run is only a candidate consistency check, not
// authenticated provenance, all-target verification, or publication admission.
// Publication mode invokes the existing common gate, which remains HOLD. No
// external execution binding or credential resolution is registered here.
func Run(root, mode string, scope boundary.ManualScope, request github.NativePackageRequest, candidate github.NativePackage, contents io.Reader, evidence github.VerifiedReleasePackage) (github.ReleasePreparation, error) {
	if mode != "dry-run" && mode != "publish" {
		return github.ReleasePreparation{}, github.Failure{Code: "GITHUB_OPERATION_UNKNOWN", Detail: "unrecognized GitHub publisher action"}
	}
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return github.ReleasePreparation{}, err
	}
	handoff, err := github.ValidateNativePackageOutput(request, candidate, contents)
	if err != nil {
		return github.ReleasePreparation{}, err
	}
	result, err := scope.PreviewGitHub(root, handoff, evidence)
	if err != nil {
		return github.ReleasePreparation{}, err
	}
	// Recheck the common policy/plan boundary after reading the candidate. A
	// changed, missing or invalid contract cannot be treated as a valid HOLD.
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return github.ReleasePreparation{}, err
	}
	if mode == "publish" {
		if err := boundary.RequirePublication(root); err != nil {
			return result, err
		}
		return result, fmt.Errorf("GitHub publisher has no admitted external execution binding")
	}
	return result, nil
}
