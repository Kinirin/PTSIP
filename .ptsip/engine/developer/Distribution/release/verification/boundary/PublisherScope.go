package boundary

import "fmt"

// CheckPublisherScope checks the shared contract, the exact recorded Owner
// decision, implementation approval and the proposed manual release scope.
// This is a consistency check for a non-publishing candidate, not proof that
// the caller is Agent 1 or that the release is admitted. In particular, a
// caller-supplied ManualScope cannot authenticate any of its own observations.
func CheckPublisherScope(root string, scope ManualScope) error {
	if _, err := Load(root); err != nil {
		return err
	}
	m, err := manualPlan(root)
	if err != nil {
		return err
	}
	if err := checkImplementationApproval(m); err != nil {
		return err
	}
	if m["current_dispatch_and_publication"] != "HOLD" {
		return fmt.Errorf("unrecognized G04 plan revision")
	}
	return scope.Check()
}
