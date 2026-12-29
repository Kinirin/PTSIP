package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type NativeProduct struct {
	Files         Members
	Programs      Members
	License       Members
	EngineOrigins []byte
}

// NativeRuntimeTarget is the tuple understood by the installed product
// diagnostics. ToolchainInventory separately lists all candidate targets.
func NativeRuntimeTarget(target Target) (triple, platform string, ok bool) {
	switch target {
	case Target{"windows", "amd64"}:
		return "x86_64-pc-windows-msvc", "windows-x64", true
	case Target{"linux", "amd64"}:
		return "x86_64-unknown-linux-gnu", "linux-x64", true
	case Target{"linux", "arm64"}:
		return "aarch64-unknown-linux-gnu", "linux-arm64", true
	default:
		return "", "", false
	}
}

// Native composes and compiles the exact product inputs. No previous build
// artifact, installed developer tool or legacy package backend is consulted.
func (s *Source) Native(ctx context.Context, target Target, composition Composition) (NativeProduct, error) {
	product := NativeProduct{Programs: Members{}}
	triple, platform, ok := NativeRuntimeTarget(target)
	if !ok {
		return product, fmt.Errorf("native installed diagnostic target unavailable for %s/%s; target is unverified", target.OS, target.Architecture)
	}
	files, err := s.Resources(composition)
	if err != nil {
		return product, err
	}
	product.Files = files
	product.License, err = s.LicenseResources()
	if err != nil {
		return product, err
	}
	if len(product.License) == 0 {
		return product, errors.New("missing committed product licenses")
	}
	targets, err := ToolchainInventory(ctx)
	if err != nil {
		return product, err
	}
	if !slices.ContainsFunc(targets, func(row TargetAvailability) bool {
		return row.Target == target && row.Go && slices.Contains(row.RustInstalled, triple)
	}) {
		return product, fmt.Errorf("no installed Go/Rust target pair for %s/%s (%s)", target.OS, target.Architecture, triple)
	}
	scratch, err := os.MkdirTemp("", "ptsip-native-build-")
	if err != nil {
		return product, err
	}
	defer os.RemoveAll(scratch)
	suffix := ""
	if target.OS == "windows" {
		suffix = ".exe"
	}
	toolFlags := "-s -w -X main.toolVersion=" + s.Versions.ToolVersion
	registryFlags := "-s -w -X main.sourceRevision=" + s.Revision + " -X main.registryDigest=" + digest(files["ptsip/common_contract/registry/manifest.json"].Data)
	builds := []struct {
		name, dir, pkg, flags string
	}{
		{"ptsip", productPrefix, ".", toolFlags},
		{"ptsip-app", productPrefix, "./app/cmd/ptsip-app", toolFlags},
		{"ptsip-common-contract", productPrefix + "common_contract", "./cmd/ptsip-common-contract", registryFlags},
	}
	for _, build := range builds {
		name := build.name + suffix
		out := filepath.Join(scratch, name)
		cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-trimpath", "-buildvcs=false", "-ldflags", build.flags, "-o", out, build.pkg)
		cmd.Dir = filepath.Join(s.root, filepath.FromSlash(build.dir))
		cmd.Env = append(os.Environ(), "GOOS="+target.OS, "GOARCH="+target.Architecture, "CGO_ENABLED=0", "GOWORK=off")
		// Check the selected target's actual compiled dependency graph, not
		// the contents or mere presence of a legacy source file.
		deps := exec.CommandContext(ctx, "go", "list", "-mod=readonly", "-deps", "-f", "{{.ImportPath}}", build.pkg)
		deps.Dir, deps.Env = cmd.Dir, cmd.Env
		if err := verifyNativeGoDependencies(deps); err != nil {
			return product, err
		}
		if err := run(cmd); err != nil {
			return product, err
		}
		binary, err := os.ReadFile(out)
		if err != nil {
			return product, err
		}
		if build.name == "ptsip-common-contract" {
			product.Files["ptsip/common_contract/"+name] = Member{Data: binary, Executable: true}
			origin, err := jsonBytes(map[string]any{
				"format":          "ptsip-common-contract-wheel-origin/v1",
				"source_revision": s.Revision, "source_sha": s.Revision,
				"binary": name, "binary_sha256": digest(binary),
				"registry_sha256": digest(files["ptsip/common_contract/registry/manifest.json"].Data),
			})
			if err != nil {
				return product, err
			}
			product.Files["ptsip/common_contract/origin.json"] = Member{Data: origin}
			continue
		}
		product.Programs[name] = Member{Data: binary, Executable: true}
		if build.name == "ptsip" {
			product.Programs["ptsip-go"+suffix] = product.Programs[name]
		}
	}
	index, err := s.engineIndex()
	if err != nil {
		return product, err
	}
	origins := map[string]any{}
	for _, engine := range index.Engines {
		kind := strings.ToLower(engine.Kind)
		entrypoint := "ptsip-engine-" + kind
		cmd := exec.CommandContext(ctx, rustTool("cargo"), "build", "--locked", "--release", "--target", triple,
			"--manifest-path", filepath.Join(s.root, filepath.FromSlash(engine.CargoManifest)), "--target-dir", scratch, "--bin", entrypoint)
		cmd.Dir = filepath.Join(s.root, filepath.FromSlash(path.Dir(engine.CargoManifest)))
		if err := run(cmd); err != nil {
			return product, err
		}
		name := entrypoint + suffix
		binary, err := os.ReadFile(filepath.Join(scratch, triple, "release", name))
		if err != nil {
			return product, err
		}
		product.Programs[name] = Member{Data: binary, Executable: true}
		// Installed runtime's engine-origin resource. Values are projection
		// evidence of build inputs and binary bytes, independent of publication.
		origins[kind] = map[string]any{"schema_version": "ptsip-independent-wheel-origin/v1",
			"engine_id": engine.ID, "engine_version": engine.Version, "source_sha": s.Revision,
			"binary_sha256": digest(binary), "host_target": triple, "entrypoint": name, "execution_authorized": false}
	}
	product.EngineOrigins, err = jsonBytes(map[string]any{"schema_version": "ptsip-bundled-engine-origins/v1",
		"engines": origins, "package_version": s.Versions.DistributionVersion(), "platform": platform, "execution_authorized": false})
	return product, err
}

// verifyNativeGoDependencies enforces the approved source compatibility
// retirement on actual Go package dependencies. Registered resource supply
// remains independently verified by Source.Resources.
func verifyNativeGoDependencies(cmd *exec.Cmd) error {
	output, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("resolve native Go dependencies in %s: %w", cmd.Dir, err)
	}
	const retired = "github.com/Kinirin/PTSIP/src/ptsip/source_compat"
	for _, dependency := range strings.Fields(string(output)) {
		if dependency == retired || strings.HasPrefix(dependency, retired+"/") {
			return fmt.Errorf("native product imports retired Profile compatibility package %s; complete WU-14 consumer closure before packaging", dependency)
		}
	}
	return nil
}

func run(cmd *exec.Cmd) error {
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%s in %s: %w: %s", filepath.Base(cmd.Path), cmd.Dir, err, output)
	}
	return nil
}

func jsonBytes(value any) ([]byte, error) {
	raw, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(raw, '\n'), nil
}
