package enginewheel

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/versionsource"
)

type Options struct{ Kind, Target, Binary, Output, SourceSHA string }
type Result struct {
	Status  string `json:"status"`
	Wheel   string `json:"wheel"`
	Receipt string `json:"receipt"`
}
type engine struct {
	Kind     string `json:"kind"`
	ID       string `json:"engine_id"`
	Version  string `json:"version"`
	Manifest string `json:"manifest_ref"`
	Binding  string `json:"execution_binding_ref"`
}

// nativeComponent supplies build identity, never public pip distribution policy.
type nativeComponent struct {
	ID         string   `json:"engine_id"`
	Entrypoint string   `json:"entrypoint"`
	Targets    []string `json:"build_targets"`
	Permission *bool    `json:"permission_from_availability"`
	Authorized *bool    `json:"installed_is_execution_authorization"`
}
type host struct {
	Platform, Suffix string
	Magic            [][]byte
}

var hosts = map[string]host{
	"x86_64-pc-windows-msvc":   {"win_amd64", ".exe", [][]byte{[]byte("MZ")}},
	"x86_64-unknown-linux-gnu": {"manylinux_2_39_x86_64", "", [][]byte{[]byte("\x7fELF")}},
	"aarch64-apple-darwin":     {"macosx_11_0_arm64", "", [][]byte{{0xcf, 0xfa, 0xed, 0xfe}, {0xfe, 0xed, 0xfa, 0xcf}}},
}
var sourcePattern = regexp.MustCompile(`^[0-9a-f]{40}$`)
var versionPattern = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
var kinds = []string{"context", "storage", "validation", "discovery", "execution", "projection"}

func inside(root, ref string) (string, error) {
	if ref == "" || ref == "." || ref == ".." || path.IsAbs(ref) || filepath.IsAbs(ref) || strings.ContainsAny(ref, "\\:") || path.Clean(ref) != ref || strings.HasPrefix(ref, "../") {
		return "", fmt.Errorf("untrusted repository reference: %s", ref)
	}
	target := root
	for _, part := range strings.Split(ref, "/") {
		target = filepath.Join(target, part)
		info, err := os.Lstat(target)
		if err != nil {
			return "", err
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("symlinked package source is not admitted")
		}
	}
	return target, nil
}
func document(root, ref string, value any) error {
	p, err := inside(root, ref)
	if err != nil {
		return err
	}
	info, err := os.Stat(p)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 2097152 {
		return fmt.Errorf("contract metadata too large or not regular: %s", ref)
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, value)
}
func digest(b []byte) string { sum := sha256.Sum256(b); return hex.EncodeToString(sum[:]) }

// writeEngineWheelEntry records one member without a ZIP data descriptor.
// archive/zip's Writer.CreateHeader streams entries and always sets flag bit 3
// (0x08), which PyPI rejects; CreateRaw receives the already compressed bytes
// and writes the CRC and sizes into the local header when that bit is clear.
func writeEngineWheelEntry(archive *zip.Writer, header *zip.FileHeader, data []byte) error {
	var compressed bytes.Buffer
	deflater, err := flate.NewWriter(&compressed, 5)
	if err != nil {
		return err
	}
	if _, err = deflater.Write(data); err != nil {
		deflater.Close()
		return err
	}
	if err = deflater.Close(); err != nil {
		return err
	}
	header.Method = zip.Deflate
	header.Flags &^= 0x08
	for _, r := range header.Name {
		if r < 0x20 || r > 0x7d || r == '\\' {
			if utf8.ValidString(header.Name) {
				header.Flags |= 0x800
			}
			break
		}
	}
	header.CRC32 = crc32.ChecksumIEEE(data)
	header.CompressedSize64 = uint64(compressed.Len())
	header.UncompressedSize64 = uint64(len(data))
	header.CreatorVersion = header.CreatorVersion&0xff00 | 20
	header.ReaderVersion = 20
	if !header.Modified.IsZero() {
		// Match CreateHeader's extended timestamp extra field so timestamps
		// survive in both the local and central headers.
		var extra [9]byte
		binary.LittleEndian.PutUint16(extra[0:2], 0x5455)
		binary.LittleEndian.PutUint16(extra[2:4], 5)
		extra[4] = 1
		binary.LittleEndian.PutUint32(extra[5:9], uint32(header.Modified.Unix()))
		header.Extra = append(header.Extra, extra[:]...)
	}
	writer, err := archive.CreateRaw(header)
	if err != nil {
		return err
	}
	_, err = writer.Write(compressed.Bytes())
	return err
}

func has(values []string, value string) bool {
	for _, item := range values {
		if item == value {
			return true
		}
	}
	return false
}

