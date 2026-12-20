package boundary_test

import (
	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBR16ImplementationApprovalHold(t *testing.T) {
	const plan = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
	const policy = "developer/policy/ARCH/MPD-ARCH-5000.yaml"
	source := testrepo.Root(t)
	root := fixture(t)
	for _, path := range []string{plan, policy} {
		raw, err := os.ReadFile(filepath.Join(source, path))
		if err != nil {
			t.Fatal(err)
		}
		target := filepath.Join(root, path)
		if err := os.MkdirAll(filepath.Dir(target), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(target, raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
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
		{"wrong_executor", `executor: "AGENT_1"`, `executor: "AGENT_2"`, "manual plan differs from approved scope"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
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
