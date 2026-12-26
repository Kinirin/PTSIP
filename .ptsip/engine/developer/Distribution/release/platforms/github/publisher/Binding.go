package publisher

import (
	"errors"
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/internal/operationalgrant"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/internal/publisherbytes"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// ExecutionBinding is owned by the GitHub platform. Its Preview observer must
// be non-publishing. Publish receives only the checked GitHub candidate after
// boundary.RequirePublication succeeds. This package installs no credentials,
// release gateway, or default production publishing transport.
// Both callbacks receive a fresh read-only stream of the same captured bytes
// checked by the producer and independent evidence. Consume it synchronously;
// the stream expires on return. Neither callback receives a source path.
type ExecutionBinding struct {
	Preview func(github.ReleasePreparation, io.Reader) error
	Publish func(github.ReleasePreparation, io.Reader) (github.ReleasePreparation, error)
}

// RunWithBinding preserves the GitHub result contract, the checked package
// identity, the independent Build verification, and the common admission gate.
// No binding can replace the gate. A missing production binding fails closed.
func RunWithBinding(root, mode string, scope boundary.ManualScope, request github.NativePackageRequest, candidate github.NativePackage, contents io.Reader, evidence github.VerifiedReleasePackage, binding ExecutionBinding) (out github.ReleasePreparation, runErr error) {
	return runWithBinding(root, mode, scope, request, candidate, contents, evidence, binding, func() error { return boundary.RequirePublication(root) })
}

// RunWithOperationalBinding retains all existing exact byte and independent
// Build checks, but requires the opaque, actual-runtime operational grant.
// Neither caller-supplied coordinates nor a valid ordinary preview authorize it.
func RunWithOperationalBinding(root string, scope boundary.ManualScope, request github.NativePackageRequest, candidate github.NativePackage, contents io.Reader, evidence github.VerifiedReleasePackage, binding ExecutionBinding, permit operationalgrant.Permit, claim operationalgrant.Binding) (github.ReleasePreparation, error) {
	if claim.Repository != scope.Repository || claim.Ref != scope.Ref || claim.Event != scope.Event || claim.Role != scope.Executor || claim.ReleaseType != scope.ReleaseType || claim.Version != scope.Version ||
		claim.SourceSHA != scope.Source || claim.SourceSHA != candidate.SourceRevision || claim.Version != candidate.Version || claim.Service != boundary.ServiceGitHub ||
		claim.FileName != candidate.FileName || claim.SHA256 != candidate.SHA256 || claim.SizeBytes != evidence.ByteCount ||
		claim.Platform != candidate.Target.OS+"-"+candidate.Target.Architecture || claim.Architecture != candidate.Target.Architecture || claim.Stage != "VERIFIED" {
		return github.ReleasePreparation{}, fmt.Errorf("GitHub operational permit coordinates differ from exact candidate")
	}
	return runWithBinding(root, "publish", scope, request, candidate, contents, evidence, binding, func() error { return boundary.RequireOperationalPublication(root, permit, claim) })
}

func runWithBinding(root, mode string, scope boundary.ManualScope, request github.NativePackageRequest, candidate github.NativePackage, contents io.Reader, evidence github.VerifiedReleasePackage, binding ExecutionBinding, authorize func() error) (out github.ReleasePreparation, runErr error) {
	if mode != "dry-run" && mode != "publish" {
		return github.ReleasePreparation{}, github.Failure{Code: "GITHUB_OPERATION_UNKNOWN", Detail: "unrecognized GitHub publisher action"}
	}
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return github.ReleasePreparation{}, err
	}
	if contents == nil {
		return github.ReleasePreparation{}, github.Failure{Code: "GITHUB_PACKAGE_COORDINATES_MISMATCH", Detail: "candidate does not match the native package build request"}
	}
	snapshot, err := publisherbytes.Capture(contents, evidence.ByteCount)
	if err != nil {
		if errors.Is(err, publisherbytes.ErrMeasurement) {
			return github.ReleasePreparation{}, github.Failure{Code: "GITHUB_BUILD_EVIDENCE_MISMATCH", Detail: "independent package byte count differs from captured bytes"}
		}
		return github.ReleasePreparation{}, github.Failure{Code: "GITHUB_PACKAGE_DIGEST_MISMATCH", Detail: "cannot capture the exact independently measured package bytes"}
	}
	defer func() {
		if err := snapshot.Close(); err != nil {
			// Preserve the returned result: cleanup failure cannot establish
			// that an external action did not occur.
			runErr = errors.Join(runErr, fmt.Errorf("publisher snapshot cleanup failed: %w", err))
		}
	}()
	handoff, err := github.ValidateNativePackageOutput(request, candidate, snapshot.Reader())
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
			if err := binding.Preview(result, snapshot.Reader()); err != nil {
				return result, err
			}
		}
		return result, nil
	}
	// No publication transport is callable before this gate. The current
	// G04 plan is HOLD, so the following binding remains unreachable.
	if err := authorize(); err != nil {
		return result, err
	}
	if binding.Publish == nil {
		return result, fmt.Errorf("GitHub publisher has no admitted external execution binding")
	}
	published, err := binding.Publish(result, snapshot.Reader())
	if err != nil {
		return result, err
	}
	if published.Repository != result.Repository || published.Package != result.Package || !published.BuildVerified {
		return result, github.Failure{Code: "GITHUB_PUBLISH_RESULT_MISMATCH", Detail: "publication binding changed the checked GitHub candidate"}
	}
	return published, nil
}
