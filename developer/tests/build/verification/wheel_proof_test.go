package verification

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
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
	versionDigest := digest("src/VERSION")
	different := func(s string) string {
		if s[0] == '0' {
			return "1" + s[1:]
		}
		return "0" + s[1:]
	}

	historySource, unrelatedSync, changedVersionSync := wheelProofSyncHistory(t)
	// The synthetic build commit must have exactly the same proof digests.
	for _, item := range []struct{ path, want string }{
		{snapshot, snapshotDigest}, {graph, graphDigest},
	} {
		raw, err := historySource.Read(item.path)
		if err != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != item.want {
			t.Fatalf("fixture changed proof input %s: %v", item.path, err)
		}
	}

	// The required-resource exclusion is a tripwire at the start of Native:
	// if the proof gate is removed or placed after Native, the error will
	// identify this exclusion instead of the expected proof rejection.
	const excluded = "src/ptsip/schemas/config.json"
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
				name, mode, field, value, want, sync string
				current                              bool
			}{
				{name: "missing-path", mode: "unset", want: "Wheel build requires an absolute independent engine source proof path"},
				{name: "missing-file", mode: "absent", want: "locate independent engine source proof"},
				{name: "wrong-source-sha", field: "source_sha", value: different(source.Revision), want: "independent engine proof does not bind the exact Wheel source and sync revision"},
				{name: "wrong-snapshot-digest", field: "snapshot_sha256", value: different(snapshotDigest), want: "independent engine source proof differs from committed " + snapshot},
				{name: "wrong-graph-digest", field: "dependency_graph_sha256", value: different(graphDigest), want: "independent engine source proof differs from committed " + graph},
				{name: "sync-not-ancestor", sync: unrelatedSync, want: "Wheel source must descend from the version synchronization commit"},
				{name: "sync-version-differs", sync: changedVersionSync, want: "Wheel version source differs from the synchronized source"},
				// A matching fixture may reach the Native tripwire, but it
				// cannot compile, emit a Wheel or stand in for CI evidence.
				{name: "matching-fixture-reaches-native-tripwire", want: nativeError},
				{name: "current-proof-reaches-native-tripwire", current: true, want: nativeError},
				{name: "current-proof-wrong-version-digest", current: true, field: "version_source_sha256", value: different(versionDigest), want: "current engine proof differs from committed src/VERSION"},
				{name: "current-proof-wrong-source", current: true, field: "source_sha", value: different(source.Revision), want: "does not bind the exact Wheel source"},
				{name: "current-proof-wrong-snapshot", current: true, field: "snapshot_sha256", value: different(snapshotDigest), want: "independent engine source proof differs from committed " + snapshot},
				{name: "current-proof-wrong-graph", current: true, field: "dependency_graph_sha256", value: different(graphDigest), want: "independent engine source proof differs from committed " + graph},
				{name: "current-proof-cannot-claim-sync", current: true, field: "sync_sha", value: source.Revision, want: "invalid current engine source assurance proof shape"},
				{name: "unknown-proof-kind", current: true, field: "proof_kind", value: "HISTORICAL_SUCCESS", want: "invalid historical engine synchronization proof shape"},
			} {
				t.Run(tc.name, func(t *testing.T) {
					buildSource, syncSHA := source, source.Revision
					if tc.sync != "" {
						buildSource, syncSHA = historySource, tc.sync
					}
					dir := t.TempDir()
					filename := filepath.Join(dir, "engine-source-verification.json")
					switch tc.mode {
					case "unset":
						filename = ""
					case "absent":
						// Leave the absolute path nonexistent.
					default:
						receipt := map[string]string{
							"source_sha": buildSource.Revision, "sync_sha": syncSHA,
							"snapshot_sha256": snapshotDigest, "dependency_graph_sha256": graphDigest,
						}
						if tc.current {
							delete(receipt, "sync_sha")
							receipt["proof_kind"] = "CURRENT_SOURCE_ASSURANCE"
							receipt["version_source_sha256"] = versionDigest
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
					result, err := pypibuild.Build(t.Context(), buildSource, settings, target, out)
					if err == nil || !strings.Contains(err.Error(), tc.want) {
						t.Fatalf("expected %q before artifact production, got %+v, %v", tc.want, result, err)
					}
					if tc.sync != "" {
						var exit *exec.ExitError
						if !errors.As(err, &exit) || exit.ExitCode() != 1 {
							t.Fatalf("expected Git rejection exit 1, got %v", err)
						}
					}
					if result.Path != "" {
						t.Fatalf("failed Build returned an artifact: %s", result.Path)
					}
					entries, readErr := os.ReadDir(out)
					if readErr != nil || len(entries) != 0 {
						t.Fatalf("rejected Build emitted output: %v, %v", entries, readErr)
					}
					t.Logf("target=%s source=%s sync=%s rejection=%v", target.PlatformTag, buildSource.Revision, syncSHA, err)
				})
			}
		})
	}
}

