package verification

import (
	"archive/zip"
	"bytes"
	"debug/elf"
	"debug/pe"
	"encoding/binary"
	"encoding/json"
	"maps"
	"os/exec"
	"runtime"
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
	return fixtureWithNativeIdentity(t, build.Member{Data: peFixture(t), Executable: true}, ".exe", "x86_64-pc-windows-msvc", "windows-x64")
}

func fixtureWithNativeIdentity(t *testing.T, program build.Member, suffix, triple, platform string) (*build.Source, build.NativeProduct) {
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
	// Header fixtures are synthetic and never run as installed programs.
	var index struct {
		Engines []build.Engine `json:"official_engine_entries"`
	}
	if err := json.Unmarshal(resources["ptsip/engines/index.json"].Data, &index); err != nil {
		t.Fatal(err)
	}
	origins := map[string]any{}
	scripts := build.Members{"ptsip" + suffix: program, "ptsip-go" + suffix: program, "ptsip-app" + suffix: program}
	for _, engine := range index.Engines {
		kind := strings.ToLower(engine.Kind)
		filename := "ptsip-engine-" + kind + suffix
		scripts[filename] = program
		origins[kind] = map[string]any{
			"schema_version": "ptsip-independent-wheel-origin/v1", "engine_id": engine.ID,
			"engine_version": engine.Version, "host_target": triple, "entrypoint": filename,
			"source_sha": source.Revision, "binary_sha256": hash(program.Data), "execution_authorized": false,
		}
	}
	native, err := json.Marshal(map[string]any{"schema_version": "ptsip-bundled-engine-origins/v1",
		"platform": platform, "package_version": source.Versions.DistributionVersion(), "engines": origins, "execution_authorized": false})
	if err != nil {
		t.Fatal(err)
	}
	common, err := json.Marshal(map[string]string{
		"format": "ptsip-common-contract-wheel-origin/v1", "source_revision": source.Revision, "source_sha": source.Revision,
		"binary": "ptsip-common-contract" + suffix, "binary_sha256": hash(program.Data),
		"registry_sha256": hash(resources["ptsip/common_contract/registry/manifest.json"].Data),
	})
	if err != nil {
		t.Fatal(err)
	}
	resources["ptsip/common_contract/origin.json"] = build.Member{Data: common}
	resources["ptsip/common_contract/ptsip-common-contract"+suffix] = program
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
	policyExtra := maps.Clone(members)
	policyExtra[strings.TrimSuffix(name, ".zip")+"/ptsip/support/policy/index.yaml"] = build.Member{Data: []byte("policies: []\n")}
	if err := verify(t, policyExtra, source.Revision, ""); err == nil {
		t.Fatal("accepted a Support Feature Policy source")
	}
}

