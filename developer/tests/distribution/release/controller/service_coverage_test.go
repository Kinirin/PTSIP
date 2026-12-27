package releasecontroller_test

import (
	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"strings"
	"testing"
)

func TestOperationalServiceCoverageSelection(t *testing.T) {
	root := testrepo.Root(t)
	for _, service := range []string{boundary.ServiceGitHub, boundary.ServicePyPI} {
		for _, name := range []string{"exact", "missing-target", "duplicate-target", "out-of-scope", "bad-attempt", "wrong-selected-run", "wrong-version"} {
			t.Run(service+"/"+name, func(t *testing.T) {
				coords := []boundary.TargetVerificationCoordinate{{Platform: "windows-amd64", WorkflowRunID: 100, WorkflowRunAttempt: 1}, {Platform: "linux-amd64", WorkflowRunID: 100, WorkflowRunAttempt: 1}, {Platform: "linux-arm64", WorkflowRunID: 101, WorkflowRunAttempt: 1}}
				version := "0.3.8"
				run := int64(100)
				switch name {
				case "missing-target":
					coords = coords[:2]
				case "duplicate-target":
					coords[2].Platform = coords[1].Platform
				case "out-of-scope":
					coords[2].Platform = "darwin-arm64"
				case "bad-attempt":
					coords[2].WorkflowRunAttempt = 0
				case "wrong-selected-run":
					run = 101
				case "wrong-version":
					version = "0.3.9"
				}
				err := release.CheckServiceCoverageSelection(root, service, version, "windows-amd64", run, 1, coords)
				if (err == nil) != (name == "exact") {
					t.Fatalf("coverage selection %s: %v", name, err)
				}
			})
		}
	}
}

func TestIndependentServiceMissingCandidatesFailClosed(t *testing.T) {
	for _, service := range []string{"github", "pypi"} {
		t.Run(service, func(t *testing.T) {
			result, err := release.ExecuteIndependentService(t.TempDir(), ".artifacts/release/independent", service)
			if err == nil || result.Status != "BLOCKED" || result.PublicationAuthorized || len(result.Targets) != 0 || len(result.Blockers) != 4 {
				t.Fatalf("missing candidates unexpectedly accepted: %+v %v", result, err)
			}
			for _, target := range []string{"windows-amd64", "linux-amd64", "linux-arm64"} {
				if !strings.Contains(err.Error(), target) {
					t.Fatalf("missing exact target detail: %v", err)
				}
			}
		})
	}
	for _, scope := range []string{"../outside", "C:/outside", ""} {
		if result, err := release.ExecuteIndependentService(t.TempDir(), scope, "github"); err == nil || result.PublicationAuthorized {
			t.Fatalf("invalid output accepted: %s", scope)
		}
	}
	if result, err := release.ExecuteIndependentService(t.TempDir(), "artifacts", "github-pypi"); err == nil || result.PublicationAuthorized {
		t.Fatal("combined publication route accepted")
	}
}
