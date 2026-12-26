package ctrl_admission

import boundary "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"

func Verify(root string) error { return boundary.RequirePublication(root) }
func Run(root string) (any, int) {
	report := map[string]any{"status": "UNVERIFIED", "scope": "PUBLICATION_ADMISSION", "publication_authorized": false, "per_release_evidence": "NOT_ASSERTED", "contract_ref": boundary.Path}
	if _, err := boundary.Load(root); err != nil {
		report["status"] = "FAIL"
		report["problem"] = err.Error()
		return report, 2
	}
	report["problem"] = "SUCCESSOR_AUTHORITY_UNRESOLVED"
	// Report the five required admission conditions separately. Evaluation never
	// authorizes publication; publication_authorized stays false.
	decision := boundary.EvaluatePublicationAdmission(root, nil)
	report["conditions"] = decision.Conditions
	report["unsatisfied_conditions"] = decision.Unsatisfied
	report["effective_plan_state"] = decision.EffectivePlanState
	report["automatic_publication"] = decision.AutomaticPublication
	report["executor_identity_recording"] = decision.ExecutorIdentityRecording
	report["declaration_grants_authority"] = decision.DeclarationGrantsAuthority
	report["publication_authorized"] = decision.PublicationAuthorized
	if err := Verify(root); err != nil {
		report["detail"] = err.Error()
	} else {
		// Verification never returns success in this evaluation: publication
		// remains HOLD and publication_authorized must stay false.
		report["status"] = "FAIL"
		report["detail"] = "RELEASE_PUBLICATION_BLOCKED: admission gate returned success while publication is held"
		return report, 2
	}
	return report, 4
}
