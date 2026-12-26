package boundary

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/internal/operationalgrant"
)

func TestOperationalPublicationRejectsUnactivatedCanonicalPlan(t *testing.T) {
	raw, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	checkout := strings.TrimSpace(string(raw))
	root := t.TempDir()
	for _, name := range []string{
		Path, AdmissionPath, policyPath, planPath,
		".ptsip/contracts/release/index.json",
		".ptsip/contracts/release/Platform/Common/release_validation.json",
	} {
		raw, err := os.ReadFile(filepath.Join(checkout, name))
		if err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dst, raw, 0644); err != nil {
			t.Fatal(err)
		}
	}
	expect := operationalgrant.Binding{}
	if err := RequireOperationalPublication(root, operationalgrant.Permit{}, expect); err == nil || !strings.Contains(err.Error(), "ACTIVATION_HOLD") {
		t.Fatalf("current governing plan must block all actual publication: %v", err)
	}
	if err := RequirePublication(root); err == nil {
		t.Fatal("no-evidence legacy gate was bypassed")
	}
	// A forged alternative plan state must not allow publication.
	dst := filepath.Join(root, planPath)
	raw, err = os.ReadFile(dst)
	if err != nil {
		t.Fatal(err)
	}
	modified := strings.Replace(string(raw), `current_dispatch_and_publication: "HOLD"`, `current_dispatch_and_publication: "ALLOW"`, 1)
	if modified == string(raw) {
		t.Fatal("hold fixture absent")
	}
	if err := os.WriteFile(dst, []byte(modified), 0644); err != nil {
		t.Fatal(err)
	}
	if err := RequireOperationalPublication(root, operationalgrant.Permit{}, expect); err == nil {
		t.Fatal("unrecognized activation value trusted")
	}
}
