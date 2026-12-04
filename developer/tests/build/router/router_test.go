package router_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func routerFixture(t *testing.T) (string, string) {
	t.Helper()
	root := t.TempDir()
	testrepo.CopyFiles(t, testrepo.Open(root), dispatch.RoutingPath)
	raw, err := os.ReadFile(filepath.Join(root, dispatch.RoutingPath))
	if err != nil {
		t.Fatal(err)
	}
	return root, string(raw)
}

func TestRoutingConsumesOnlyRouteData(t *testing.T) {
	root, original := routerFixture(t)
	for service, expected := range map[string]string{"github": github.ConfigPath, "pypi": pypi.ConfigPath} {
		selection, err := dispatch.Select(root, service, "validate")
		if err != nil || selection.ConfigPath != expected {
			t.Fatalf("selection failed for %s: %+v %v", service, selection, err)
		}
	}
	if _, err := dispatch.Select(root, "custom", "validate"); err == nil {
		t.Fatal("unregistered service accepted")
	}
	if _, err := dispatch.Select(root, "github", "custom"); err == nil {
		t.Fatal("unregistered invocation target accepted")
	}
	for _, route := range []struct{ name, old, revised string }{
		{"escape", github.ConfigPath, "../github.json"},
		{"wrong platform", github.ConfigPath, pypi.ConfigPath},
		{"ambiguous filesystem path", github.ConfigPath, ".github/release-config/../release-config/github.json"},
		{"wrong entrypoint", "github.CheckConfiguration", "pypi.InspectDistribution"},
		{"settings forbidden in router", `"config_path": ".github/release-config/github.json"`, `"format": "zip", "config_path": ".github/release-config/github.json"`},
	} {
		t.Run(route.name, func(t *testing.T) {
			changed := strings.Replace(original, route.old, route.revised, 1)
			if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(changed), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := dispatch.Select(root, "github", "validate"); err == nil {
				t.Fatal("invalid GitHub route accepted")
			}
			if _, err := dispatch.Select(root, "pypi", "validate"); err != nil {
				t.Fatalf("independent PyPI route was blocked: %v", err)
			}
		})
	}
}

func TestInvocationKeepsIndependentResults(t *testing.T) {
	root, _ := routerFixture(t)
	checkout := testrepo.Root(t)
	for platform, config := range map[string]string{"github": github.ConfigPath, "pypi": pypi.ConfigPath} {
		testrepo.CopyFiles(t, testrepo.Open(root), ".github/release-config/"+platform+".schema.json")
		fixture := filepath.Join(checkout, "developer/tests/build", platform, "testdata", platform+".json")
		raw, err := os.ReadFile(fixture)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, config), raw, 0600); err != nil {
			t.Fatal(err)
		}
		var response bytes.Buffer
		code, err := dispatch.Invoke(root, platform, "validate", &response)
		if err != nil || code != 0 {
			t.Fatalf("fixture contract invocation failed: %d %v, %s", code, err, response.String())
		}
		var result map[string]json.RawMessage
		if err := json.Unmarshal(response.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		_, githubStatus := result["configuration_valid"]
		_, pypiStatus := result["validation"]
		if githubStatus == pypiStatus || (platform == "github") != githubStatus {
			t.Fatalf("router replaced the platform result: %s", response.String())
		}
		response.Reset()
		code, err = dispatch.Invoke(root, platform, "publish", &response)
		if err != nil || code == 0 {
			t.Fatalf("unexecuted owner treated as successful: %d %v", code, err)
		}
		admission := map[string]string{"github": "GITHUB_PUBLICATION_ADMISSION_PENDING", "pypi": "upload-admission-unresolved"}
		if !strings.Contains(response.String(), admission[platform]) {
			t.Fatalf("router lost the platform's publication result: %s", response.String())
		}
	}
}
