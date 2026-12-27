package releasecontroller_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

// Preserve package-private verification without exposing a production minting API.
// Test sources reside under developer/tests; the Go overlay is temporary and
// compilations see the actual registered production packages, unmodified.
func TestReleasePrivateBoundarySuites(t *testing.T) {
	root := testrepo.Root(t)
	module := filepath.Join(root, ".ptsip", "engine", "developer")
	fixture := filepath.Join(root, "developer", "tests", "distribution", "release", "controller", "testdata", "internal-release")
	for _, suite := range []struct {
		pkg, file string
		tests     []string
	}{
		{"Distribution/release/internal/operationalgrant", "grant_test.go", []string{"TestOperationalEligibilityIsNotAuthority", "TestOperationalEligibilityRejectsIncompleteConditionSetAndMismatchedBinding", "TestPermitExactBinding", "TestPermitCannotBeSerialized", "TestIsolatedConditionalGrantConstruction"}},
		{"Distribution/release/platforms/github/history", "observe_test.go", []string{"TestReadNativeHistoryResource"}},
		{"Distribution/release/verification/boundary", "OperationalPublication_test.go", []string{"TestOperationalPublicationRejectsUnactivatedCanonicalPlan"}},
		{"Distribution/release/controller", "manual_history_transport_test.go", []string{"TestMAN038HistoryTransportRejectsMutationAndForeignEndpoints", "TestMAN038HistoryTransportPreservesPaginationAndRejectsBadResponse", "TestMAN038ManualHistoryIntegratedPositive"}},
	} {
		t.Run(suite.pkg, func(t *testing.T) {
			location := filepath.Join(module, filepath.FromSlash(suite.pkg), suite.file)
			source := filepath.Join(fixture, suite.file)
			if _, err := os.Stat(source); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(location); !os.IsNotExist(err) {
				t.Fatalf("test source must not be physically present in production package: %v", err)
			}
			raw, err := json.Marshal(struct{ Replace map[string]string }{map[string]string{location: source}})
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), "overlay.json")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			workingModule, pkg := module, "./"+suite.pkg
			if suite.pkg == "Distribution/release/controller" {
				workingModule, pkg = filepath.Join(module, filepath.FromSlash(suite.pkg)), "."
			}
			cmd := exec.Command("go", "-C", workingModule, "test", "-mod=readonly", "-count=1", "-v", "-overlay", path, pkg)
			out, err := cmd.CombinedOutput()
			t.Logf("%s", out)
			if err != nil {
				t.Fatalf("private verification suite: %v", err)
			}
			for _, name := range suite.tests {
				if !strings.Contains(string(out), "--- PASS: "+name+" (") || !strings.Contains(string(out), "=== RUN   "+name+"\n") {
					t.Fatalf("required test not executed and passed: %s", name)
				}
			}
		})
	}
}
