package pipeline_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"gopkg.in/yaml.v3"
)

// Protect the actual candidate workflow evidence route. The independent ZIP
// build/install checks must run before the retained native bytes are uploaded.
func TestAMD64NativeZIPRetention(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testrepo.Root(t), ".github", "workflows", "tooling-test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		Name, Uses, If, Run string
		Env, With           map[string]string
	}
	var workflow struct{ Jobs map[string]yaml.Node }
	if err := yaml.Unmarshal(raw, &workflow); err != nil {
		t.Fatal(err)
	}
	var job struct {
		Needs    yaml.Node
		Strategy struct {
			Matrix struct{ Include []map[string]string }
		}
		Steps []step
	}
	node, ok := workflow.Jobs["developer-native-build-install"]
	if !ok {
		t.Fatal("native ZIP job missing")
	}
	if err := node.Decode(&job); err != nil {
		t.Fatal(err)
	}
	if job.Needs.Kind != 0 {
		t.Fatal("ZIP native producer must not depend on Wheel source proof")
	}
	var targets []string
	for _, target := range job.Strategy.Matrix.Include {
		targets = append(targets, target["native-target"])
		if target["platform"] != "github" || target["test"] != "TestGitHubNativeBuildAndInstall" || target["artifact-target"] != strings.ReplaceAll(target["native-target"], "/", "-") {
			t.Fatal("target selection differs")
		}
	}
	slices.Sort(targets)
	if !slices.Equal(targets, []string{"linux/amd64", "windows/amd64"}) {
		t.Fatalf("AMD64 target set differs: %v", targets)
	}
	build, upload := -1, -1
	for i, s := range job.Steps {
		if s.Name == "Build the committed source and verify the isolated installation" {
			build = i
			if s.Env["PTSIP_GITHUB_NATIVE_TARGET"] != "${{ matrix.native-target }}" || s.Env["PTSIP_NATIVE_BUILD_REVISION"] != "${{ github.sha }}" {
				t.Fatal("missing native target/exact source binding")
			}
			for _, required := range []string{"git rev-parse HEAD", "git status --porcelain --untracked-files=all", "go env GOHOSTOS", "go env GOARCH", "PTSIP_NATIVE_BUILD_OUTPUT", "cygpath -w", "go -C developer/tests/build test", "--- PASS:", "GitHub native target=", "sha256sum", "size_bytes", "run_id", "run_attempt", "source_sha", "identity.txt", "native-install-test.log"} {
				if !strings.Contains(s.Run, required) {
					t.Fatalf("missing build/install/archive evidence check: %s", required)
				}
			}
		}
		if s.Name == "Preserve exact native ZIP and installation evidence" {
			upload = i
			if s.Uses != "actions/upload-artifact@v7" || s.If != "" || s.With["if-no-files-found"] != "error" || s.With["path"] != "${{ runner.temp }}/github-amd64-zip" || s.With["name"] != "github-${{ matrix.artifact-target }}-zip-evidence-${{ github.sha }}-attempt-${{ github.run_attempt }}" {
				t.Fatal("exact native ZIP and install evidence upload differs")
			}
		}
	}
	if build < 0 || upload <= build {
		t.Fatal("retention step missing or misplaced")
	}
}
