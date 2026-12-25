package publisher

import (
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// ExecutionBinding is owned by the GitHub platform. Its Preview observer must
// be non-publishing. Publish receives only the checked GitHub candidate after
// boundary.RequirePublication succeeds. This package installs no credentials,
// release gateway, or default production publishing transport.
type ExecutionBinding struct {
	Preview func(github.ReleasePreparation) error
	Publish func(github.ReleasePreparation) (github.ReleasePreparation, error)
}

// RunWithBinding preserves the GitHub result contract, the checked package
// identity, the independent Build verification, and the common admission gate.
// No binding can replace the gate. A missing production binding fails closed.
func RunWithBinding(root, mode string, scope boundary.ManualScope, request github.NativePackageRequest, candidate github.NativePackage, contents io.Reader, evidence github.VerifiedReleasePackage, binding ExecutionBinding) (github.ReleasePreparation, error) {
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
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return github.ReleasePreparation{}, err
	}
	if mode == "dry-run" {
		if binding.Preview != nil {
			if err := binding.Preview(result); err != nil {
				return result, err
			}
		}
		return result, nil
	}
	// No publication transport is callable before this gate. The current
	// G04 plan is HOLD, so the following binding remains unreachable.
	if err := boundary.RequirePublication(root); err != nil {
		return result, err
	}
	if binding.Publish == nil {
		return result, fmt.Errorf("GitHub publisher has no admitted external execution binding")
	}
	published, err := binding.Publish(result)
	if err != nil {
		return result, err
	}
	if published.Repository != result.Repository || published.Package != result.Package || !published.BuildVerified {
		return result, github.Failure{Code: "GITHUB_PUBLISH_RESULT_MISMATCH", Detail: "publication binding changed the checked GitHub candidate"}
	}
	return published, nil
}
