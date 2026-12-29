// Package verification independently verifies local Build artifacts.
package verification

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"debug/elf"
	"debug/pe"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kinirin/PTSIP/developer/build"
)

type files map[string]*zip.File

func hash(contents []byte) string { return fmt.Sprintf("%x", sha256.Sum256(contents)) }

func inspectZIP(location, name, digest string, verify func(files) error) (int64, error) {
	if filepath.Base(location) != name || filepath.Base(name) != name || strings.ContainsAny(name, "/\\:") {
		return 0, fmt.Errorf("artifact path and filename differ")
	}
	stored, err := os.Open(location)
	if err != nil {
		return 0, err
	}
	defer stored.Close()
	info, err := stored.Stat()
	if err != nil {
		return 0, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return 0, fmt.Errorf("artifact is not a nonempty regular file")
	}
	checkDigest := func() error {
		digester := sha256.New()
		size, err := io.Copy(digester, io.NewSectionReader(stored, 0, info.Size()))
		if err != nil {
			return err
		}
		next, err := stored.Stat()
		if err != nil {
			return err
		}
		if size != info.Size() || next.Size() != size || fmt.Sprintf("%x", digester.Sum(nil)) != digest {
			return fmt.Errorf("artifact bytes differ from claimed digest")
		}
		return nil
	}
	if err := checkDigest(); err != nil {
		return 0, err
	}
	archive, err := zip.NewReader(stored, info.Size())
	if err != nil {
		return 0, err
	}
	content := files{}
	seen := map[string]bool{}
	for _, member := range archive.File {
		key := strings.ToLower(member.Name)
		if !fs.ValidPath(member.Name) || member.Name == "." || strings.ContainsAny(member.Name, "\\:") ||
			!filepath.IsLocal(filepath.FromSlash(member.Name)) || !member.Mode().IsRegular() || seen[key] {
			return 0, fmt.Errorf("archive has invalid or duplicate member %q", member.Name)
		}
		content[member.Name] = member
		seen[key] = true
	}
	if err := verify(content); err != nil {
		return 0, err
	}
	return info.Size(), checkDigest()
}

func (f files) read(name string) ([]byte, error) {
	member := f[name]
	if member == nil {
		return nil, fmt.Errorf("missing archive member %s", name)
	}
	handle, err := member.Open()
	if err != nil {
		return nil, err
	}
	defer handle.Close()
	return io.ReadAll(handle)
}

func (f files) match(name string, data []byte) error {
	raw, err := f.read(name)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, raw) {
		return fmt.Errorf("archive member differs from exact source: %s", name)
	}
	return nil
}

type bundledNative struct {
	Schema     string `json:"schema_version"`
	Platform   string `json:"platform"`
	Version    string `json:"package_version"`
	Authorized *bool  `json:"execution_authorized"`
	Engines    map[string]struct {
		Schema     string `json:"schema_version"`
		ID         string `json:"engine_id"`
		Version    string `json:"engine_version"`
		Target     string `json:"host_target"`
		Entrypoint string `json:"entrypoint"`
		Revision   string `json:"source_sha"`
		SHA256     string `json:"binary_sha256"`
		Authorized *bool  `json:"execution_authorized"`
	} `json:"engines"`
}

type packageInputs struct {
	Source         *build.Source
	Composition    build.Composition
	Target         build.Target
	ProjectRoot    string
	ScriptsRoot    string
	EngineMetadata string
	LicenseRoot    string
}