// PTSIP 1.0.0 excludes the Support Feature Policy sources from distribution.
// The GitHub ZIP and PyPI Wheel built from exact source must contain zero
// ptsip/support/policy/ entries.
func TestBuiltArchivesExcludeSupportPolicySources(t *testing.T) {
	source, native := fixture(t)
	project, err := pypibuild.ProjectMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	version := source.Versions.DistributionVersion()
	count := func(path string) (int, error) {
		archive, err := zip.OpenReader(path)
		if err != nil {
			return 0, err
		}
		defer archive.Close()
		found := 0
		for _, entry := range archive.File {
			if strings.Contains(entry.Name, "ptsip/support/policy/") || strings.HasSuffix(entry.Name, "ptsip/support/policy") {
				found++
			}
		}
		return found, nil
	}
	t.Run("zip", func(t *testing.T) {
		target := github.NativeTarget{OS: "windows", Architecture: "amd64"}
		name, members, err := githubbuild.Layout(source.Revision, version, target, native)
		if err != nil {
			t.Fatal(err)
		}
		artifact, _, err := build.SaveZIP(t.TempDir(), name, members)
		if err != nil {
			t.Fatal(err)
		}
		if found, err := count(artifact); err != nil || found != 0 {
			t.Fatalf("GitHub ZIP has %d ptsip/support/policy entries: %v", found, err)
		}
	})
	t.Run("wheel", func(t *testing.T) {
		target := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "win_amd64", NativeTarget: pypi.NativeTarget{OS: "windows", Architecture: "amd64"}}
		name, members, err := pypibuild.Layout(project, version, target, native)
		if err != nil {
			t.Fatal(err)
		}
		artifact, _, err := build.SaveZIP(t.TempDir(), name, members)
		if err != nil {
			t.Fatal(err)
		}
		if found, err := count(artifact); err != nil || found != 0 {
			t.Fatalf("PyPI Wheel has %d ptsip/support/policy entries: %v", found, err)
		}
	})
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
	wrongReadme := project
	wrongReadme.Readme += "\nincorrect injected description\n"
	_, wrongMembers, err := pypibuild.Layout(wrongReadme, version, target, native)
	if err != nil {
		t.Fatal(err)
	}
	if err := verify(t, wrongMembers, version, ""); err == nil || !strings.Contains(err.Error(), "Wheel project description differs") {
		t.Fatalf("accepted mismatched README despite valid RECORD and outer digest: %v", err)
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
	for _, field := range []string{"format", "source_revision", "source_sha", "binary", "binary_sha256", "registry_sha256"} {
		for _, missing := range []bool{true, false} {
			scenario := field + "_mismatch"
			if missing {
				scenario = field + "_missing"
			}
			t.Run(scenario, func(t *testing.T) {
				wrong := native
				wrong.Files = maps.Clone(native.Files)
				key := "ptsip/common_contract/origin.json"
				var origin map[string]string
				if err := json.Unmarshal(wrong.Files[key].Data, &origin); err != nil {
					t.Fatal(err)
				}
				if missing {
					delete(origin, field)
				} else {
					origin[field] = "incorrect"
				}
				data, err := json.Marshal(origin)
				if err != nil {
					t.Fatal(err)
				}
				wrong.Files[key] = build.Member{Data: data}
				_, regenerated, err := pypibuild.Layout(project, version, target, wrong)
				if err != nil {
					t.Fatal(err)
				}
				err = verify(t, regenerated, version, "")
				if err == nil || !strings.Contains(err.Error(), "Common Contract origin differs") {
					t.Fatalf("expected independent binary origin rejection, got %v", err)
				}
			})
		}
	}
}

// elfFixture is a parseable ELF header fixture, not a runnable executable.
func elfFixture(t *testing.T, class elf.Class, data elf.Data, machine elf.Machine, kind elf.Type, entry uint64) []byte {
	t.Helper()
	var ident [elf.EI_NIDENT]byte
	copy(ident[:], "\x7fELF")
	ident[elf.EI_CLASS], ident[elf.EI_DATA], ident[elf.EI_VERSION] = byte(class), byte(data), byte(elf.EV_CURRENT)
	var order binary.ByteOrder = binary.LittleEndian
	if data == elf.ELFDATA2MSB {
		order = binary.BigEndian
	}
	var header any
	if class == elf.ELFCLASS32 {
		header = elf.Header32{Ident: ident, Type: uint16(kind), Machine: uint16(machine), Version: uint32(elf.EV_CURRENT), Entry: uint32(entry), Ehsize: 52}
	} else {
		header = elf.Header64{Ident: ident, Type: uint16(kind), Machine: uint16(machine), Version: uint32(elf.EV_CURRENT), Entry: entry, Ehsize: 64}
	}
	var raw bytes.Buffer
	if err := binary.Write(&raw, order, header); err != nil {
		t.Fatal(err)
	}
	f, err := elf.NewFile(bytes.NewReader(raw.Bytes()))
	if err != nil {
		t.Fatalf("invalid test ELF fixture: %v", err)
	}
	if f.Class != class || f.Data != data || f.Machine != machine || f.Type != kind || f.Entry != entry {
		t.Fatal("ELF fixture does not represent the requested header")
	}
	return raw.Bytes()
}

