package publisher

import (
	"errors"
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/internal/publisherbytes"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// ExecutionBinding remains local to the PyPI Wheel publisher. Preview may
// observe a non-publishing dry-run only. Publish requires the existing common
// release admission gate; no production provider or credentials are installed.
// Both callbacks receive a fresh read-only stream of the same captured bytes
// checked by the producer and independent evidence. Consume it synchronously;
// the stream expires on return. Neither callback receives a source path.
type ExecutionBinding struct {
	Preview func(pypi.UploadPreview, io.Reader) error
	Publish func(pypi.UploadPreview, io.Reader) (pypi.UploadPreview, error)
}

func RunWithBinding(root, mode string, scope boundary.ManualScope, request pypi.WheelProduction, candidate pypi.WheelFile, contents io.Reader, evidence pypi.IndependentlyCheckedWheel, binding ExecutionBinding) (out pypi.UploadPreview, runErr error) {
	if mode != "dry-run" && mode != "publish" {
		return pypi.UploadPreview{}, pypi.Issue{Kind: "unknown-distribution-operation", Message: "unrecognized PyPI publisher action"}
	}
	if err := boundary.CheckPublisherScope(root, scope); err != nil {
		return pypi.UploadPreview{}, err
	}
	if contents == nil {
		return pypi.UploadPreview{}, pypi.Issue{Kind: "wheel-identity-mismatch", Message: "filename and wheel declaration must agree with the requested build"}
	}
	snapshot, err := publisherbytes.Capture(contents, evidence.MeasuredSize)
	if err != nil {
		if errors.Is(err, publisherbytes.ErrMeasurement) {
			return pypi.UploadPreview{}, pypi.Issue{Kind: "wheel-verification-mismatch", Message: "independent wheel byte count differs from captured bytes"}
		}
		return pypi.UploadPreview{}, pypi.Issue{Kind: "wheel-bytes-mismatch", Message: "cannot capture the exact independently measured wheel bytes"}
	}
	defer func() {
		if err := snapshot.Close(); err != nil {
			// Preserve the returned result: cleanup failure cannot establish
			// that an external action did not occur.
			runErr = errors.Join(runErr, fmt.Errorf("publisher snapshot cleanup failed: %w", err))
		}
	}()
	handoff, err := pypi.ValidateWheelOutput(request, candidate, snapshot.Reader())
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
	if mode == "dry-run" {
		if binding.Preview != nil {
			if err := binding.Preview(result, snapshot.Reader()); err != nil {
				return result, err
			}
		}
		return result, nil
	}
	if err := boundary.RequirePublication(root); err != nil {
		return result, err
	}
	if binding.Publish == nil {
		return result, fmt.Errorf("PyPI publisher has no admitted external execution binding")
	}
	uploaded, err := binding.Publish(result, snapshot.Reader())
	if err != nil {
		return result, err
	}
	if uploaded.Index != result.Index || uploaded.Candidate != result.Candidate || uploaded.Verification != result.Verification {
		return result, pypi.Issue{Kind: "upload-result-mismatch", Message: "publication binding changed the checked PyPI candidate"}
	}
	return uploaded, nil
}
