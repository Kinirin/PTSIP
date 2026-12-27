package releasetest_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"go.yaml.in/yaml/v3"
)

func TestReleaseStructureIndependentPublisherWiring(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(testrepo.Root(t), ".github", "workflows", "tooling-release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// Only the production job needs sequence representation; the workflow also
	// uses scalar needs elsewhere. Decode job sections independently.
	var root struct{ Jobs map[string]yaml.Node }
	if err := yaml.Unmarshal(raw, &root); err != nil {
		t.Fatal(err)
	}
	for _, service := range []string{"github", "pypi"} {
		jobID := service + "-independent-publication"
		node, ok := root.Jobs[jobID]
		if !ok {
			t.Fatalf("missing service job %s", jobID)
		}
		var job struct {
			If          string `yaml:"if"`
			Needs       []string
			Concurrency struct {
				Group  string
				Cancel bool `yaml:"cancel-in-progress"`
			}
			Permissions map[string]string
			Environment string
			Strategy    any
			Steps       []struct {
				Name, Run, Uses string
				Env             map[string]string
			}
		}
		if err := node.Decode(&job); err != nil {
			t.Fatal(err)
		}
		if job.Strategy != nil || len(job.Needs) != 2 || job.Needs[0] != "release-admission" || job.Needs[1] != "release-request-validation" {
			t.Fatalf("%s must have one service lock, not a per-target matrix or cross-service dependency", jobID)
		}
		if !strings.Contains(job.If, "inputs.dry_run != true") || !strings.Contains(job.If, "refs/heads/main") || !strings.Contains(job.If, "production_target == 'true'") {
			t.Fatalf("%s lacks explicit manual non-dry production target gate", jobID)
		}
		if job.Concurrency.Cancel || strings.Contains(job.Concurrency.Group, "github.sha") || !strings.Contains(job.Concurrency.Group, "source_version") || !strings.HasSuffix(job.Concurrency.Group, "-"+service+"-publication") {
			t.Fatalf("%s publication lock differs from stable service/version identity", jobID)
		}
		if job.Permissions["actions"] != "read" || (service == "github" && job.Permissions["contents"] != "write") || (service == "pypi" && (job.Permissions["contents"] != "read" || job.Environment != "pypi")) {
			t.Fatalf("unexpected independent service permissions: %+v", job.Permissions)
		}
		materialized, published := false, false
		for _, step := range job.Steps {
			if strings.Contains(step.Run, "materialize-independent") {
				if materialized || published || !strings.Contains(step.Run, "--coverage-json") || !strings.Contains(step.Run, "--dry-run=false") || !strings.Contains(step.Run, "windows-amd64 linux-amd64 linux-arm64") || !strings.Contains(step.Run, "--destination "+service) {
					t.Fatalf("%s materialization must bind all exact targets before publication", jobID)
				}
				materialized = true
			}
			if strings.Contains(step.Run, "publish-independent-service") {
				if published || !materialized || !strings.Contains(step.Run, "--destination "+service) || !strings.Contains(step.Run, "--output .artifacts/release/independent") {
					t.Fatalf("%s must call the guarded independent service executor exactly once after materialization", jobID)
				}
				published = true
			}
			if step.Env["PYPI_API_TOKEN"] != "" && (service != "pypi" || !strings.Contains(step.Run, "publish-independent-service")) {
				t.Fatal("PyPI mutation credential leaked into another step")
			}
		}
		if !materialized || !published {
			t.Fatalf("incomplete operational path %s", jobID)
		}
	}
	for _, legacy := range []string{"publish-carrier", "pypa/gh-action-pypi-publish", "prepare-publication", "pypi-stage", "pypi-check", "record-package", "pypi-verify"} {
		if strings.Contains(string(raw), legacy) {
			t.Fatalf("legacy workflow execution path retained: %s", legacy)
		}
	}
}
