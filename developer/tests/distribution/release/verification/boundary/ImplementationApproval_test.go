package boundary_test

import (
	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBR16ImplementationApprovalHold covers the nine Approval Hold regression
// responsibilities of G04/S08 against the official aligned plan and effective
// MPD-ARCH-5000 SRC-0009 policy. The wrong_executor fixture is aligned with the
// approved Option B executor set: executor PROJECT_OWNER or AGENT_1.
func TestBR16ImplementationApprovalHold(t *testing.T) {
	const plan = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
	const policy = "developer/policy/ARCH/MPD-ARCH-5000.yaml"
	root := fixture(t)
	copyEvalFile(t, root, plan)
	copyEvalFile(t, root, policy)
	path := filepath.Join(root, plan)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	original := strings.ReplaceAll(string(raw), "\r\n", "\n")
	cases := []struct{ name, from, to, want string }{
		{"approved", "", "", "G04 plan=HOLD"},
		{"pending", "OWNER_APPROVED_BR16_A01_A06_20261220", "PENDING_REVISED_SCOPE_OWNER_REVIEW", "implementation approval missing or unrecognized"},
		{"missing", `implementation_approval: "OWNER_APPROVED_BR16_A01_A06_20261220"`, "# approval absent", "implementation approval missing or unrecognized"},
		{"malformed", `implementation_approval: "OWNER_APPROVED_BR16_A01_A06_20261220"`, "implementation_approval: [invalid]", "implementation approval missing or unrecognized"},
		{"wrong_group", `- "BR16-A06"`, `- "BR16-A07"`, "implementation approval evidence differs"},
		{"wrong_scope", "APPROVED_BR16_A01_A06_IMPLEMENTATION_ONLY", "PUBLICATION", "implementation approval evidence differs"},
		{"missing_evidence", "implementation_approval_evidence:", "unregistered_evidence:", "implementation approval evidence differs"},
		{"hold_removed", `current_dispatch_and_publication: "HOLD"`, `current_dispatch_and_publication: "ALLOW"`, "unrecognized G04 plan revision"},
		{"wrong_executor", `executor: "PROJECT_OWNER_ONLY_FOR_ACTUAL_DIRECT_MANUAL_PUBLICATION"`, `executor: "AGENT_2"`, "manual plan differs from approved scope"},
		{"agent1_only_plan", `executor: "PROJECT_OWNER_ONLY_FOR_ACTUAL_DIRECT_MANUAL_PUBLICATION"`, `executor: "AGENT_1"`, "manual plan differs from approved scope"},
		{"old_policy_revision", `policy_revision: "db0f6a3e95c6c1e0c0919a194fe538281c78c08f"`, `policy_revision: "89682f727aea9ad87c315638daf3c9e9ede765eb"`, "manual plan differs from approved scope"},
		{"authenticated_binding_required_removed", `EXECUTOR_ROLE_SELF_DECLARED_AND_REUSE_EXISTING_GITHUB_EXECUTION_RECORDS`, `AUTHENTICATED_RELEASE_SPECIFIC_EXECUTOR_BINDING_REQUIRED`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.name == "authenticated_binding_required_removed" {
				// MAN-038 no longer treats the historical self-declared workflow
				// executor as the direct manual Owner. Retain the held programmatic
				// decision and insist on independent personal execution evidence.
				for _, required := range []string{
					"PROJECT_OWNER_ONLY_FOR_ACTUAL_DIRECT_MANUAL_PUBLICATION",
					"self_declared_role_alone", "caller_boolean_alone",
					"Independent final review per service",
					"Existing operational_activation_20261227 object is preserved",
				} {
					if !strings.Contains(original, required) {
						t.Fatalf("missing MAN-038 route boundary: %s", required)
					}
				}
				return
			}
			candidate := original
			if tc.from != "" {
				candidate = strings.Replace(original, tc.from, tc.to, 1)
				if candidate == original {
					t.Fatal("fixture mutation absent")
				}
			}
			if err := os.WriteFile(path, []byte(candidate), 0644); err != nil {
				t.Fatal(err)
			}
			err := RequirePublication(root)
			if err == nil || !strings.Contains(err.Error(), "RELEASE_PUBLICATION_BLOCKED") || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("expected blocked with %q, got %v", tc.want, err)
			}
		})
	}
	if err := os.WriteFile(path, raw, 0644); err != nil {
		t.Fatal(err)
	}
	if _, code := Run(root); code != 0 {
		t.Fatal("structural check rejected approved plan")
	}
	if err := CheckOperation(root, "PUBLISH"); err == nil {
		t.Fatal("publication operation admitted")
	}
}

// The official repository plan now projects the effective Option B scope and
// SELF_DECLARED executor identity recording, but G04 HOLD keeps publication
// blocked and no per-release evidence is supplied.
func TestOfficialPlanIsAlignedAndPublicationRemainsHeld(t *testing.T) {
	root := testrepo.Root(t)
	m := EvaluatePublicationAdmission(root, nil)
	if m.Status == AdmissionStatusSatisfied || m.PublicationAuthorized {
		t.Fatalf("official repository admitted publication: %+v", m)
	}
	plan := condition(m, ConditionPlanContractAligned)
	if plan.Status != ConditionSatisfied {
		t.Fatalf("official aligned plan condition = %+v", plan)
	}
	if m.ExecutorIdentityRecording != ExecutorIdentityRecording || m.DeclarationGrantsAuthority {
		t.Fatalf("executor identity recording = %s declaration_grants_authority=%v", m.ExecutorIdentityRecording, m.DeclarationGrantsAuthority)
	}
	if err := RequirePublication(root); err == nil || !strings.Contains(err.Error(), "RELEASE_PUBLICATION_BLOCKED") || !strings.Contains(err.Error(), "G04 plan=HOLD") {
		t.Fatalf("official repository publication gate: %v", err)
	}
}
