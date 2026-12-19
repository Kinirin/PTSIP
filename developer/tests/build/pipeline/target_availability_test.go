package pipeline_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

// One portable fixture executable is copied under the three compiler names.
// It accepts only the real inventory commands and records every invocation.
// A failing tool writes plausible inventory output as well as an error: the
// CLI must discard that output rather than emit a successful partial report.
const availabilityToolSource = `package main
import (
    "fmt"
    "os"
    "path/filepath"
    "strings"
)
func main() {
    tool := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
    args := strings.Join(os.Args[1:], " ")
    trace, err := os.OpenFile(os.Getenv("PTSIP_TA_TRACE"), os.O_WRONLY|os.O_APPEND, 0600)
    if err != nil { panic(err) }
    if _, err := fmt.Fprintln(trace, tool + " " + args); err != nil { panic(err) }
    if err := trace.Close(); err != nil { panic(err) }
    var want, output string
    switch tool {
    case "go": want, output = "tool dist list", os.Getenv("PTSIP_TA_GO")
    case "rustc": want, output = "--print target-list", os.Getenv("PTSIP_TA_RUST")
    case "rustup": want, output = "target list --installed", os.Getenv("PTSIP_TA_INSTALLED")
    default: panic("unexpected fixture tool: " + tool)
    }
    if args != want { panic("unexpected fixture arguments: " + args) }
    fmt.Print(output)
    if os.Getenv("PTSIP_TA_FAIL") == tool {
        fmt.Fprintln(os.Stderr, "TA_FIXTURE_TOOL_EXIT_23:" + tool)
        os.Exit(23)
    }
}
`

type availabilityFixture struct {
	goList, rustList, installedList string
}

// The expected reports are literal, ordered JSON rows. They intentionally do
// not call Inventory or NativeRuntimeTarget to derive the test oracle.
const availabilityUnionJSON = `[
 {"OS":"linux","Architecture":"amd64","Go":true,"RustTargets":["x86_64-unknown-linux-gnu","x86_64-unknown-linux-musl"],"RustInstalled":["x86_64-unknown-linux-gnu","x86_64-unknown-linux-musl"],"product_runtime_target":"x86_64-unknown-linux-gnu","evidence":"UNVERIFIED"},
 {"OS":"linux","Architecture":"arm64","Go":true,"RustTargets":["aarch64-unknown-linux-gnu"],"RustInstalled":["aarch64-unknown-linux-gnu"],"product_runtime_target":"aarch64-unknown-linux-gnu","evidence":"UNVERIFIED"},
 {"OS":"linux","Architecture":"csky","Go":false,"RustTargets":["csky-unknown-linux-gnuabiv2"],"RustInstalled":null,"evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"},
 {"OS":"windows","Architecture":"386","Go":true,"RustTargets":null,"RustInstalled":null,"evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"},
 {"OS":"windows","Architecture":"amd64","Go":true,"RustTargets":["x86_64-pc-windows-gnu","x86_64-pc-windows-msvc"],"RustInstalled":["x86_64-pc-windows-msvc"],"product_runtime_target":"x86_64-pc-windows-msvc","evidence":"UNVERIFIED"}
]`

