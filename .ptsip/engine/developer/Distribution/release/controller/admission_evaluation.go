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
	decision := boundary.EvaluatePublicationAdmission(root, evidence)
	if evidence == nil {
		return decision
	}
	// This CLI accepts caller-supplied JSON, not the authenticated provider
	// observations required by the operating consumers. Keep structural
	// rejections but never promote plausible coordinates to actual proof.
	for i := range decision.Conditions {
		c := &decision.Conditions[i]
		if c.Status != boundary.ConditionSatisfied {
			continue
		}
		switch c.Condition {
		case boundary.ConditionExecutorAuthority:
			c.Status = boundary.ConditionUnresolved
			c.Detail = "EXECUTOR_PLATFORM_RECORD_UNVERIFIED: caller-supplied identifiers are not an observed GitHub execution record"
		case boundary.ConditionExactIdentity:
			c.Status = boundary.ConditionUnresolved
			c.Detail = "EXACT_ARTIFACT_BYTES_UNVERIFIED: caller-supplied size and digest are not independent byte measurement"
		case boundary.ConditionMandatoryEvidence:
			c.Status = boundary.ConditionUnresolved
			c.Detail = "MANDATORY_PRODUCER_EVIDENCE_UNVERIFIED: caller-supplied job and result labels are not authenticated producing-job evidence or full target accounting"
		default:
			continue
		}
		decision.Unsatisfied = append(decision.Unsatisfied, c.Condition+": "+c.Status+": "+c.Detail)
		decision.Status = boundary.AdmissionStatusBlocked
	}
	return decision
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