// wheelProofSyncHistory constructs two synchronization commits in an isolated
// repository. The build commit has exactly the current product tree; only its
// ancestry is synthetic. The checkout's object database is borrowed read-only
// so no specific historic commit, network fetch or real branch is required.
func wheelProofSyncHistory(t *testing.T) (*build.Source, string, string) {
	t.Helper()
	gitCommand := func(dir, input string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
		cmd.Stdin = strings.NewReader(input)
		return cmd.CombinedOutput()
	}
	git := func(dir, input string, args ...string) string {
		t.Helper()
		raw, err := gitCommand(dir, input, args...)
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, raw)
		}
		return strings.TrimSpace(string(raw))
	}
	objects := git(".", "", "rev-parse", "--path-format=absolute", "--git-path", "objects")
	tree := git(".", "", "rev-parse", "HEAD^{tree}")
	repo := t.TempDir()
	git(repo, "", "init", "--object-format=sha1", "--template=")
	git(repo, "", "config", "core.autocrlf", "false")
	git(repo, "", "config", "core.longpaths", "true")
	git(repo, "", "config", "user.name", "Wheel proof test fixture")
	git(repo, "", "config", "user.email", "wheel-proof-fixture@example.invalid")
	git(repo, "", "config", "commit.gpgsign", "false")
	alternates := filepath.Join(repo, ".git", "objects", "info", "alternates")
	if err := os.MkdirAll(filepath.Dir(alternates), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(alternates, []byte(filepath.ToSlash(objects)+"\n"), 0600); err != nil {
		t.Fatal(err)
	}

	// The unrelated commit has identical version and product contents, so
	// rejection must be based on ancestry, not another proof field.
	unrelated := git(repo, "", "commit-tree", tree, "-m", "unrelated synchronization fixture")

	// The second sync commit differs only in the package version source.
	// Restore the original tree in its child, keeping the build source valid.
	version := git(repo, "", "show", tree+":src/VERSION")
	const packagePrefix = "[package]\nversion = \""
	before, rest, ok := strings.Cut(version, packagePrefix)
	if !ok {
		t.Fatal("missing package version in current source")
	}
	oldVersion, after, ok := strings.Cut(rest, "\"")
	if !ok || oldVersion == "" {
		t.Fatal("invalid package version in current source")
	}
	changedVersion := "0.0.0"
	if oldVersion == changedVersion {
		changedVersion = "0.0.1"
	}
	changed := before + packagePrefix + changedVersion + "\"" + after + "\n"
	blob := git(repo, changed, "hash-object", "-w", "--stdin")
	git(repo, "", "read-tree", tree)
	git(repo, "", "update-index", "--cacheinfo", "100644", blob, "src/VERSION")
	changedTree := git(repo, "", "write-tree")
	ancestor := git(repo, "", "commit-tree", changedTree, "-m", "different version synchronization fixture")
	target := git(repo, "", "commit-tree", tree, "-p", ancestor, "-m", "current product tree fixture")
	git(repo, "", "checkout", "--detach", "--force", target)

	// Establish both exact fixture preconditions, including Git's exit
	// status 1 rather than an arbitrary command or missing-object failure.
	assertExit := func(want int, args ...string) {
		t.Helper()
		raw, err := gitCommand(repo, "", args...)
		code := 0
		if err != nil {
			exit, ok := err.(*exec.ExitError)
			if !ok {
				t.Fatalf("git %v: %v: %s", args, err, raw)
			}
			code = exit.ExitCode()
		}
		if code != want {
			t.Fatalf("git %v: exit %d, want %d: %s", args, code, want, raw)
		}
	}
	for _, sha := range []string{unrelated, ancestor, target} {
		if git(repo, "", "cat-file", "-t", sha) != "commit" {
			t.Fatalf("fixture is not a commit: %s", sha)
		}
	}
	assertExit(1, "merge-base", "--is-ancestor", unrelated, target)
	assertExit(0, "diff", "--quiet", unrelated, target, "--", "src/VERSION")
	assertExit(0, "merge-base", "--is-ancestor", ancestor, target)
	assertExit(1, "diff", "--quiet", ancestor, target, "--", "src/VERSION")
	if git(repo, "", "rev-parse", "HEAD^{tree}") != tree ||
		git(repo, "", "status", "--porcelain", "--untracked-files=all") != "" {
		t.Fatal("fixture must be a clean checkout of the exact current product tree")
	}
	source, err := build.OpenSource(t.Context(), repo, target)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })
	return source, unrelated, ancestor
}

