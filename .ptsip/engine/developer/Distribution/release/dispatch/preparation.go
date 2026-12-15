package dispatch

import (
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
)

// PrepareGitHub resolves the registered GitHub configuration route and passes
// only its producer handoff and independent verification to the existing owner.
// Select performs route lookup only; it does not invoke a publication operation.
func PrepareGitHub(root string, handoff github.NativePackageHandoff, evidence github.VerifiedReleasePackage) (github.ReleasePreparation, error) {
	selection, err := Select(root, "github", "validate")
	if err != nil {
		return github.ReleasePreparation{}, err
	}
	return github.DryRunRelease(root, selection.ConfigPath, handoff, evidence)
}

// PreparePyPI resolves the registered PyPI configuration route independently.
// The owner preserves its own result and error contract; this grants no upload
// authority and does not acquire credentials or authenticate evidence suppliers.
func PreparePyPI(root string, handoff pypi.WheelHandoff, evidence pypi.IndependentlyCheckedWheel) (pypi.UploadPreview, error) {
	selection, err := Select(root, "pypi", "validate")
	if err != nil {
		return pypi.UploadPreview{}, err
	}
	return pypi.DryRunUpload(root, selection.ConfigPath, handoff, evidence)
}