func verifyProduct(archive files, input packageInputs) (map[string]bool, error) {
	set := map[string]bool{}
	resources, err := input.Source.Resources(input.Composition)
	if err != nil {
		return nil, err
	}
	for file, resource := range resources {
		member := input.ProjectRoot + file
		if err := archive.match(member, resource.Data); err != nil {
			return nil, err
		}
		set[member] = true
	}
	licenses, err := input.Source.LicenseResources()
	if err != nil {
		return nil, err
	}
	for file, license := range licenses {
		member := input.LicenseRoot + file
		if err := archive.match(member, license.Data); err != nil {
			return nil, err
		}
		set[member] = true
	}
	verifyExecutable := func(name string) ([]byte, error) {
		data, err := archive.read(name)
		if err != nil {
			return nil, err
		}
		if archive[name].Mode().Perm()&0o111 == 0 || !nativeExecutable(data, input.Target) {
			return nil, fmt.Errorf("archive member is not a native executable for %s/%s: %s", input.Target.OS, input.Target.Architecture, name)
		}
		set[name] = true
		return data, nil
	}
	ext := ""
	if input.Target.OS == "windows" {
		ext = ".exe"
	}
	for _, name := range []string{"ptsip", "ptsip-go", "ptsip-app"} {
		if _, err := verifyExecutable(input.ScriptsRoot + name + ext); err != nil {
			return nil, err
		}
	}
	commonDir := input.ProjectRoot + "ptsip/common_contract/"
	commonName := "ptsip-common-contract" + ext
	commonBinary, err := verifyExecutable(commonDir + commonName)
	if err != nil {
		return nil, err
	}
	var origin struct {
		Format    string `json:"format"`
		Revision  string `json:"source_revision"`
		SourceSHA string `json:"source_sha"`
		Binary    string `json:"binary"`
		BinarySHA string `json:"binary_sha256"`
		Registry  string `json:"registry_sha256"`
	}
	originName := commonDir + "origin.json"
	raw, err := archive.read(originName)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, &origin); err != nil {
		return nil, err
	}
	if origin.Format != "ptsip-common-contract-wheel-origin/v1" ||
		origin.Revision != input.Source.Revision || origin.SourceSHA != input.Source.Revision ||
		origin.Registry != hash(resources["ptsip/common_contract/registry/manifest.json"].Data) ||
		origin.Binary != commonName || origin.BinarySHA != hash(commonBinary) {
		return nil, fmt.Errorf("Common Contract origin differs from committed inputs or packaged executable")
	}
	set[originName] = true
	raw, err = archive.read(input.EngineMetadata)
	if err != nil {
		return nil, err
	}
	var native bundledNative
	if err := json.Unmarshal(raw, &native); err != nil {
		return nil, err
	}
	triple, platform, ok := build.NativeRuntimeTarget(input.Target)
	if !ok || native.Schema != "ptsip-bundled-engine-origins/v1" || native.Platform != platform ||
		native.Version != input.Source.Versions.DistributionVersion() || native.Authorized == nil || *native.Authorized ||
		len(native.Engines) != len(input.Source.Versions.Engines) {
		return nil, fmt.Errorf("invalid integrated engine origin metadata")
	}
	var index struct {
		Engines []build.Engine `json:"official_engine_entries"`
	}
	if err := json.Unmarshal(resources["ptsip/engines/index.json"].Data, &index); err != nil {
		return nil, err
	}
	for _, engine := range index.Engines {
		kind := strings.ToLower(engine.Kind)
		filename := "ptsip-engine-" + kind + ext
		entry, ok := native.Engines[kind]
		if !ok || entry.Schema != "ptsip-independent-wheel-origin/v1" || entry.ID != engine.ID ||
			entry.Version != input.Source.Versions.Engines[kind] || entry.Target != triple || entry.Entrypoint != filename ||
			entry.Revision != input.Source.Revision || entry.Authorized == nil || *entry.Authorized {
			return nil, fmt.Errorf("engine origin differs from exact source and target: %s", kind)
		}
		binary, err := verifyExecutable(input.ScriptsRoot + filename)
		if err != nil {
			return nil, err
		}
		if entry.SHA256 != hash(binary) {
			return nil, fmt.Errorf("engine executable digest differs: %s", kind)
		}
	}
	set[input.EngineMetadata] = true
	return set, nil
}

func nativeExecutable(data []byte, target build.Target) bool {
	switch target {
	case build.Target{OS: "windows", Architecture: "amd64"}:
		f, err := pe.NewFile(bytes.NewReader(data))
		if err != nil {
			return false
		}
		header, ok := f.OptionalHeader.(*pe.OptionalHeader64)
		return ok && header.AddressOfEntryPoint != 0 && f.Machine == pe.IMAGE_FILE_MACHINE_AMD64 && f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0
	case build.Target{OS: "linux", Architecture: "amd64"}:
		f, err := elf.NewFile(bytes.NewReader(data))
		return err == nil && f.Class == elf.ELFCLASS64 && f.Machine == elf.EM_X86_64 && f.Entry != 0 &&
			(f.Type == elf.ET_EXEC || f.Type == elf.ET_DYN)
	case build.Target{OS: "linux", Architecture: "arm64"}:
		f, err := elf.NewFile(bytes.NewReader(data))
		return err == nil && f.Class == elf.ELFCLASS64 && f.Data == elf.ELFDATA2LSB && f.Machine == elf.EM_AARCH64 && f.Entry != 0 &&
			(f.Type == elf.ET_EXEC || f.Type == elf.ET_DYN)
	default:
		return false
	}
}

func verifyMembers(archive files, expected map[string]bool) error {
	for name := range archive {
		if !expected[name] {
			return fmt.Errorf("unsupported or unexpected archive member %s", name)
		}
	}
	if len(expected) != len(archive) {
		return fmt.Errorf("archive is incomplete")
	}
	return nil
}
