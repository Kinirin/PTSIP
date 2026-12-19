package pypi_test

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/contractfile"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	pypibuild "github.com/Kinirin/PTSIP/developer/build/pypi"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// Mutate only the existing target array; preserve the complete original entry
// and every unrelated fixture field. No operational config is written.
func pypiMembershipFixture(t *testing.T, fixture string, duplicate bool, alternate pypi.WheelTarget) string {
	t.Helper()
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(fixture), &doc); err != nil {
		t.Fatal(err)
	}
	fields, key := doc, "wheel_targets"
	var targets []json.RawMessage
	if err := json.Unmarshal(fields[key], &targets); err != nil || len(targets) != 1 {
		t.Fatalf("expected one original target: %v, %v", targets, err)
	}
	addition := targets[0]
	if !duplicate {
		var err error
		addition, err = json.Marshal(alternate)
		if err != nil {
			t.Fatal(err)
		}
	}
	var err error
	fields[key], err = json.Marshal(append(targets, addition))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// The platform owner deliberately wraps schema errors. Inspect the same
// underlying contractfile.Decode path to establish the specific rejection.
func pypiRequireDuplicateTarget(t *testing.T, root string) {
	t.Helper()
	var document map[string]any
	err := contractfile.Decode(root, pypi.ConfigPath, ".github/release-config/pypi.schema.json", &document)
	var validation *jsonschema.ValidationError
	if !errors.As(err, &validation) {
		t.Fatalf("expected schema validation error, got %v", err)
	}
	leaves := 0
	var inspect func(*jsonschema.ValidationError)
	inspect = func(e *jsonschema.ValidationError) {
		if len(e.Causes) != 0 {
			for _, cause := range e.Causes {
				inspect(cause)
			}
			return
		}
		leaves++
		if !slices.Equal(e.InstanceLocation, []string{"wheel_targets"}) || !slices.Equal(e.ErrorKind.KeywordPath(), []string{"uniqueItems"}) {
			t.Fatalf("unexpected schema rejection: location=%v keyword=%v error=%v", e.InstanceLocation, e.ErrorKind.KeywordPath(), e)
		}
	}
	inspect(validation)
	if leaves != 1 {
		t.Fatalf("wanted one duplicate-target violation, got %d: %v", leaves, err)
	}
	t.Logf("schema rejected duplicate wheel_targets: %v", err)
}

