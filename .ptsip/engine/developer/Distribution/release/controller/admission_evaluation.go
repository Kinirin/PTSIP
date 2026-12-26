package releasecontroller

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

// EvaluateAdmission runs the non-publishing, condition-by-condition admission
// evaluation for the five required conditions. It never authorizes publication:
// the returned decision keeps publication_authorized false.
func EvaluateAdmission(root string, evidence *boundary.AdmissionEvidence) boundary.AdmissionDecision {
	return boundary.EvaluatePublicationAdmission(root, evidence)
}

// ReadAdmissionEvidence reads a JSON evidence record from the repository root.
func ReadAdmissionEvidence(root, ref string) (*boundary.AdmissionEvidence, error) {
	if ref == "" {
		return nil, nil
	}
	path := ref
	if !filepath.IsAbs(ref) {
		path = filepath.Join(root, ref)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var evidence boundary.AdmissionEvidence
	if err := json.Unmarshal(raw, &evidence); err != nil {
		return nil, fmt.Errorf("ADMISSION_EVIDENCE_INVALID: %w", err)
	}
	return &evidence, nil
}
