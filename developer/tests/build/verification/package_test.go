package verification

import (
	"bytes"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"maps"
	"os/exec"
	"strings"
	"testing"

	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	pypi "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	githubbuild "github.com/Kinirin/PTSIP/developer/build/github"
	pypibuild "github.com/Kinirin/PTSIP/developer/build/pypi"
)

// peFixture is a header fixture for target checking, not a runnable program.
func peFixture(t *testing.T) []byte {
	t.Helper()
	dos := make([]byte, 0x40)
	copy(dos, "MZ")
	binary.LittleEndian.PutUint32(dos[0x3c:], 0x40)
	contents := bytes.NewBuffer(dos)
	contents.WriteString("PE\x00\x00")
	optional := pe.OptionalHeader64{Magic: 0x20b, AddressOfEntryPoint: 0x1000, NumberOfRvaAndSizes: 16}
	file := pe.FileHeader{
		Machine: pe.IMAGE_FILE_MACHINE_AMD64, SizeOfOptionalHeader: uint16(binary.Size(optional)),
		Characteristics: pe.IMAGE_FILE_EXECUTABLE_IMAGE,
	}
	if err := binary.Write(contents, binary.LittleEndian, file); err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(contents, binary.LittleEndian, optional); err != nil {
		t.Fatal(err)
	}
	return contents.Bytes()
}

func fixture(t *testing.T) (*build.Source, build.NativeProduct) {
	t.Helper()
	revision, err := exec.Command("git", "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	source, err := build.OpenSource(t.Context(), ".", strings.TrimSpace(string(revision)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { source.Close() })
	resources, err := source.Resources(build.Composition{})
	if err != nil {
		t.Fatal(err)
	}
	licenses, err := source.LicenseResources()
	if err != nil {
		t.Fatal(err)
	}
	program := build.Member{Data: peFixture(t), Executable: true}
	var index struct {
		Engines []build.Engine `json:"official_engine_entries"`
	}
	if err := json.Unmarshal(resources["ptsip/engines/index.json"].Data, &index); err != nil {
		t.Fatal(err)
	}
	origins := map[string]any{}
	scripts := build.Members{"ptsip.exe": program, "ptsip-go.exe": program, "ptsip-app.exe": program}
	for _, engine := range index.Engines {
		kind := strings.ToLower(engine.Kind)
		filename := "ptsip-engine-" + kind + ".exe"
		scripts[filename] = program
		origins[kind] = map[string]any{
			"schema_version": "ptsip-independent-wheel-origin/v1", "engine_id": engine.ID,
			"engine_version": engine.Version, "host_target": "x86_64-pc-windows-msvc", "entrypoint": filename,
			"source_sha": source.Revision, "binary_sha256": hash(program.Data), "execution_authorized": false,
		}
	}
	native, err := json.Marshal(map[string]any{"schema_version": "ptsip-bundled-engine-origins/v1",
		"platform": "windows-x64", "package_version": source.Versions.DistributionVersion(), "engines": origins, "execution_authorized": false})
	if err != nil {
		t.Fatal(err)
	}
	common, err := json.Marshal(map[string]string{"source_revision": source.Revision, "registry_sha256": hash(resources["ptsip/common_contract/registry/manifest.json"].Data)})
	if err != nil {
		t.Fatal(err)
	}
	resources["ptsip/common_contract/origin.json"] = build.Member{Data: common}
	resources["ptsip/common_contract/ptsip-common-contract.exe"] = program
	return source, build.NativeProduct{Files: resources, Programs: scripts, License: licenses, EngineOrigins: native}
}

func TestGitHubArchiveComposition(t *testing.T) {
	source, native := fixture(t)
	target := github.NativeTarget{OS: "windows", Architecture: "amd64"}
	version := source.Versions.DistributionVersion()
	name, members, err := githubbuild.Layout(source.Revision, version, target, native)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(t *testing.T, files build.Members, revision string, shaOverride string) error {
		t.Helper()
		artifact, checksum, err := build.SaveZIP(t.TempDir(), name, files)
		if err != nil {
			t.Fatal(err)
		}
		if shaOverride != "" {
			checksum = shaOverride
		}
		req := github.VerificationInput{Package: github.NativePackage{
			FileName: name, Target: target, ArchiveFormat: "zip", SourceRevision: revision, Version: version, SHA256: checksum,
		}}
		result, err := GitHub(artifact, req, source, build.Composition{})
		if err == nil && (!result.CompositionPassed || result.ByteCount == 0 || len(result.InstallSmoke) != 0) {
			t.Fatalf("incorrect scoped result: %+v", result)
		}
		return err
	}
	if err := verify(t, members, source.Revision, ""); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, members, strings.Repeat("b", 40), ""); err == nil {
		t.Fatal("accepted a wrong source revision")
	}
	if err := verify(t, members, source.Revision, strings.Repeat("0", 64)); err == nil {
		t.Fatal("accepted a wrong digest")
	}
	var without = maps.Clone(members)
	delete(without, strings.TrimSuffix(name, ".zip")+"/bin/ptsip-app.exe")
	if err := verify(t, without, source.Revision, ""); err == nil {
		t.Fatal("accepted missing application executable")
	}
	extra := maps.Clone(members)
	extra[strings.TrimSuffix(name, ".zip")+"/developer/policy.json"] = build.Member{Data: []byte("{}")}
	if err := verify(t, extra, source.Revision, ""); err == nil {
		t.Fatal("accepted a developer resource")
	}
}

func TestPyPIWheelComposition(t *testing.T) {
	source, native := fixture(t)
	project, err := pypibuild.ProjectMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	target := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "win_amd64", NativeTarget: pypi.NativeTarget{OS: "windows", Architecture: "amd64"}}
	version := source.Versions.DistributionVersion()
	name, members, err := pypibuild.Layout(project, version, target, native)
	if err != nil {
		t.Fatal(err)
	}
	verify := func(t *testing.T, files build.Members, version string, shaOverride string) error {
		t.Helper()
		artifact, checksum, err := build.SaveZIP(t.TempDir(), name, files)
		if err != nil {
			t.Fatal(err)
		}
		if shaOverride != "" {
			checksum = shaOverride
		}
		req := pypi.WheelVerificationInput{Wheel: pypi.WheelFile{
			Filename: name, Compatibility: target, Revision: source.Revision, Version: version, BytesSHA256: checksum,
		}}
		result, err := PyPI(t.Context(), artifact, req, source, build.Composition{})
		if err == nil && (!result.ContentsPassed || result.MeasuredSize == 0 || len(result.InstallResults) != 0) {
			t.Fatalf("incorrect scoped result: %+v", result)
		}
		return err
	}
	if err := verify(t, members, version, ""); err != nil {
		t.Fatal(err)
	}
	if err := verify(t, members, "0.0.0", ""); err == nil {
		t.Fatal("accepted a wrong version")
	}
	if err := verify(t, members, version, strings.Repeat("a", 64)); err == nil {
		t.Fatal("accepted a wrong digest")
	}
	altered := maps.Clone(members)
	for name, member := range altered {
		if strings.HasSuffix(name, ".dist-info/RECORD") {
			member.Data = bytes.Replace(member.Data, []byte("sha256="), []byte("md5="), 1)
			altered[name] = member
		}
	}
	if err := verify(t, altered, version, ""); err == nil {
		t.Fatal("accepted invalid RECORD integrity")
	}
}
