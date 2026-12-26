package pypi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
)

var (
	manyLinuxX8664   = regexp.MustCompile(`^manylinux_[1-9][0-9]*_(0|[1-9][0-9]*)_x86_64$`)
	manyLinuxAArch64 = regexp.MustCompile(`^manylinux_[1-9][0-9]*_(0|[1-9][0-9]*)_aarch64$`)
)

// AuditLinuxWheel checks the actual ELF dependencies with PyPA auditwheel
// 6.8 or newer. The selected tag must equal its observed compatibility floor.
// The auditor is a developer tool only and never becomes a Wheel dependency.
func AuditLinuxWheel(ctx context.Context, filename, expectedTag string) error {
	matching := runtime.GOARCH == "amd64" && manyLinuxX8664.MatchString(expectedTag) ||
		runtime.GOARCH == "arm64" && manyLinuxAArch64.MatchString(expectedTag)
	if runtime.GOOS != "linux" || !matching {
		return fmt.Errorf("manylinux compatibility requires a matching native Linux auditor and selected architecture tag: host=%s/%s tag=%s", runtime.GOOS, runtime.GOARCH, expectedTag)
	}
	filename, err := filepath.Abs(filename)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "auditwheel", "show", "--json", filename)
	var diagnostic bytes.Buffer
	cmd.Stderr = &diagnostic
	raw, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("auditwheel show --json failed: %w: %s", err, diagnostic.String())
	}
	var report struct {
		Version        int    `json:"version"`
		Wheel          string `json:"wheel"`
		Pure           *bool  `json:"pure"`
		OverallTag     string `json:"overall_tag"`
		UnsupportedISA *bool  `json:"unsupported_isa"`
		Executable     *bool  `json:"executable_stack"`
	}
	if err := json.Unmarshal(raw, &report); err != nil {
		return fmt.Errorf("invalid auditwheel ABI report: %w", err)
	}
	if (report.Version != 1 && report.Version != 2) || report.Wheel != filepath.Base(filename) ||
		report.Pure == nil || *report.Pure || report.UnsupportedISA == nil || *report.UnsupportedISA ||
		(report.Executable != nil && *report.Executable) || report.OverallTag != expectedTag {
		return fmt.Errorf("auditwheel ABI floor %q does not establish selected tag %q for %s", report.OverallTag, expectedTag, filepath.Base(filename))
	}
	return nil
}
