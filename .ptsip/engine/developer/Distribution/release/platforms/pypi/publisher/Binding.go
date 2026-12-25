package publisher

import (
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// ExecutionBinding remains local to the PyPI Wheel publisher. Preview may
// observe a non-publishing dry-run only. Publish requires the existing common
// release admission gate; no production provider or credentials are installed.
type ExecutionBinding struct {
	Preview func(pypi.UploadPreview) error
	Publish func(pypi.UploadPreview) (pypi.UploadPreview, error)
}

func RunWithBinding(root, mode string, scope boundary.ManualScope, request pypi.WheelProduction, candidate pypi.WheelFile, contents io.Reader, evidence pypi.IndependentlyCheckedWheel, binding ExecutionBinding) (pypi.UploadPreview, error) {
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
	if mode == "dry-run" {
		if binding.Preview != nil {
			if err := binding.Preview(result); err != nil {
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
	uploaded, err := binding.Publish(result)
	if err != nil {
		return result, err
	}
	if uploaded.Index != result.Index || uploaded.Candidate != result.Candidate || uploaded.Verification != result.Verification {
		return result, pypi.Issue{Kind: "upload-result-mismatch", Message: "publication binding changed the checked PyPI candidate"}
	}
	return uploaded, nil
}
