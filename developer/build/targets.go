package build

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
)

type Target struct {
	OS           string
	Architecture string
}

type TargetAvailability struct {
	Target
	Go            bool
	RustTargets   []string
	RustInstalled []string
}

func supportedOS(os string) bool { return os == "windows" || os == "linux" }

func rustTarget(triple string) Target {
	parts := strings.Split(triple, "-")
	if len(parts) < 3 {
		return Target{}
	}
	os := parts[2]
	if parts[1] == "linux" {
		os = "linux" // Rust target names such as arm-linux-androideabi.
	}
	if !supportedOS(os) || strings.Contains(triple, "android") {
		return Target{}
	}
	arch := parts[0]
	switch arch {
	case "x86_64":
		arch = "amd64"
	case "i586", "i686":
		arch = "386"
	case "aarch64":
		arch = "arm64"
	case "arm", "armeb", "armv4t", "armv5te", "armv7", "armv7a", "armv7r", "thumbv7neon":
		arch = "arm"
	case "riscv64gc", "riscv64imac":
		arch = "riscv64"
	case "loongarch64":
		arch = "loong64"
	case "powerpc64":
		arch = "ppc64"
	case "powerpc64le":
		arch = "ppc64le"
	case "mipsel":
		arch = "mipsle"
	case "mips64el":
		arch = "mips64le"
	}
	return Target{OS: os, Architecture: arch}
}

// Inventory reports the union advertised by Go and Rust. An installed
// compiler target says nothing about artifact or runtime verification.
func Inventory(goList, rustList, installedList string) []TargetAvailability {
	entries := map[Target]TargetAvailability{}
	for _, line := range strings.Fields(goList) {
		os, arch, ok := strings.Cut(line, "/")
		if ok && supportedOS(os) && arch != "" {
			t := Target{os, arch}
			entries[t] = TargetAvailability{Target: t, Go: true}
		}
	}
	installed := strings.Fields(installedList)
	for _, triple := range strings.Fields(rustList) {
		t := rustTarget(triple)
		if t.OS == "" {
			continue
		}
		entry := entries[t]
		entry.Target = t
		entry.RustTargets = append(entry.RustTargets, triple)
		if slices.Contains(installed, triple) {
			entry.RustInstalled = append(entry.RustInstalled, triple)
		}
		entries[t] = entry
	}
	all := make([]TargetAvailability, 0, len(entries))
	for _, row := range entries {
		slices.Sort(row.RustTargets)
		row.RustTargets = slices.Compact(row.RustTargets)
		slices.Sort(row.RustInstalled)
		row.RustInstalled = slices.Compact(row.RustInstalled)
		all = append(all, row)
	}
	slices.SortFunc(all, func(a, b TargetAvailability) int {
		if compare := strings.Compare(a.OS, b.OS); compare != 0 {
			return compare
		}
		return strings.Compare(a.Architecture, b.Architecture)
	})
	return all
}

func rustTool(name string) string {
	if current, err := exec.LookPath(name); err == nil {
		return current
	}
	if home, err := os.UserHomeDir(); err == nil {
		base := filepath.Join(home, ".cargo", "bin", name)
		for _, file := range []string{base, base + ".exe"} {
			if meta, err := os.Stat(file); err == nil && meta.Mode().IsRegular() {
				return file
			}
		}
	}
	return name
}

func toolOutput(ctx context.Context, tool string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, tool, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w: %s", filepath.Base(tool), strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

func ToolchainInventory(ctx context.Context) ([]TargetAvailability, error) {
	goTargets, err := toolOutput(ctx, "go", "tool", "dist", "list")
	if err != nil {
		return nil, err
	}
	rustTargets, err := toolOutput(ctx, rustTool("rustc"), "--print", "target-list")
	if err != nil {
		return nil, err
	}
	installed, err := toolOutput(ctx, rustTool("rustup"), "target", "list", "--installed")
	if err != nil {
		return nil, err
	}
	return Inventory(goTargets, rustTargets, installed), nil
}
