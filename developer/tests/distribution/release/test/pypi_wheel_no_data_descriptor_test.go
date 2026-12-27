package releasetest_test

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/developer/build"
)

// PyPI rejects a ZIP archive whose entries set the data descriptor flag
// (flag bits & 0x08). Every .whl producer must write the CRC and sizes into
// the local header instead of appending a data descriptor.
func TestWheelEntriesCarryNoZIPDataDescriptors(t *testing.T) {
	t.Run("developer build wheel", func(t *testing.T) {
		members := build.Members{
			"ptsip/__init__.py":              {Data: []byte("payload content\n")},
			"ptsip-0.3.8.data/scripts/ptsip": {Data: bytes.Repeat([]byte("native-binary"), 64), Executable: true},
			"ptsip-0.3.8.dist-info/METADATA": {Data: []byte("Metadata-Version: 2.4\nName: PTSIP\nVersion: 0.3.8\n\n")},
			"ptsip-0.3.8.dist-info/WHEEL":    {Data: []byte("Wheel-Version: 1.0\nGenerator: ptsip-build\nRoot-Is-Purelib: false\nTag: py3-none-win_amd64\n")},
			"ptsip-0.3.8.dist-info/empty":    {Data: []byte{}},
			"ptsip-0.3.8.dist-info/RECORD":   {Data: []byte("ptsip/__init__.py,,\n")},
		}
		path, _, err := build.SaveZIP(t.TempDir(), "ptsip-0.3.8-py3-none-win_amd64.whl", members)
		if err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		archive := assertNoZIPDataDescriptor(t, raw)
		contents := map[string][]byte{}
		for _, file := range archive.File {
			reader, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			data, err := io.ReadAll(reader)
			reader.Close()
			if err != nil {
				t.Fatal(err)
			}
			contents[file.Name] = data
			if strings.HasSuffix(file.Name, "/scripts/ptsip") && file.Mode().Perm()&0o111 == 0 {
				t.Fatal("executable permission lost")
			}
		}
		for name, member := range members {
			if !bytes.Equal(contents[name], member.Data) {
				t.Fatalf("wheel member contents differ: %s", name)
			}
		}
	})
	t.Run("release package wheel", func(t *testing.T) {
		registered := map[string]string{"context": "0.2.0"}
		components := []release.PublishedComponent{}
		for id, kind := range map[string]string{"tool": "tool", "profiles": "profiles", "context": "engine"} {
			version := "0.3.8b1"
			if kind == "profiles" {
				version = "pp.1.02"
			}
			if kind == "engine" {
				version = registered[id]
			}
			components = append(components, release.PublishedComponent{ID: id, Kind: kind, Version: version, SourceSHA: strings.Repeat("a", 40), Files: []release.File{{Name: id + ".whl", SHA256: strings.Repeat("b", 64), URL: "https://example.invalid/" + id + ".whl", Platform: "any"}}})
		}
		registry := release.Registry{NumericBase: "0.3.8"}
		snapshot, err := release.RefreshPackage(&registry, strings.Repeat("a", 40), components)
		if err != nil {
			t.Fatal(err)
		}
		makeZip := func(files map[string]string) []byte {
			t.Helper()
			var buffer bytes.Buffer
			writer := zip.NewWriter(&buffer)
			for name, text := range files {
				entry, err := writer.Create(name)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := entry.Write([]byte(text)); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			return buffer.Bytes()
		}
		tool := makeZip(map[string]string{
			"ptsip/__init__.py":                        "existing Tool payload",
			"ptsip-0.3.8b1.dist-info/METADATA":         "Metadata-Version: 2.4\nName: PTSIP\nVersion: 0.3.8b1\nRequires-Dist: PyYAML>=6\n\nTool description\n",
			"ptsip-0.3.8b1.dist-info/entry_points.txt": "[console_scripts]\nptsip=ptsip.cli:main\n",
		})
		profiles := makeZip(map[string]string{
			"src/ptsip/profiles/index.yaml":                                                   "catalog",
			"src/ptsip/profiles/example.ptsip.yaml":                                           "example",
			".ptsip/contracts/release/Platform/Common/profile/project-profile-contracts.yaml": "current: pp.1.02\n",
		})
		wheel, err := release.PackageWheel(tool, profiles, snapshot, registered, "0.3.8.1b1")
		if err != nil {
			t.Fatal(err)
		}
		assertNoZIPDataDescriptor(t, wheel)
	})
}

// assertNoZIPDataDescriptor rejects any archive whose central directory entry
// or local file header sets flag bit 3 (0x08), and reads every member.
func assertNoZIPDataDescriptor(t *testing.T, raw []byte) *zip.Reader {
	t.Helper()
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatalf("unreadable ZIP archive: %v", err)
	}
	local, err := localHeaderFlags(raw)
	if err != nil {
		t.Fatal(err)
	}
	if len(archive.File) == 0 || len(local) != len(archive.File) {
		t.Fatalf("local header count %d differs from central directory count %d", len(local), len(archive.File))
	}
	for _, file := range archive.File {
		if file.Flags&0x08 != 0 {
			t.Fatalf("central directory entry %s sets ZIP data descriptor flag: %#04x", file.Name, file.Flags)
		}
		flags, ok := local[file.Name]
		if !ok {
			t.Fatalf("local header for %s not found", file.Name)
		}
		if flags&0x08 != 0 {
			t.Fatalf("local header for %s sets ZIP data descriptor flag: %#04x", file.Name, flags)
		}
		reader, err := file.Open()
		if err != nil {
			t.Fatalf("open %s: %v", file.Name, err)
		}
		_, readErr := io.Copy(io.Discard, reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			t.Fatalf("read %s: %v / %v", file.Name, readErr, closeErr)
		}
	}
	return archive
}

// localHeaderFlags reads the general purpose bit flags from each local file
// header in order. Local headers carry the compressed size once the data
// descriptor flag is clear, so the next local header is found by skipping it.
func localHeaderFlags(raw []byte) (map[string]uint16, error) {
	flags := map[string]uint16{}
	for offset := 0; offset+30 <= len(raw) && binary.LittleEndian.Uint32(raw[offset:offset+4]) == 0x04034b50; {
		flag := binary.LittleEndian.Uint16(raw[offset+6 : offset+8])
		compressed := int(binary.LittleEndian.Uint32(raw[offset+18 : offset+22]))
		nameLength := int(binary.LittleEndian.Uint16(raw[offset+26 : offset+28]))
		extraLength := int(binary.LittleEndian.Uint16(raw[offset+28 : offset+30]))
		next := offset + 30 + nameLength + extraLength + compressed
		if nameLength == 0 || next > len(raw) {
			return nil, errors.New("truncated or invalid local ZIP header")
		}
		name := string(raw[offset+30 : offset+30+nameLength])
		if _, exists := flags[name]; exists {
			return nil, fmt.Errorf("duplicate local ZIP header: %s", name)
		}
		flags[name] = flag
		offset = next
	}
	return flags, nil
}
