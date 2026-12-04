package github

// VerifiedReleasePackage represents the independent GitHub Build verifier's
// measurements for a single native package. A producer handoff alone cannot
// supply this evidence.
type VerifiedReleasePackage struct {
	Package           NativePackage
	ByteCount         int64
	CompositionPassed bool
	InstallSmoke      map[string]bool
}

// ReleasePreparation describes the checked scope and the remaining execution
// gate. It carries no credentials, and it cannot authorize release writes.
type ReleasePreparation struct {
	Repository        Repository    `json:"repository"`
	Package           NativePackage `json:"package"`
	BuildVerified     bool          `json:"build_verified"`
	PublicationAction string        `json:"publication_action"`
	Admission         Failure       `json:"admission"`
}

func githubPublicationDenied() Failure {
	return Failure{Code: "GITHUB_PUBLICATION_ADMISSION_PENDING", Detail: "G04 requires separate publication authority"}
}

// DryRunRelease pairs the selected configuration and producer handoff with the
// corresponding independent Build checks. API evidence and admission policy
// for actual publication remain owned by the later publication operation.
func DryRunRelease(root, selectedFile string, handoff NativePackageHandoff, evidence VerifiedReleasePackage) (ReleasePreparation, error) {
	config, err := LoadConfig(root, selectedFile)
	if err != nil {
		return ReleasePreparation{}, err
	}
	input, err := config.VerificationInput(handoff)
	if err != nil {
		return ReleasePreparation{}, err
	}
	if input.Package != evidence.Package || handoff.Size() != evidence.ByteCount || !evidence.CompositionPassed {
		return ReleasePreparation{}, Failure{Code: "GITHUB_BUILD_EVIDENCE_MISMATCH", Detail: "independent composition and exact package evidence are required"}
	}
	for _, check := range input.InstallSmokeKeys {
		if !evidence.InstallSmoke[check] {
			return ReleasePreparation{}, Failure{Code: "GITHUB_INSTALL_EVIDENCE_REQUIRED", Detail: "a configured independent GitHub install check is missing or failed"}
		}
	}
	return ReleasePreparation{
		Repository: config.document.Repository, Package: input.Package, BuildVerified: true,
		PublicationAction: "not_executed", Admission: githubPublicationDenied(),
	}, nil
}
