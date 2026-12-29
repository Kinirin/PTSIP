// Package pypi builds independent platform wheels from committed source.
package pypi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	contract "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	"github.com/pelletier/go-toml/v2"
)

type Output struct {
	Path    string
	Handoff contract.WheelHandoff
}

// MarshalJSON preserves the producer's Build report and includes the measured
// byte count needed to compare it with the independent installation report.
func (o Output) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		WheelPath        string               `json:"wheel_path"`
		Wheel            contract.WheelFile   `json:"wheel"`
		ProductionChecks contract.WheelChecks `json:"production_checks"`
		Size             int64                `json:"size"`
	}{o.Path, o.Handoff.Wheel(), o.Handoff.Checks(), o.Handoff.Size()})
}

type Metadata struct {
	Name           string   `toml:"name"`
	RequiresPython string   `toml:"requires-python"`
	Description    string   `toml:"description"`
	ReadmePath     string   `toml:"readme"`
	Readme         string   `toml:"-"`
	License        string   `toml:"license"`
	Dependencies   []string `toml:"dependencies"`
}

// ProjectMetadata reads only the PEP 621 project metadata. The package
// version is supplied separately from the exact src/VERSION.
func ProjectMetadata(source *build.Source) (Metadata, error) {
	var doc struct {
		Project Metadata `toml:"project"`
	}
	raw, err := source.Read("pyproject.toml")
	if err != nil {
		return doc.Project, err
	}
	if err = toml.Unmarshal(raw, &doc); err != nil {
		return doc.Project, err
	}
	if doc.Project.ReadmePath != "README.md" {
		return doc.Project, fmt.Errorf("expected registered README.md project description")
	}
	readme, err := source.Read(doc.Project.ReadmePath)
	if err != nil {
		return doc.Project, err
	}
	if len(bytes.TrimSpace(readme)) == 0 || !utf8.Valid(readme) {
		return doc.Project, fmt.Errorf("committed README must be nonempty UTF-8")
	}
	doc.Project.Readme = string(readme)
	return doc.Project, nil
}

func Build(ctx context.Context, source *build.Source, settings contract.BuildInput, target contract.WheelTarget, out string) (Output, error) {
	if settings.ProjectNameRef != "pyproject.toml#project.name" || settings.RequiresPythonRef != "pyproject.toml#project.requires-python" ||
		settings.VersionSource != build.PackageVersionRef || !slices.Contains(settings.Targets, target) {
		return Output{}, fmt.Errorf("configured PyPI wheel target and canonical metadata references are required")
	}
	if _, err := wheelTags(target); err != nil {
		return Output{}, err
	}
	if err := source.RequireWheelSourceProof(ctx, os.Getenv("PTSIP_ENGINE_SOURCE_PROOF")); err != nil {
		return Output{}, err
	}
	project, err := ProjectMetadata(source)
	if err != nil {
		return Output{}, err
	}
	selection := build.Composition{Excludes: settings.Composition.ExcludePaths}
	for _, ref := range settings.Composition.ResourceRefs {
		selection.Resources = append(selection.Resources, build.ResourceRef{Path: ref.Path, Pointer: ref.Pointer})
	}
	native, err := source.Native(ctx, build.Target{OS: target.NativeTarget.OS, Architecture: target.NativeTarget.Architecture}, selection)
	if err != nil {
		return Output{}, err
	}
	version := source.Versions.DistributionVersion()
	name, members, err := Layout(project, version, target, native)
	if err != nil {
		return Output{}, err
	}
	var auditedDigest string
	if target.NativeTarget.OS == "linux" {
		dir, err := os.MkdirTemp("", "ptsip-wheel-audit-")
		if err != nil {
			return Output{}, err
		}
		defer os.RemoveAll(dir)
		candidate, sum, err := build.SaveZIP(dir, name, members)
		if err != nil {
			return Output{}, err
		}
		if err := AuditLinuxWheel(ctx, candidate, target.PlatformTag); err != nil {
			return Output{}, err
		}
		auditedDigest = sum
	}
	file, digest, err := build.SaveZIP(out, name, members)
	if err != nil {
		return Output{}, err
	}
	if auditedDigest != "" && digest != auditedDigest {
		return Output{}, errors.Join(errors.New("emitted Wheel differs from the ABI-audited bytes"), os.Remove(file))
	}
	contents, err := os.Open(file)
	if err != nil {
		return Output{}, err
	}
	defer contents.Close()
	req := contract.WheelProduction{Project: project.Name, Release: version, GitCommit: source.Revision, RequestedTag: target}
	wheel := contract.WheelFile{Filename: filepath.Base(file), Compatibility: target, Revision: source.Revision, Version: version, BytesSHA256: digest}
	handoff, err := contract.ValidateWheelOutput(req, wheel, contents)
	if err != nil {
		return Output{}, err
	}
	return Output{Path: file, Handoff: handoff}, nil
}

