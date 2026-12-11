package verification

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	pypi "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	pypibuild "github.com/Kinirin/PTSIP/developer/build/pypi"
)

// This receipt is a rejection-test fixture only. Native installation tests
// must consume the independently generated CI artifact, never this fixture.
func TestPyPIWheelProofRejectsBeforeNativeBuild(t *testing.T) {
	head, err := exec.CommandContext(t.Context(), "git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	source, err := build.OpenSource(t.Context(), ".", strings.TrimSpace(string(head)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })

	const snapshot = "src/ptsip/engines/contracts/engines_registries/derived-snapshot.json"
	const graph = "src/ptsip/engines/contracts/dependency-graph.json"
	digest := func(path string) string {
		t.Helper()
		raw, err := source.Read(path)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	snapshotDigest, graphDigest := digest(snapshot), digest(graph)
	different := func(s string) string {
		if s[0] == '0' {
			return "1" + s[1:]
		}
		return "0" + s[1:]
	}

	// The required-resource exclusion is a tripwire at the start of Native:
	// if the proof gate is removed or placed after Native, the error will
	// identify this exclusion instead of the expected proof rejection.
	const excluded = "src/policy/index.yaml"
	const nativeError = "exclusion removes supplied required product resource " + excluded
	if _, err := source.Resources(build.Composition{Excludes: []string{excluded}}); err == nil || !strings.Contains(err.Error(), nativeError) {
		t.Fatalf("native entry tripwire is not valid: %v", err)
	}
	for _, target := range []pypi.WheelTarget{
		{PythonTag: "py3", ABITag: "none", PlatformTag: "win_amd64", NativeTarget: pypi.NativeTarget{OS: "windows", Architecture: "amd64"}},
		{PythonTag: "py3", ABITag: "none", PlatformTag: "manylinux_2_34_x86_64", NativeTarget: pypi.NativeTarget{OS: "linux", Architecture: "amd64"}},
	} {
		t.Run(target.PlatformTag, func(t *testing.T) {
			settings := pypi.BuildInput{
				ProjectNameRef: "pyproject.toml#project.name", RequiresPythonRef: "pyproject.toml#project.requires-python",
				VersionSource: build.PackageVersionRef, Targets: []pypi.WheelTarget{target},
				Composition: pypi.Composition{ExcludePaths: []string{excluded}},
			}
			for _, tc := range []struct {
				name, mode, field, value, want string
			}{
				{name: "missing-path", mode: "unset", want: "Wheel build requires an absolute independent engine source proof path"},
				{name: "missing-file", mode: "absent", want: "locate independent engine source proof"},
				{name: "wrong-source-sha", field: "source_sha", value: different(source.Revision), want: "independent engine proof does not bind the exact Wheel source and sync revision"},
				{name: "wrong-snapshot-digest", field: "snapshot_sha256", value: different(snapshotDigest), want: "independent engine source proof differs from committed " + snapshot},
				{name: "wrong-graph-digest", field: "dependency_graph_sha256", value: different(graphDigest), want: "independent engine source proof differs from committed " + graph},
				// A matching fixture may reach the Native tripwire, but it
				// cannot compile, emit a Wheel or stand in for CI evidence.
				{name: "matching-fixture-reaches-native-tripwire", want: nativeError},
			} {
				t.Run(tc.name, func(t *testing.T) {
					dir := t.TempDir()
					filename := filepath.Join(dir, "engine-source-verification.json")
					switch tc.mode {
					case "unset":
						filename = ""
					case "absent":
						// Leave the absolute path nonexistent.
					default:
						receipt := map[string]string{
							"source_sha": source.Revision, "sync_sha": source.Revision,
							"snapshot_sha256": snapshotDigest, "dependency_graph_sha256": graphDigest,
						}
						if tc.field != "" {
							receipt[tc.field] = tc.value
						}
						raw, err := json.Marshal(receipt)
						if err != nil {
							t.Fatal(err)
						}
						if err := os.WriteFile(filename, raw, 0600); err != nil {
							t.Fatal(err)
						}
					}
					t.Setenv("PTSIP_ENGINE_SOURCE_PROOF", filename)
					out := t.TempDir()
					result, err := pypibuild.Build(t.Context(), source, settings, target, out)
					if err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("expected %q before artifact production, got %+v, %v", tc.want, result, err)
					}
					if result.Path != "" {
						t.Fatalf("failed Build returned an artifact: %s", result.Path)
					}
					entries, readErr := os.ReadDir(out)
					if readErr != nil || len(entries) != 0 {
						t.Fatalf("rejected Build emitted output: %v, %v", entries, readErr)
					}
					t.Logf("target=%s source=%s rejection=%v", target.PlatformTag, source.Revision, err)
				})
			}
		})
	}
}
