// Package github builds independent native GitHub ZIPs from committed source.
package github

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	contract "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/developer/build"
)

type Output struct {
	Path    string
	Handoff contract.NativePackageHandoff
}

func Build(ctx context.Context, source *build.Source, settings contract.BuildInput, target contract.NativeTarget, format, out string) (Output, error) {
	if settings.VersionSource != build.PackageVersionRef || format != "zip" ||
		!slices.Contains(settings.Targets, target) || !slices.Contains(settings.ArtifactFormats, format) {
		return Output{}, fmt.Errorf("GitHub Build requires a configured native ZIP target and %s", build.PackageVersionRef)
	}
	selection := build.Composition{Excludes: settings.Composition.ExcludePaths}
	for _, ref := range settings.Composition.ResourceRefs {
		selection.Resources = append(selection.Resources, build.ResourceRef{Path: ref.Path, Pointer: ref.Pointer})
	}
	native, err := source.Native(ctx, build.Target{OS: target.OS, Architecture: target.Architecture}, selection)
	if err != nil {
		return Output{}, err
	}
	name, members, err := Layout(source.Revision, source.Versions.DistributionVersion(), target, native)
	if err != nil {
		return Output{}, err
	}
	file, digest, err := build.SaveZIP(out, name, members)
	if err != nil {
		return Output{}, err
	}
	read, err := os.Open(file)
	if err != nil {
		return Output{}, err
	}
	defer read.Close()
	req := contract.NativePackageRequest{Target: target, ArchiveFormat: "zip", SourceRevision: source.Revision, Version: source.Versions.DistributionVersion()}
	candidate := contract.NativePackage{FileName: filepath.Base(file), Target: target, ArchiveFormat: "zip", SourceRevision: req.SourceRevision, Version: req.Version, SHA256: digest}
	handoff, err := contract.ValidateNativePackageOutput(req, candidate, read)
	if err != nil {
		return Output{}, err
	}
	return Output{Path: file, Handoff: handoff}, nil
}

// Layout defines the relocatable GitHub package. The binaries reside in bin
// and product resources in ptsip. The release manifest describes ZIP members.
func Layout(revision, version string, target contract.NativeTarget, native build.NativeProduct) (string, build.Members, error) {
	if _, _, ok := build.NativeRuntimeTarget(build.Target{OS: target.OS, Architecture: target.Architecture}); !ok {
		return "", nil, fmt.Errorf("GitHub native target unresolved: %s/%s", target.OS, target.Architecture)
	}
	root := "ptsip-" + version + "-" + target.OS + "-" + target.Architecture
	members := build.Members{}
	for name, member := range native.Files {
		members[root+"/"+name] = member
	}
	for name, member := range native.License {
		members[root+"/"+name] = member
	}
	for name, member := range native.Programs {
		members[root+"/bin/"+name] = member
	}
	// Compatibility diagnostics inside the installed product use these bytes
	// beside the ptsip resource directory in either distribution layout.
	metadataDir := root + "/ptsip-" + version + ".dist-info/"
	members[metadataDir+"METADATA"] = build.Member{Data: []byte("Metadata-Version: 2.4\nName: PTSIP\nVersion: " + version + "\n\n")}
	members[metadataDir+"ptsip-engines.json"] = build.Member{Data: native.EngineOrigins}
	type entry struct {
		Path       string `json:"path"`
		SHA256     string `json:"sha256"`
		Size       int    `json:"size"`
		Executable bool   `json:"executable"`
	}
	var inventory []entry
	for _, name := range slices.Sorted(maps.Keys(members)) {
		member := members[name]
		inventory = append(inventory, entry{Path: strings.TrimPrefix(name, root+"/"), SHA256: fmt.Sprintf("%x", sha256.Sum256(member.Data)), Size: len(member.Data), Executable: member.Executable})
	}
	raw, err := json.MarshalIndent(struct {
		SourceRevision string                `json:"source_revision"`
		Version        string                `json:"version"`
		Target         contract.NativeTarget `json:"target"`
		Files          []entry               `json:"files"`
	}{revision, version, target, inventory}, "", "  ")
	if err != nil {
		return "", nil, err
	}
	members[root+"/package-inventory.json"] = build.Member{Data: append(raw, '\n')}
	return root + ".zip", members, nil
}