var projectName = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
var projectSeparator = regexp.MustCompile(`[-_.]+`)
var wheelVersion = regexp.MustCompile(`^[0-9]+\.[0-9]+\.[0-9]+(?:(?:a|b|rc)[0-9]+)?$`)

func wheelTags(target contract.WheelTarget) (string, error) {
	var platform string
	switch target.NativeTarget {
	case contract.NativeTarget{OS: "windows", Architecture: "amd64"}:
		platform = "win_amd64"
	case contract.NativeTarget{OS: "linux", Architecture: "amd64"}:
		if manyLinuxX8664.MatchString(target.PlatformTag) {
			platform = target.PlatformTag
		}
	case contract.NativeTarget{OS: "linux", Architecture: "arm64"}:
		if manyLinuxAArch64.MatchString(target.PlatformTag) {
			platform = target.PlatformTag
		}
	}
	// This product supplies scripts with no CPython ABI dependency. The Linux
	// tag remains a family selection until the actual Wheel passes the ABI audit.
	if platform == "" || target.PlatformTag != platform || target.PythonTag != "py3" || target.ABITag != "none" {
		return "", fmt.Errorf("no compatible Wheel tags have been established for %+v", target)
	}
	return "py3-none-" + platform, nil
}

// Layout encodes the Wheel distribution format. The installer spreads the
// .data/scripts members into the target environment's scripts directory.
func Layout(metadata Metadata, version string, target contract.WheelTarget, native build.NativeProduct) (string, build.Members, error) {
	tags, err := wheelTags(target)
	if err != nil {
		return "", nil, err
	}
	if !projectName.MatchString(metadata.Name) || !wheelVersion.MatchString(version) || metadata.RequiresPython == "" {
		return "", nil, fmt.Errorf("unexpected PyPI project name, Python requirement or distribution version")
	}
	qualified := projectSeparator.ReplaceAllString(strings.ToLower(metadata.Name), "_") + "-" + version
	distInfo := qualified + ".dist-info/"
	members := build.Members{}
	maps.Copy(members, native.Files)
	for file, member := range native.Programs {
		members[qualified+".data/scripts/"+file] = member
	}
	var headers strings.Builder
	header := func(key, value string) error {
		if strings.ContainsAny(value, "\r\n") {
			return fmt.Errorf("invalid wheel metadata: %s contains a line break", key)
		}
		if value != "" {
			fmt.Fprintf(&headers, "%s: %s\n", key, value)
		}
		return nil
	}
	for _, pair := range [][2]string{{"Metadata-Version", "2.4"}, {"Name", metadata.Name}, {"Version", version},
		{"Requires-Python", metadata.RequiresPython}, {"Summary", metadata.Description}, {"License-Expression", metadata.License}, {"Description-Content-Type", "text/markdown"}} {
		if err := header(pair[0], pair[1]); err != nil {
			return "", nil, err
		}
	}
	for _, dependency := range metadata.Dependencies {
		if err := header("Requires-Dist", dependency); err != nil {
			return "", nil, err
		}
	}
	for _, file := range slices.Sorted(maps.Keys(native.License)) {
		if err := header("License-File", file); err != nil {
			return "", nil, err
		}
		members[distInfo+"licenses/"+file] = native.License[file]
	}
	headers.WriteByte('\n')
	if metadata.ReadmePath != "README.md" || strings.TrimSpace(metadata.Readme) == "" || !utf8.ValidString(metadata.Readme) {
		return "", nil, fmt.Errorf("missing registered README project description")
	}
	headers.WriteString(metadata.Readme)
	members[distInfo+"METADATA"] = build.Member{Data: []byte(headers.String())}
	members[distInfo+"WHEEL"] = build.Member{Data: []byte("Wheel-Version: 1.0\nGenerator: ptsip-build\nRoot-Is-Purelib: false\nTag: " + tags + "\n")}
	members[distInfo+"ptsip-engines.json"] = build.Member{Data: native.EngineOrigins}
	recordPath := distInfo + "RECORD"
	var record bytes.Buffer
	writer := csv.NewWriter(&record)
	for _, file := range slices.Sorted(maps.Keys(members)) {
		content := members[file].Data
		sum := sha256.Sum256(content)
		if err := writer.Write([]string{file, "sha256=" + base64.RawURLEncoding.EncodeToString(sum[:]), strconv.Itoa(len(content))}); err != nil {
			return "", nil, err
		}
	}
	if err := writer.Write([]string{recordPath, "", ""}); err != nil {
		return "", nil, err
	}
	writer.Flush()
	if err := writer.Error(); err != nil {
		return "", nil, err
	}
	members[recordPath] = build.Member{Data: record.Bytes()}
	return qualified + "-" + tags + ".whl", members, nil
}