func TestTargetAvailabilityCLI(t *testing.T) {
	// Compile the real entrypoint and the fixture helper once, using the same
	// installed Go toolchain as this test. No module/toolchain downloads.
	root := testrepo.Root(t)
	bin := t.TempDir()
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	goTool := filepath.Join(runtime.GOROOT(), "bin", "go"+suffix)
	cli := filepath.Join(bin, "ptsip-build"+suffix)
	helper := filepath.Join(bin, "fixture-tool"+suffix)
	// The helper is built from a temporary standalone stdlib-only source.
	helperSource := filepath.Join(bin, "fixture-tool.go")
	if err := os.WriteFile(helperSource, []byte(availabilityToolSource), 0600); err != nil {
		t.Fatal(err)
	}
	compile := func(dir, moduleMode string, args ...string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, goTool, args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GOROOT="+runtime.GOROOT(), "GOTOOLCHAIN=local", "GOENV=off", "GOWORK=off",
			"GOFLAGS=", "GO111MODULE="+moduleMode, "GOPROXY=off", "GONOPROXY=none",
			"GOPRIVATE=", "GOSUMDB=off", "GOVCS=*:off", "CGO_ENABLED=0",
			"GOOS="+runtime.GOOS, "GOARCH="+runtime.GOARCH,
		)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("prepare local test executable (not inventory behavior): %v\n%s", err, output)
		}
	}
	compile(filepath.Join(root, "developer", "build"), "on", "build", "-mod=readonly", "-o", cli, "./cmd/ptsip-build")
	compile(bin, "off", "build", "-o", helper, helperSource)
	helperBytes, err := os.ReadFile(helper)
	if err != nil {
		t.Fatal(err)
	}

	// Do not alter the test process's PATH or home. Each real CLI invocation
	// receives its own private compiler directory, empty working directory,
	// empty home (including the .cargo/bin fallback), and trace file.
	type observation struct {
		stdout, stderr, trace string
		err                   error
	}
	run := func(t *testing.T, fixture availabilityFixture, fail, missing string) observation {
		t.Helper()
		sandbox := t.TempDir()
		tools := filepath.Join(sandbox, "tools")
		home := filepath.Join(sandbox, "home")
		work := filepath.Join(sandbox, "work")
		for _, dir := range []string{tools, filepath.Join(home, ".cargo", "bin"), work} {
			if err := os.MkdirAll(dir, 0700); err != nil {
				t.Fatal(err)
			}
		}
		for _, tool := range []string{"go", "rustc", "rustup"} {
			if tool == missing {
				continue
			}
			if err := os.WriteFile(filepath.Join(tools, tool+suffix), helperBytes, 0700); err != nil {
				t.Fatal(err)
			}
		}
		traceFile := filepath.Join(sandbox, "trace.txt")
		if err := os.WriteFile(traceFile, nil, 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, cli, "--list-targets")
		cmd.Dir = work
		cmd.Env = append(os.Environ(),
			"PATH="+tools, "PATHEXT=.EXE", "NoDefaultCurrentDirectoryInExePath=1",
			"HOME="+home, "USERPROFILE="+home, "CARGO_HOME="+filepath.Join(home, ".cargo"),
			"RUSTUP_HOME="+filepath.Join(home, ".rustup"), "PTSIP_TA_TRACE="+traceFile,
			"PTSIP_TA_GO="+fixture.goList, "PTSIP_TA_RUST="+fixture.rustList,
			"PTSIP_TA_INSTALLED="+fixture.installedList, "PTSIP_TA_FAIL="+fail,
		)
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		runErr := cmd.Run()
		if ctx.Err() != nil {
			t.Fatalf("inventory CLI did not finish: %v", ctx.Err())
		}
		trace, err := os.ReadFile(traceFile)
		if err != nil {
			t.Fatal(err)
		}
		return observation{stdout.String(), stderr.String(), string(trace), runErr}
	}

	commands := []string{"go tool dist list", "rustc --print target-list", "rustup target list --installed"}
	checkTrace := func(t *testing.T, got string, want []string) {
		t.Helper()
		// A fresh empty trace also represents zero calls when the first tool
		// cannot be found. Compare the whole trace, including argument order.
		expected := ""
		if len(want) > 0 {
			expected = strings.Join(want, "\n") + "\n"
		}
		if strings.ReplaceAll(got, "\r\n", "\n") != expected {
			t.Fatalf("unexpected compiler invocations: got %q, want %q", got, expected)
		}
	}

	// Includes common, Go-only, Rust-only, installed-only, unrelated OS and
	// Android triples. The installed-only Windows ABI variant and RISC-V
	// triple must not appear as advertised or installed inventory facts.
	union := availabilityFixture{
		goList:        "windows/amd64\nlinux/arm64\nlinux/amd64\nwindows/386\nlinux/amd64\ndarwin/arm64\nfreebsd/amd64\nandroid/arm64\n",
		rustList:      "x86_64-pc-windows-msvc\ncsky-unknown-linux-gnuabiv2\nx86_64-unknown-linux-musl\naarch64-linux-android\nx86_64-pc-windows-gnu\naarch64-unknown-linux-gnu\nx86_64-unknown-linux-gnu\nx86_64-pc-windows-msvc\nx86_64-unknown-linux-gnu\nx86_64-apple-darwin\nx86_64-unknown-freebsd\n",
		installedList: "x86_64-pc-windows-msvc\nx86_64-unknown-linux-musl\nx86_64-pc-windows-gnullvm\nx86_64-unknown-linux-gnu\naarch64-unknown-linux-gnu\nx86_64-pc-windows-msvc\nriscv64gc-unknown-linux-gnu\naarch64-linux-android\n",
	}
	permuted := availabilityFixture{
		goList:        "android/arm64\nfreebsd/amd64\ndarwin/arm64\nwindows/386\nlinux/amd64\nlinux/arm64\nwindows/amd64\n",
		rustList:      "x86_64-unknown-freebsd\nx86_64-apple-darwin\nx86_64-unknown-linux-gnu\naarch64-unknown-linux-gnu\nx86_64-pc-windows-gnu\naarch64-linux-android\nx86_64-unknown-linux-musl\ncsky-unknown-linux-gnuabiv2\nx86_64-pc-windows-msvc\n",
		installedList: "aarch64-linux-android\nriscv64gc-unknown-linux-gnu\naarch64-unknown-linux-gnu\nx86_64-unknown-linux-gnu\nx86_64-pc-windows-gnullvm\nx86_64-unknown-linux-musl\nx86_64-pc-windows-msvc\n",
	}
	const windowsAdvertised = "x86_64-pc-windows-gnu\nx86_64-pc-windows-msvc\n"
	for _, tc := range []struct {
		name    string
		fixture availabilityFixture
		want    string
	}{
		{"TA01_TA02_TA03_complete_union", union, availabilityUnionJSON},
		{"TA02_permuted_deduplicated_union", permuted, availabilityUnionJSON},
		{"TA04_TA05_TA06_exact_msvc", availabilityFixture{"windows/amd64\n", windowsAdvertised, "x86_64-pc-windows-msvc\n"},
			`[{"OS":"windows","Architecture":"amd64","Go":true,"RustTargets":["x86_64-pc-windows-gnu","x86_64-pc-windows-msvc"],"RustInstalled":["x86_64-pc-windows-msvc"],"product_runtime_target":"x86_64-pc-windows-msvc","evidence":"UNVERIFIED"}]`},
		{"TA06_absent_go", availabilityFixture{"", windowsAdvertised, "x86_64-pc-windows-msvc\n"},
			`[{"OS":"windows","Architecture":"amd64","Go":false,"RustTargets":["x86_64-pc-windows-gnu","x86_64-pc-windows-msvc"],"RustInstalled":["x86_64-pc-windows-msvc"],"product_runtime_target":"x86_64-pc-windows-msvc","evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"}]`},
		{"TA06_missing_required_install", availabilityFixture{"windows/amd64\n", windowsAdvertised, ""},
			`[{"OS":"windows","Architecture":"amd64","Go":true,"RustTargets":["x86_64-pc-windows-gnu","x86_64-pc-windows-msvc"],"RustInstalled":null,"product_runtime_target":"x86_64-pc-windows-msvc","evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"}]`},
		{"TA04_TA06_gnu_only_install", availabilityFixture{"windows/amd64\n", windowsAdvertised, "x86_64-pc-windows-gnu\n"},
			`[{"OS":"windows","Architecture":"amd64","Go":true,"RustTargets":["x86_64-pc-windows-gnu","x86_64-pc-windows-msvc"],"RustInstalled":["x86_64-pc-windows-gnu"],"product_runtime_target":"x86_64-pc-windows-msvc","evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"}]`},
		{"TA05_TA06_linux_mapped", availabilityFixture{"linux/amd64\n", "x86_64-unknown-linux-gnu\n", "x86_64-unknown-linux-gnu\n"},
			`[{"OS":"linux","Architecture":"amd64","Go":true,"RustTargets":["x86_64-unknown-linux-gnu"],"RustInstalled":["x86_64-unknown-linux-gnu"],"product_runtime_target":"x86_64-unknown-linux-gnu","evidence":"UNVERIFIED"}]`},
		{"TA04_TA05_TA06_linux_arm64_exact_gnu", availabilityFixture{"linux/arm64\n", "aarch64-unknown-linux-gnu\naarch64-unknown-linux-musl\n", "aarch64-unknown-linux-gnu\n"},
			`[{"OS":"linux","Architecture":"arm64","Go":true,"RustTargets":["aarch64-unknown-linux-gnu","aarch64-unknown-linux-musl"],"RustInstalled":["aarch64-unknown-linux-gnu"],"product_runtime_target":"aarch64-unknown-linux-gnu","evidence":"UNVERIFIED"}]`},
		{"TA04_TA06_linux_arm64_musl_only", availabilityFixture{"linux/arm64\n", "aarch64-unknown-linux-gnu\naarch64-unknown-linux-musl\n", "aarch64-unknown-linux-musl\n"},
			`[{"OS":"linux","Architecture":"arm64","Go":true,"RustTargets":["aarch64-unknown-linux-gnu","aarch64-unknown-linux-musl"],"RustInstalled":["aarch64-unknown-linux-musl"],"product_runtime_target":"aarch64-unknown-linux-gnu","evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"}]`},
		{"TA05_TA06_windows_arm64_unmapped", availabilityFixture{"windows/arm64\n", "aarch64-pc-windows-msvc\n", "aarch64-pc-windows-msvc\n"},
			`[{"OS":"windows","Architecture":"arm64","Go":true,"RustTargets":["aarch64-pc-windows-msvc"],"RustInstalled":["aarch64-pc-windows-msvc"],"evidence":"UNAVAILABLE_FOR_LOCAL_BUILD"}]`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			obs := run(t, tc.fixture, "", "")
			if obs.err != nil || obs.stderr != "" {
				t.Fatalf("inventory CLI failed: %v, stderr=%q, stdout=%q", obs.err, obs.stderr, obs.stdout)
			}
			checkTrace(t, obs.trace, commands)
			var got, want []map[string]any
			if err := json.Unmarshal([]byte(obs.stdout), &got); err != nil {
				t.Fatalf("invalid CLI JSON: %v: %q", err, obs.stdout)
			}
			if err := json.Unmarshal([]byte(tc.want), &want); err != nil {
				t.Fatalf("invalid expected fixture JSON: %v", err)
			}
			// Compare every row, field and slice in order, including exact
			// omission of the runtime key rather than an empty or null value.
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("inventory report mismatch:\ngot: %s\nwant: %s", obs.stdout, tc.want)
			}
			t.Logf("CLI exit=0 calls=%q report=%s", obs.trace, strings.TrimSpace(obs.stdout))
		})
	}

	// The same valid union fixture succeeds above. Only the named tool's
	// execution or lookup is changed; trace checks prove where it stopped.
	for i, tool := range []string{"go", "rustc", "rustup"} {
		for _, mode := range []string{"nonzero_exit", "lookup_failure"} {
			t.Run("TA07_"+tool+"_"+mode, func(t *testing.T) {
				fail, missing := "", ""
				wantCalls := commands[:i]
				if mode == "nonzero_exit" {
					fail = tool
					wantCalls = commands[:i+1]
				} else {
					missing = tool
				}
				obs := run(t, union, fail, missing)
				var exit *exec.ExitError
				if !errors.As(obs.err, &exit) || exit.ExitCode() != 1 || obs.stdout != "" {
					t.Fatalf("wanted CLI exit 1 without partial report: err=%v, stdout=%q, stderr=%q", obs.err, obs.stdout, obs.stderr)
				}
				checkTrace(t, obs.trace, wantCalls)
				// toolOutput wraps the failing command and preserves the reason.
				command := commands[i]
				if !strings.Contains(obs.stderr, command+":") &&
					!strings.Contains(obs.stderr, tool+".exe"+strings.TrimPrefix(command, tool)+":") {
					t.Fatalf("error does not identify the failing inventory operation: %q", obs.stderr)
				}
				if mode == "nonzero_exit" {
					if !strings.Contains(obs.stderr, "exit status 23") || !strings.Contains(obs.stderr, "TA_FIXTURE_TOOL_EXIT_23:"+tool) {
						t.Fatalf("expected fixture tool exit, not lookup failure: %q", obs.stderr)
					}
				} else if !strings.Contains(obs.stderr, exec.ErrNotFound.Error()) || strings.Contains(obs.stderr, "TA_FIXTURE_TOOL_EXIT_23:") {
					t.Fatalf("expected lookup failure, not executed fixture failure: %q", obs.stderr)
				}
				t.Logf("CLI exit=%d stdout_empty=true calls=%q rejection=%q", exit.ExitCode(), obs.trace, strings.TrimSpace(obs.stderr))
			})
		}
	}
}
