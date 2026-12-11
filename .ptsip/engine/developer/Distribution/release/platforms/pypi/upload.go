package pypi

// IndependentlyCheckedWheel describes the actual wheel and install results
// measured by the PyPI Build verifier.
type IndependentlyCheckedWheel struct {
	Wheel          WheelFile
	MeasuredSize   int64
	ContentsPassed bool
	InstallResults map[string]bool
}

type UploadPreview struct {
	Index             string    `json:"index"`
	Candidate         WheelFile `json:"candidate"`
	Verification      string    `json:"verification"`
	UploadPerformed   bool      `json:"upload_performed"`
	UnresolvedGateway Issue     `json:"unresolved_gateway"`
}

func pypiUploadDenied() Issue {
	return Issue{Kind: "upload-admission-unresolved", Message: "G04 requires separate PyPI upload authority"}
}

// DryRunUpload checks the selected index and the independent wheel evidence
// without constructing a request or resolving authentication.
func DryRunUpload(root, selectedFile string, handoff WheelHandoff, independent IndependentlyCheckedWheel) (UploadPreview, error) {
	config, err := LoadConfig(root, selectedFile)
	if err != nil {
		return UploadPreview{}, err
	}
	if err := config.CheckIndependentWheel(handoff, independent); err != nil {
		return UploadPreview{}, err
	}
	return UploadPreview{
		Index: config.document.Upload.Repository, Candidate: handoff.Wheel(),
		Verification: "own-build-verified", UnresolvedGateway: pypiUploadDenied(),
	}, nil
}

// CheckIndependentWheel checks consistency of evidence supplied by the Build
// verifier. It does not authenticate the supplier, observe a publication, or
// grant upload authority.
func (config Config) CheckIndependentWheel(handoff WheelHandoff, independent IndependentlyCheckedWheel) error {
	input, err := config.VerificationInput(handoff)
	if err != nil {
		return err
	}
	if input.Wheel != independent.Wheel || handoff.Size() != independent.MeasuredSize || !independent.ContentsPassed {
		return Issue{Kind: "wheel-verification-mismatch", Message: "independent file verification must match the candidate wheel"}
	}
	for _, check := range input.InstallChecks {
		if !independent.InstallResults[check] {
			return Issue{Kind: "wheel-install-evidence-missing", Message: "a configured independent PyPI install check is missing or failed"}
		}
	}
	return nil
}
