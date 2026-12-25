package boundary

import (
	"fmt"
	"reflect"
)

// Recognizes the recorded implementation decision only, not publication authority.
func checkImplementationApproval(m map[string]any) error {
	if m["implementation_approval"] != "OWNER_APPROVED_BR16_A01_A06_20261220" {
		return fmt.Errorf("G04 implementation approval missing or unrecognized")
	}
	expected := map[string]any{
		"approved_at":            "2026-12-20T16:16:29+09:00",
		"approved_plan_revision": "070d11093bc3874785bdc0029333d10357929481",
		"approved_groups":        []any{"BR16-A01", "BR16-A02", "BR16-A03", "BR16-A04", "BR16-A05", "BR16-A06"},
		"decision_ref":           "https://chatgpt.com/c/6b2130fd-4b84-83ec-bb8a-362705bc85e4?messageId=79050c9b-4cf1-4e81-97e7-61d0e95d823c",
		"decision_relay_ref":     "https://chatgpt.com/c/6b2130fd-4b84-83ec-bb8a-362705bc85e4?messageId=0dcb4293-ba74-4cdc-8b75-02499f7e7d0e",
		"scope":                  "APPROVED_BR16_A01_A06_IMPLEMENTATION_ONLY",
	}
	if !reflect.DeepEqual(m["implementation_approval_evidence"], expected) {
		return fmt.Errorf("G04 implementation approval evidence differs from approved scope")
	}
	return nil
}
