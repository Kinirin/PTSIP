// Command ptsip-build runs one selected platform's local Build responsibility.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"slices"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
	githubcontract "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	pypicontract "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	githubbuild "github.com/Kinirin/PTSIP/developer/build/github"
	pypibuild "github.com/Kinirin/PTSIP/developer/build/pypi"
)

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("ptsip-build", flag.ContinueOnError)
	root := flags.String("root", ".", "repository root containing the selected platform configuration")
	platform := flags.String("platform", "", "selected distribution platform: github or pypi")
	revision := flags.String("source-sha", "", "exact committed source SHA")
	out := flags.String("out", "", "artifact output directory")
	osName := flags.String("os", "", "configured product operating system")
	arch := flags.String("arch", "", "configured product architecture")
	archive := flags.String("archive", "", "configured GitHub archive format")
	pythonTag := flags.String("python-tag", "", "configured PyPI Wheel Python tag")
	abiTag := flags.String("abi-tag", "", "configured PyPI Wheel ABI tag")
	platformTag := flags.String("platform-tag", "", "configured PyPI Wheel platform tag")
	list := flags.Bool("list-targets", false, "list compiler targets and their local runtime viability")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional argument")
	}
	encoder := json.NewEncoder(os.Stdout)
	encoder.SetIndent("", "  ")
	if *list {
		rows, err := build.ToolchainInventory(ctx)
		if err != nil {
			return err
		}
		type report struct {
			build.TargetAvailability
			ProductRuntimeTarget string `json:"product_runtime_target,omitempty"`
			Evidence             string `json:"evidence"`
		}
		entries := make([]report, 0, len(rows))
		for _, row := range rows {
			runtimeTarget, _, ok := build.NativeRuntimeTarget(row.Target)
			status := "UNVERIFIED"
			if !ok || !row.Go || !slices.Contains(row.RustInstalled, runtimeTarget) {
				status = "UNAVAILABLE_FOR_LOCAL_BUILD"
			}
			entries = append(entries, report{row, runtimeTarget, status})
		}
		return encoder.Encode(entries)
	}
	if *revision == "" || *out == "" || *osName == "" || *arch == "" {
		return errors.New("build requires source-sha, out, os and arch")
	}
	rootPath, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	route, err := dispatch.Select(rootPath, *platform, "build")
	if err != nil {
		return err
	}
	switch *platform {
	case "github":
		if *archive == "" || *pythonTag != "" || *abiTag != "" || *platformTag != "" {
			return errors.New("GitHub Build requires a native archive format")
		}
		settings, err := githubcontract.LoadConfig(rootPath, route.ConfigPath)
		if err != nil {
			return err
		}
		source, err := build.OpenSource(ctx, rootPath, *revision)
		if err != nil {
			return err
		}
		defer source.Close()
		result, err := githubbuild.Build(ctx, source, settings.BuildInput(), githubcontract.NativeTarget{OS: *osName, Architecture: *arch}, *archive, *out)
		if err != nil {
			return err
		}
		return encoder.Encode(struct {
			ArtifactPath        string                            `json:"artifact_path"`
			Package             githubcontract.NativePackage      `json:"package"`
			ProducerOutputCheck githubcontract.PackageOutputCheck `json:"producer_output_check"`
		}{result.Path, result.Handoff.Package(), result.Handoff.OutputCheck()})
	case "pypi":
		if *archive != "" || *pythonTag == "" || *abiTag == "" || *platformTag == "" {
			return errors.New("PyPI Build requires Wheel compatibility tags")
		}
		settings, err := pypicontract.LoadConfig(rootPath, route.ConfigPath)
		if err != nil {
			return err
		}
		source, err := build.OpenSource(ctx, rootPath, *revision)
		if err != nil {
			return err
		}
		defer source.Close()
		target := pypicontract.WheelTarget{
			PythonTag: *pythonTag, ABITag: *abiTag, PlatformTag: *platformTag,
			NativeTarget: pypicontract.NativeTarget{OS: *osName, Architecture: *arch},
		}
		result, err := pypibuild.Build(ctx, source, settings.BuildInput(), target, *out)
		if err != nil {
			return err
		}
		return encoder.Encode(struct {
			WheelPath        string                   `json:"wheel_path"`
			Wheel            pypicontract.WheelFile   `json:"wheel"`
			ProductionChecks pypicontract.WheelChecks `json:"production_checks"`
		}{result.Path, result.Handoff.Wheel(), result.Handoff.Checks()})
	default:
		return fmt.Errorf("unrecognized distribution platform %q", *platform)
	}
}