func TestPyPIPlatformTargetMembership(t *testing.T) {
	root, fixture := distributionFixture(t)
	selected := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "win_amd64", NativeTarget: pypi.NativeTarget{OS: "windows", Architecture: "amd64"}}
	alternate := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "manylinux_2_34_x86_64", NativeTarget: pypi.NativeTarget{OS: "linux", Architecture: "amd64"}}
	saveSettings(t, root, fixture)
	config, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	settings := config.BuildInput()
	if !slices.Equal(settings.Targets, []pypi.WheelTarget{selected}) || settings.VersionSource != build.PackageVersionRef || settings.ProjectNameRef != "pyproject.toml#project.name" || settings.RequiresPythonRef != "pyproject.toml#project.requires-python" {
		t.Fatalf("TM-01 configured projection: %+v", settings)
	}
	t.Logf("TM-01 configured target=%+v; alternate=%+v; configuration is not a runtime support claim", selected, alternate)

	t.Run("TM02_duplicate_target", func(t *testing.T) {
		saveSettings(t, root, pypiMembershipFixture(t, fixture, true, alternate))
		defer saveSettings(t, root, fixture)
		_, err := pypi.LoadConfig(root, pypi.ConfigPath)
		var failure pypi.Issue
		if !errors.As(err, &failure) || failure.Kind != "invalid-index-settings" {
			t.Fatalf("expected invalid-index-settings, got %v", err)
		}
		pypiRequireDuplicateTarget(t, root)
		t.Logf("TM-02 platform rejected: %v", err)
	})

	// Validate the alternate with the very same fixture before using it as a
	// negative. The only meaningful configuration change is membership.
	saveSettings(t, root, pypiMembershipFixture(t, fixture, false, alternate))
	expanded, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		t.Fatalf("alternate must be a valid target: %v", err)
	}
	expandedSettings := expanded.BuildInput()
	if !slices.Equal(expandedSettings.Targets, []pypi.WheelTarget{selected, alternate}) {
		t.Fatalf("expanded target projection: %+v", expandedSettings)
	}
	expandedSettings.Targets = settings.Targets
	if !reflect.DeepEqual(expandedSettings, settings) {
		t.Fatal("membership fixture changed other Build inputs")
	}
	saveSettings(t, root, fixture)
	// Both amd64 tuples have existing runtime mappings. No native Build or
	// support verdict is needed to verify the target-membership gate.
	if _, _, ok := build.NativeRuntimeTarget(build.Target{OS: alternate.NativeTarget.OS, Architecture: alternate.NativeTarget.Architecture}); !ok {
		t.Fatal("alternate target must have an existing runtime mapping")
	}
	repo := testrepo.Root(t)
	head, err := exec.CommandContext(t.Context(), "git", "-C", repo, "rev-parse", "--verify", "HEAD^{commit}").Output()
	if err != nil {
		t.Fatal(err)
	}
	source, err := build.OpenSource(t.Context(), repo, strings.TrimSpace(string(head)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })
	version := source.Versions.DistributionVersion()
	if version == "" || source.Revision != strings.TrimSpace(string(head)) {
		t.Fatal("invalid exact source/version")
	}
	project, err := pypibuild.ProjectMetadata(source)
	if err != nil || project.Name != "PTSIP" || project.RequiresPython == "" {
		t.Fatalf("canonical project metadata: %+v, %v", project, err)
	}

	t.Run("TM03_unconfigured_build", func(t *testing.T) {
		out := t.TempDir()
		result, err := pypibuild.Build(t.Context(), source, settings, alternate, out)
		want := "configured PyPI wheel target and canonical metadata references are required"
		if err == nil || err.Error() != want {
			t.Fatalf("expected membership rejection %q, got %+v, %v", want, result, err)
		}
		entries, readErr := os.ReadDir(out)
		if result.Path != "" || result.Handoff.Size() != 0 || readErr != nil || len(entries) != 0 {
			t.Fatalf("rejected Build emitted output: %+v, %v, %v", result, entries, readErr)
		}
		t.Logf("TM-03 source=%s version=%s target=%+v rejection=%v; no artifact", source.Revision, version, alternate, err)
	})

	// Synthetic bytes exercise only producer identity and byte measurement;
	// they are not a native artifact, installed verification or publication.
	const contents = "synthetic-pypi-target-membership-fixture"
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
	request := pypi.WheelProduction{Project: project.Name, Release: version, GitCommit: source.Revision, RequestedTag: alternate}
	candidate := pypi.WheelFile{Filename: "ptsip-" + version + "-py3-none-manylinux_2_34_x86_64.whl", Compatibility: request.RequestedTag, Revision: request.GitCommit, Version: request.Release, BytesSHA256: digest}
	handoff, err := pypi.ValidateWheelOutput(request, candidate, strings.NewReader(contents))
	if err != nil || handoff.Wheel() != candidate || handoff.Size() != int64(len(contents)) || handoff.Checks() != (pypi.WheelChecks{FilenameAndTagsMatch: true, BytesMatchDigest: true}) {
		t.Fatalf("valid alternate producer output: %+v, %v", handoff, err)
	}
	t.Logf("TM-04 producer accepted alternate coordinates and synthetic bytes: source=%s digest=%s size=%d", source.Revision, digest, handoff.Size())

	t.Run("TM05_unconfigured_handoff", func(t *testing.T) {
		_, err := config.VerificationInput(handoff)
		var failure pypi.Issue
		if !errors.As(err, &failure) || failure.Kind != "unverified-wheel-handoff" {
			t.Fatalf("wanted unverified-wheel-handoff, got %v", err)
		}
		t.Logf("TM-05 rejected producer-valid unconfigured handoff: %v", err)
	})
	t.Run("TM06_configured_same_handoff", func(t *testing.T) {
		input, err := expanded.VerificationInput(handoff)
		if err != nil || input.Wheel != candidate || input.ProducerChecks != handoff.Checks() || !slices.Equal(input.InstallChecks, []string{"fixture-wheel-start"}) {
			t.Fatalf("same producer handoff must pass after adding membership: %+v, %v", input, err)
		}
		t.Logf("TM-06 identical handoff accepted with expanded membership; digest=%s", digest)
	})
}
