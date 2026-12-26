package pipeline_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"gopkg.in/yaml.v3"
)

func TestRawWheelEvidenceRetention(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testrepo.Root(t), ".github", "workflows", "tooling-test.yml"))
	if err != nil {
		t.Fatal(err)
	}
	type step struct {
		Name, Uses, Run string
		Env, With       map[string]string
	}
	var wf struct {
		Jobs map[string]struct{ Steps []step }
	}
	if err := yaml.Unmarshal(raw, &wf); err != nil {
		t.Fatal(err)
	}
	for job, target := range map[string]string{"developer-windows-wheel-install": "windows-amd64", "developer-linux-wheel-install": "linux-amd64", "developer-linux-arm64-wheel-install": "linux-arm64"} {
		t.Run(target, func(t *testing.T) {
			build, guard, report, upload := -1, -1, -1, -1
			j, ok := wf.Jobs[job]
			if !ok {
				t.Fatal("missing native Wheel job")
			}
			for i, s := range j.Steps {
				if strings.Contains(s.Run, "go -C developer/tests/build test") && (s.Env["PTSIP_NATIVE_BUILD_OUTPUT"] != "" || strings.Contains(s.Run, "PTSIP_NATIVE_BUILD_OUTPUT=/wheel-artifacts")) {
					build = i
				}
				if strings.Contains(s.Run, "sha256sum") && strings.Contains(s.Run, "wheel-artifacts") && strings.Contains(s.Run, "native-install-test.log") {
					guard = i
				}
				if s.With["name"] == "wheel-verification-"+target+"-attempt-${{ github.run_attempt }}" && s.With["path"] == "${{ runner.temp }}/wheel-evidence/*.json" {
					report = i
				}
				if s.With["name"] == "wheel-distribution-"+target+"-attempt-${{ github.run_attempt }}" && s.Uses == "actions/upload-artifact@v7" && s.With["if-no-files-found"] == "error" && strings.Contains(s.With["path"], "wheel-artifacts/*.whl") && strings.Contains(s.With["path"], "native-install-test.log") {
					upload = i
				}
			}
			if build < 0 || guard <= build || report <= build || upload <= guard {
				t.Fatalf("missing ordered raw bytes or original reports: %d %d %d %d", build, guard, report, upload)
			}
		})
	}
}