// TestCurrentEngineProofGeneration executes the product-owned producer, not a
// fabricated receipt. No historical run, artificial version change, or
// historical-success claim is supplied. The verified current evidence is
// deterministic and tied to the actual source.
func TestCurrentEngineProofGeneration(t *testing.T) {
	git := func(args ...string) []byte {
		t.Helper()
		out, err := exec.CommandContext(t.Context(), "git", args...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	root := strings.TrimSpace(string(git("rev-parse", "--show-toplevel")))
	head := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	run := func() []byte {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "go", "-C", filepath.Join(root, "src/build"), "run", "-mod=readonly", ".", "verify-current-engine-proof", "-root", root)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("actual current proof failed: %v", err)
		}
		return out
	}
	raw := run()
	var proof map[string]string
	if err := json.Unmarshal(raw, &proof); err != nil {
		t.Fatal(err)
	}
	if len(proof) != 5 || proof["proof_kind"] != "CURRENT_SOURCE_ASSURANCE" || proof["source_sha"] != head || proof["sync_sha"] != "" {
		t.Fatalf("invalid current source proof: %v", proof)
	}
	for key, path := range map[string]string{"version_source_sha256": "src/VERSION", "snapshot_sha256": "src/ptsip/engines/contracts/engines_registries/derived-snapshot.json", "dependency_graph_sha256": "src/ptsip/engines/contracts/dependency-graph.json"} {
		actual := fmt.Sprintf("%x", sha256.Sum256(git("show", head+":"+path)))
		if proof[key] != actual {
			t.Fatalf("proof %s does not match exact committed source", key)
		}
	}
	if string(run()) != string(raw) {
		t.Fatal("current assurance is not deterministic")
	}
	// Consume the actual proof via the registered developer build gate.
	dir := t.TempDir()
	filename := filepath.Join(dir, "engine-proof.json")
	if err := os.WriteFile(filename, raw, 0600); err != nil {
		t.Fatal(err)
	}
	source, err := build.OpenSource(t.Context(), root, head)
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if err := source.RequireWheelSourceProof(t.Context(), filename); err != nil {
		t.Fatal(err)
	}
}