// Build assembles one registered, already-built engine into an internal
// per-engine verification artifact for subsequent integration into a complete
// PTSIP platform wheel. The intermediate transport Wheel is NOT a public consumer
// dependency or a publication grant. Build never invokes Python or Cargo.
func Build(root string, opts Options) (Result, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return Result{}, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return Result{}, err
	}
	if !sourcePattern.MatchString(opts.SourceSHA) {
		return Result{}, fmt.Errorf("exact 40-character source SHA required")
	}
	if !has(kinds, strings.ToLower(opts.Kind)) {
		return Result{}, fmt.Errorf("engine kind not registered")
	}
	h, ok := hosts[opts.Target]
	if !ok {
		return Result{}, fmt.Errorf("unsupported official engine build target")
	}
	var index struct {
		Schema  string   `json:"schema_version"`
		Entries []engine `json:"official_engine_entries"`
	}
	var plan struct {
		Schema     string            `json:"schema_version"`
		Selection  string            `json:"selection"`
		DefaultIDs []string          `json:"default_available_engine_ids"`
		Components []nativeComponent `json:"components"`
	}
	if err = document(root, "src/ptsip/engines/index.json", &index); err != nil {
		return Result{}, err
	}
	if err = document(root, "src/ptsip/engines/contracts/installation-plan.json", &plan); err != nil {
		return Result{}, err
	}
	versions, err := versionsource.Read(root)
	if err != nil {
		return Result{}, err
	}
	// Intermediate verification owns native source/identity/target only.
	// Consumer distribution is checked at the complete PTSIP Wheel join.
	if index.Schema != "ptsip-official-engine-index/v1" || plan.Schema != "ptsip-engine-installation-plan/v2" ||
		plan.Selection != "REGISTERED_NATIVE_COMPONENTS_FOR_ONE_PTSIP_PLATFORM_WHEEL" {
		return Result{}, fmt.Errorf("official engine index or native installation plan has an invalid contract identity")
	}
	if len(index.Entries) != len(versions.Engines) || len(plan.Components) != len(index.Entries) || len(plan.DefaultIDs) != len(index.Entries) {
		return Result{}, fmt.Errorf("official engine index, native components and defaults must agree")
	}
	ids := map[string]engine{}
	registeredKinds := map[string]bool{}
	components := map[string]nativeComponent{}
	var selected engine
	for _, e := range index.Entries {
		kind := strings.ToLower(e.Kind)
		if !has(kinds, kind) || registeredKinds[kind] {
			return Result{}, fmt.Errorf("unregistered or duplicate engine kind")
		}
		if !versionPattern.MatchString(e.Version) || e.Version != versions.Engines[kind] {
			return Result{}, fmt.Errorf("engine index version differs from src/VERSION: %s", kind)
		}
		registeredKinds[kind] = true
		if _, exists := ids[e.ID]; e.ID == "" || exists {
			return Result{}, fmt.Errorf("missing or duplicate official engine identity")
		}
		ids[e.ID] = e
		if strings.EqualFold(e.Kind, opts.Kind) {
			selected = e
		}
	}
	for _, component := range plan.Components {
		if component.ID == "" {
			return Result{}, fmt.Errorf("missing native component identity")
		}
		if _, exists := components[component.ID]; exists {
			return Result{}, fmt.Errorf("duplicate registered native component identity")
		}
		entry, exists := ids[component.ID]
		if !exists {
			return Result{}, fmt.Errorf("native registry and component identity contract differ")
		}
		if component.Entrypoint != "ptsip-engine-"+strings.ToLower(entry.Kind) ||
			component.Permission == nil || *component.Permission ||
			component.Authorized == nil || *component.Authorized {
			return Result{}, fmt.Errorf("native component identity or nonauthority contract mismatch: %s", component.ID)
		}
		components[component.ID] = component
	}
	defaults := map[string]bool{}
	for _, id := range plan.DefaultIDs {
		if _, registered := ids[id]; defaults[id] || !registered {
			return Result{}, fmt.Errorf("default native component registry is incomplete or duplicated")
		}
		defaults[id] = true
	}
	if selected.ID == "" {
		return Result{}, fmt.Errorf("engine kind not registered in the official catalog")
	}
	kind := strings.ToLower(selected.Kind)
	entrypoint := "ptsip-engine-" + kind
	if !has(components[selected.ID].Targets, opts.Target) {
		return Result{}, fmt.Errorf("native component does not declare host target: %s", opts.Target)
	}
	var manifest struct {
		ID      string `json:"engine_id"`
		Version string `json:"implementation_version"`
	}
	if err = document(root, selected.Manifest, &manifest); err != nil {
		return Result{}, err
	}
	if manifest.ID != selected.ID || manifest.Version != selected.Version {
		return Result{}, fmt.Errorf("engine manifest identity/version mismatch")
	}
	var bindings struct {
		Entries []struct {
			ID         string `json:"engine_id"`
			Version    string `json:"engine_version"`
			Entrypoint string `json:"entrypoint"`
		} `json:"bindings"`
	}
	if err = document(root, selected.Binding, &bindings); err != nil {
		return Result{}, err
	}
	if len(bindings.Entries) != 1 || bindings.Entries[0].ID != selected.ID || bindings.Entries[0].Version != selected.Version || bindings.Entries[0].Entrypoint != entrypoint {
		return Result{}, fmt.Errorf("registered execution binding mismatch")
	}
	binary, err := filepath.Abs(opts.Binary)
	if err != nil {
		return Result{}, err
	}
	info, err := os.Stat(binary)
	if err != nil {
		return Result{}, err
	}
	if !info.Mode().IsRegular() || filepath.Base(binary) != entrypoint+h.Suffix || info.Size() < 64 || info.Size() > 268435456 {
		return Result{}, fmt.Errorf("wrong native component executable name or size")
	}
	contents, err := os.ReadFile(binary)
	if err != nil {
		return Result{}, err
	}
	valid := false
	for _, magic := range h.Magic {
		valid = valid || bytes.HasPrefix(contents, magic)
	}
	if !valid {
		return Result{}, fmt.Errorf("engine artifact does not match declared platform")
	}
	wd := strings.ReplaceAll(entrypoint, "-", "_")
	filename := wd + "-" + selected.Version + "-py3-none-" + h.Platform + ".whl"
	di := wd + "-" + selected.Version + ".dist-info/"
	script := wd + "-" + selected.Version + ".data/scripts/" + entrypoint + h.Suffix
	if _, err := inside(root, "License-Authority/LICENSE.md"); err != nil {
		return Result{}, err
	}
	license, err := exec.Command("git", "-C", root, "cat-file", "blob", opts.SourceSHA+":License-Authority/LICENSE.md").Output()
	if err != nil {
		return Result{}, fmt.Errorf("canonical source license Git blob unavailable: %w", err)
	}
	metadata := fmt.Sprintf("Metadata-Version: 2.4\nName: %s\nVersion: %s\nSummary: Native PTSIP build component for integrated host package\nRequires-Python: >=3.11\nLicense-Expression: LicenseRef-PTSIP-Community-Reciprocity-1.0\nLicense-File: LICENSE.md\nDescription-Content-Type: text/markdown\n\n# PTSIP Engine %s\n\nNative engine component version `%s` (internal verification artifact).\n\nEngine identity: `%s`\n\nSource revision: `%s`\n\nSource, platform and binary digests are bound by the packaged origin and release receipt. Installed availability does not grant runtime authorization.\n", entrypoint, selected.Version, kind, selected.Version, selected.ID, opts.SourceSHA)
	wheelMetadata := fmt.Sprintf("Wheel-Version: 1.0\nGenerator: ptsip-native-component-artifact-go/1\nRoot-Is-Purelib: false\nTag: py3-none-%s\n", h.Platform)
	origin, _ := json.Marshal(map[string]any{"schema_version": "ptsip-independent-wheel-origin/v1", "source_sha": opts.SourceSHA, "engine_id": selected.ID, "engine_version": selected.Version, "host_target": opts.Target, "entrypoint": entrypoint + h.Suffix, "binary_sha256": digest(contents), "execution_authorized": false})
	members := map[string][]byte{script: contents, di + "METADATA": []byte(metadata), di + "WHEEL": []byte(wheelMetadata), di + "licenses/LICENSE.md": license, di + "ptsip-origin.json": append(origin, '\n')}
	names := []string{}
	for name := range members {
		names = append(names, name)
	}
	sort.Strings(names)
	var record bytes.Buffer
	csvWriter := csv.NewWriter(&record)
	for _, name := range names {
		sum := sha256.Sum256(members[name])
		_ = csvWriter.Write([]string{name, "sha256=" + base64.RawURLEncoding.EncodeToString(sum[:]), strconv.Itoa(len(members[name]))})
	}
	recordName := di + "RECORD"
	_ = csvWriter.Write([]string{recordName, "", ""})
	csvWriter.Flush()
	if err = csvWriter.Error(); err != nil {
		return Result{}, err
	}
	members[recordName] = record.Bytes()
	names = append(names, recordName)
	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	for _, name := range names {
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		header.SetModTime(time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC))
		mode := os.FileMode(0644)
		if name == script {
			mode = 0755
		}
		header.SetMode(mode)
		if e := writeEngineWheelEntry(zw, header, members[name]); e != nil {
			return Result{}, e
		}
	}
	if err = zw.Close(); err != nil {
		return Result{}, err
	}
	output, err := filepath.Abs(opts.Output)
	if err != nil {
		return Result{}, err
	}
	if err = os.MkdirAll(output, 0755); err != nil {
		return Result{}, err
	}
	destination := filepath.Join(output, filename)
	receipt := destination + ".receipt.json"
	raw, _ := json.MarshalIndent(map[string]any{"schema_version": "ptsip-independent-wheel-receipt/v1", "source_sha": opts.SourceSHA, "engine_id": selected.ID, "version": selected.Version, "target": opts.Target, "wheel": filename, "wheel_sha256": digest(archive.Bytes()), "binary_sha256": digest(contents), "install_authorized": false, "runtime_authorized": false, "release_verification": "NOT_PERFORMED_BY_ASSEMBLER"}, "", "  ")
	if err = os.WriteFile(destination, archive.Bytes(), 0644); err != nil {
		return Result{}, err
	}
	if err = os.WriteFile(receipt, append(raw, '\n'), 0644); err != nil {
		return Result{}, err
	}
	return Result{"PACKAGED_UNRELEASED", destination, receipt}, nil
}
