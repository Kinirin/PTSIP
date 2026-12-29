package pipeline_test

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/build"
)

func TestExactSource(t *testing.T) {
	revision, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := build.OpenSource(t.Context(), ".", "HEAD"); err == nil {
		t.Fatal("accepted symbolic revision in exact-source entry point")
	}
	source, err := build.OpenSource(t.Context(), ".", strings.TrimSpace(string(revision)))
	if err != nil {
		t.Fatal(err)
	}
	defer source.Close()
	if _, err := source.Read("src/policy/index.yaml"); err == nil || !strings.Contains(err.Error(), "invalid committed product input") {
		t.Fatalf("retired policy supply input was accepted: %v", err)
	}
	if source.Versions.PackageVersion == "" || source.Versions.ToolVersion == "" {
		t.Fatal("canonical versions are empty")
	}
	members, err := source.Resources(build.Composition{
		Resources: []build.ResourceRef{{Path: "src/ptsip/engines/index.json", Pointer: "/official_engine_entries/0"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{
		"ptsip/VERSION",
		"ptsip/schemas/config.json",
		"ptsip/engines/index.json",
		"ptsip/engines/validation/profile-transitions.json",
		"ptsip/engines/contracts/engines_registries/derived-snapshot.json",
		"ptsip/engines/contracts/engines_registries/official-static.json",
		"ptsip/engines/contracts/engines_registries/official-execution.json",
		"ptsip/engines/discovery/transport.json",
		"ptsip/engines/discovery/profile-support.json",
		"ptsip/common_contract/registry/manifest.json",
	} {
		if len(members[name].Data) == 0 {
			t.Errorf("missing committed product input %s", name)
		}
	}
	// The existing independent verifier requires these exact committed
	// resources. They must not depend on a release build-composition contract.
	for _, name := range []string{
		"ptsip/engines/validation/profile-transitions.json",
		"ptsip/engines/contracts/engines_registries/derived-snapshot.json",
	} {
		raw, err := source.Read("src/" + name)
		if err != nil || len(raw) == 0 || !bytes.Equal(members[name].Data, raw) {
			t.Fatalf("registered engine resource not supplied byte-for-byte: %s (%v)", name, err)
		}
		if _, err := source.Resources(build.Composition{Excludes: []string{"src/" + name}}); err == nil {
			t.Fatalf("required engine resource can be excluded: %s", name)
		}
	}
	for name := range members {
		if name == "ptsip/support/policy" || strings.HasPrefix(name, "ptsip/support/policy/") {
			t.Errorf("Support Feature Policy source must not be staged: %s", name)
		}
	}
	t.Logf("verified %d committed resource members for %s", len(members), source.Revision)
	if _, err := source.Resources(build.Composition{Excludes: []string{"src/ptsip/schemas/config.json"}}); err == nil {
		t.Fatal("the registered schema config is an installed resource and cannot be excluded")
	}
}

func TestToolchainTargetInventory(t *testing.T) {
	got := build.Inventory(
		"linux/amd64\nlinux/loong64\nwindows/amd64\nwindows/arm64\ndarwin/arm64\n",
		"x86_64-pc-windows-msvc\nx86_64-unknown-linux-gnu\naarch64-pc-windows-msvc\nloongarch64-unknown-linux-gnu\ncsky-unknown-linux-gnuabiv2\naarch64-linux-android\n",
		"x86_64-pc-windows-msvc\n",
	)
	if len(got) != 5 {
		t.Fatalf("expected Windows/Linux candidates only, got %+v", got)
	}
	if got[1].Architecture != "csky" || got[1].Go || len(got[1].RustTargets) != 1 {
		t.Fatalf("Rust-only target was lost: %+v", got[1])
	}
	if got[3].Target != (build.Target{OS: "windows", Architecture: "amd64"}) || len(got[3].RustInstalled) != 1 {
		t.Fatalf("installed Windows target missing: %+v", got[3])
	}
}