func TestGitHubLinuxARM64ExecutableABI(t *testing.T) {
	arm64 := build.Target{OS: "linux", Architecture: "arm64"}
	amd64 := build.Target{OS: "linux", Architecture: "amd64"}
	aarch64 := elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_EXEC, 0x1000)
	x86 := elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_X86_64, elf.ET_EXEC, 0x1000)
	for _, tc := range []struct {
		name   string
		data   []byte
		target build.Target
		want   bool
	}{
		{"arm64_exec", aarch64, arm64, true},
		{"arm64_dyn", elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_DYN, 0x1000), arm64, true},
		{"amd64_exec", x86, amd64, true},
		{"amd64_dyn", elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_X86_64, elf.ET_DYN, 0x1000), amd64, true},
		{"windows_amd64", peFixture(t), build.Target{OS: "windows", Architecture: "amd64"}, true},
		{"amd64_as_arm64", x86, arm64, false},
		{"arm64_as_amd64", aarch64, amd64, false},
		{"arm64_as_windows_amd64", aarch64, build.Target{OS: "windows", Architecture: "amd64"}, false},
		{"pe_as_arm64", peFixture(t), arm64, false},
		{"arm64_big_endian", elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2MSB, elf.EM_AARCH64, elf.ET_EXEC, 0x1000), arm64, false},
		{"arm64_elf32", elfFixture(t, elf.ELFCLASS32, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_EXEC, 0x1000), arm64, false},
		{"arm64_zero_entry", elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_EXEC, 0), arm64, false},
		{"arm64_relocatable", elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_REL, 0x1000), arm64, false},
		{"arm64_truncated", aarch64[:16], arm64, false},
		{"unmapped_target", aarch64, build.Target{OS: "linux", Architecture: "riscv64"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := nativeExecutable(tc.data, tc.target); got != tc.want {
				t.Fatalf("nativeExecutable(%+v) = %t, want %t", tc.target, got, tc.want)
			}
		})
	}
}

func TestGitHubLinuxARM64ArchiveComposition(t *testing.T) {
	program := build.Member{Data: elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_EXEC, 0x1000), Executable: true}
	source, native := fixtureWithNativeIdentity(t, program, "", "aarch64-unknown-linux-gnu", "linux-arm64")
	target := github.NativeTarget{OS: "linux", Architecture: "arm64"}
	version := source.Versions.DistributionVersion()
	verify := func(t *testing.T, input build.NativeProduct, revision, wantError string) {
		t.Helper()
		name, members, err := githubbuild.Layout(source.Revision, version, target, input)
		if err != nil {
			t.Fatal(err)
		}
		if name != "ptsip-"+version+"-linux-arm64.zip" {
			t.Fatalf("unexpected archive name: %s", name)
		}
		artifact, digest, err := build.SaveZIP(t.TempDir(), name, members)
		if err != nil {
			t.Fatal(err)
		}
		req := github.VerificationInput{Package: github.NativePackage{
			FileName: name, Target: target, ArchiveFormat: "zip", SourceRevision: revision, Version: version, SHA256: digest,
		}}
		result, err := GitHub(artifact, req, source, build.Composition{})
		if wantError != "" {
			if err == nil || !strings.Contains(err.Error(), wantError) {
				t.Fatalf("wanted %q, got %v", wantError, err)
			}
			return
		}
		if err != nil || !result.CompositionPassed || result.Package != req.Package || result.ByteCount == 0 || len(result.InstallSmoke) != 0 {
			t.Fatalf("unexpected composition-only result: %+v, %v", result, err)
		}
	}
	t.Run("complete_synthetic_arm64_zip", func(t *testing.T) {
		verify(t, native, source.Revision, "")
	})
	t.Run("wrong_source", func(t *testing.T) {
		verify(t, native, strings.Repeat("b", 40), "GitHub archive coordinates differ")
	})
	t.Run("wrong_machine_with_valid_inventory", func(t *testing.T) {
		wrong := native
		wrong.Programs = maps.Clone(native.Programs)
		wrong.Programs["ptsip-app"] = build.Member{Data: elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_X86_64, elf.ET_EXEC, 0x1000), Executable: true}
		verify(t, wrong, source.Revision, "archive member is not a native executable for linux/arm64:")
	})
	t.Run("missing_executable_permission", func(t *testing.T) {
		wrong := native
		wrong.Programs = maps.Clone(native.Programs)
		wrong.Programs["ptsip-app"] = build.Member{Data: program.Data}
		verify(t, wrong, source.Revision, "archive member is not a native executable for linux/arm64:")
	})
	t.Run("wrong_bundle_platform", func(t *testing.T) {
		wrong := native
		wrong.EngineOrigins = bytes.ReplaceAll(native.EngineOrigins, []byte("linux-arm64"), []byte("linux-x64"))
		verify(t, wrong, source.Revision, "invalid integrated engine origin metadata")
	})
	t.Run("wrong_origin_triple", func(t *testing.T) {
		wrong := native
		wrong.EngineOrigins = bytes.ReplaceAll(native.EngineOrigins, []byte("aarch64-unknown-linux-gnu"), []byte("aarch64-unknown-linux-musl"))
		verify(t, wrong, source.Revision, "engine origin differs from exact source and target:")
	})
}

func TestPyPILinuxARM64WheelComposition(t *testing.T) {
	// Header-only fixtures exercise independent layout/identity checks. They
	// never constitute an actual manylinux audit or runtime verification.
	program := build.Member{Data: elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_AARCH64, elf.ET_EXEC, 0x1000), Executable: true}
	source, native := fixtureWithNativeIdentity(t, program, "", "aarch64-unknown-linux-gnu", "linux-arm64")
	project, err := pypibuild.ProjectMetadata(source)
	if err != nil {
		t.Fatal(err)
	}
	target := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "manylinux_2_34_aarch64", NativeTarget: pypi.NativeTarget{OS: "linux", Architecture: "arm64"}}
	version := source.Versions.DistributionVersion()
	name, _, err := pypibuild.Layout(project, version, target, native)
	if err != nil || name != "ptsip-"+version+"-py3-none-manylinux_2_34_aarch64.whl" {
		t.Fatalf("ARM64 Wheel layout identity differs: %s, %v", name, err)
	}
	for _, invalid := range []string{"manylinux_2_34_x86_64", "linux_aarch64", "manylinux_2_34_aarch64.manylinux2014_aarch64"} {
		t.Run(invalid, func(t *testing.T) {
			wrong := target
			wrong.PlatformTag = invalid
			if _, _, err := pypibuild.Layout(project, version, wrong, native); err == nil || !strings.Contains(err.Error(), "no compatible Wheel tags have been established") {
				t.Fatalf("wanted mismatched/unverified Wheel tag rejection, got %v", err)
			}
			req := pypi.WheelVerificationInput{Wheel: pypi.WheelFile{
				Filename: "ptsip-" + version + "-py3-none-" + invalid + ".whl", Compatibility: wrong, Revision: source.Revision, Version: version, BytesSHA256: strings.Repeat("a", 64),
			}}
			if _, err := PyPI(t.Context(), "unused.whl", req, source, build.Composition{}); err == nil || err.Error() != "Wheel filename or compatibility identity differs" {
				t.Fatalf("wanted independent Wheel compatibility rejection before artifact inspection, got %v", err)
			}
		})
	}
	t.Run("wrong_elf", func(t *testing.T) {
		wrong := native
		wrong.Programs = maps.Clone(native.Programs)
		wrong.Programs["ptsip-app"] = build.Member{Data: elfFixture(t, elf.ELFCLASS64, elf.ELFDATA2LSB, elf.EM_X86_64, elf.ET_EXEC, 0x1000), Executable: true}
		name, members, err := pypibuild.Layout(project, version, target, wrong)
		if err != nil {
			t.Fatal(err)
		}
		artifact, digest, err := build.SaveZIP(t.TempDir(), name, members)
		if err != nil {
			t.Fatal(err)
		}
		req := pypi.WheelVerificationInput{Wheel: pypi.WheelFile{
			Filename: name, Compatibility: target, Revision: source.Revision, Version: version, BytesSHA256: digest,
		}}
		if _, err := PyPI(t.Context(), artifact, req, source, build.Composition{}); err == nil || !strings.Contains(err.Error(), "archive member is not a native executable for linux/arm64:") {
			t.Fatalf("wanted independent ARM64 ELF rejection before ABI audit, got %v", err)
		}
	})
	t.Run("cross_architecture_audit", func(t *testing.T) {
		// Neither selected architecture may be audited on a different host.
		for _, tag := range []string{"manylinux_2_34_x86_64", "manylinux_2_34_aarch64"} {
			if runtime.GOOS == "linux" && ((runtime.GOARCH == "amd64" && strings.HasSuffix(tag, "x86_64")) || (runtime.GOARCH == "arm64" && strings.HasSuffix(tag, "aarch64"))) {
				continue
			}
			err := pypibuild.AuditLinuxWheel(t.Context(), "unused.whl", tag)
			if err == nil || !strings.Contains(err.Error(), "matching native Linux auditor") {
				t.Fatalf("cross-host audit was not rejected before execution: %v", err)
			}
		}
	})
}
