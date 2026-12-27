package releasecontroller

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"

	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
)

// NativeZIPArtifactEvidence is target-specific build/install and archive
// evidence; this is not a whole-run, complete-platform or publication verdict.
type NativeZIPArtifactEvidence struct {
	Origin  ProducingArtifact
	Package github.NativePackage
	Size    int64
}

// ObserveNativeZIPArtifact is the existing AMD64 ZIP job's read-only evidence
// result. A failed unrelated Wheel proof may coexist with a successful native
// ZIP job. No ordinary shipping or all-target acceptance is granted.
func ObserveNativeZIPArtifact(source, version string, target github.NativeTarget, runID, attempt int64, artifact ActionArtifact, api ReleaseAPI, jobLog func(int64) ([]byte, error), download func(int64) ([]byte, error)) (NativeZIPArtifactEvidence, error) {
	fail := func(reason string) (NativeZIPArtifactEvidence, error) {
		return NativeZIPArtifactEvidence{}, fmt.Errorf("G06_NATIVE_ZIP_UNVERIFIED: %s", reason)
	}
	jobName := ""
	switch target {
	case github.NativeTarget{OS: "windows", Architecture: "amd64"}:
		jobName = "Build and install / github / windows-2025"
	case github.NativeTarget{OS: "linux", Architecture: "amd64"}:
		jobName = "Build and install / github / ubuntu-24.04"
	default:
		return fail("unregistered AMD64 native target")
	}
	if version == "" || strings.ContainsAny(version, "/\\:\r\n") || download == nil {
		return fail("invalid candidate expectation")
	}
	expectedArtifact := fmt.Sprintf("github-%s-%s-zip-evidence-%s-attempt-%d", target.OS, target.Architecture, source, attempt)
	if artifact.Name != expectedArtifact {
		return fail("archive identity differs from target/source/attempt")
	}
	proof, err := observeProducingArtifact(source, runID, attempt, jobName, "Preserve exact native ZIP and installation evidence", artifact, api, jobLog, producingNativeZIP, "Build the committed source and verify the isolated installation")
	if err != nil {
		return fail(err.Error())
	}
	raw, err := download(artifact.ID)
	if err != nil || len(raw) > 256<<20 || "sha256:"+Digest(raw) != proof.ArchiveDigest {
		return fail("downloaded Actions archive digest/size differs")
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return fail("unreadable Actions archive")
	}
	filename := "ptsip-" + version + "-" + target.OS + "-" + target.Architecture + ".zip"
	expected := map[string]int64{"identity.txt": 8192, "native-install-test.log": 64 << 20, "artifacts/" + filename: 192 << 20}
	files := map[string][]byte{}
	seen := map[string]bool{}
	for _, entry := range archive.File {
		if seen[entry.Name] {
			return fail("duplicate archive member")
		}
		seen[entry.Name] = true
		if entry.Name == "artifacts/" && entry.FileInfo().IsDir() {
			continue
		}
		limit, ok := expected[entry.Name]
		if !ok || !entry.Mode().IsRegular() || entry.UncompressedSize64 > uint64(limit) {
			return fail("unexpected, unsafe or oversized archive member")
		}
		stream, err := entry.Open()
		if err != nil {
			return fail("archive member unavailable")
		}
		body, readErr := io.ReadAll(io.LimitReader(stream, limit+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil || int64(len(body)) > limit {
			return fail("archive member invalid")
		}
		files[entry.Name] = body
	}
	if len(files) != len(expected) {
		return fail("native archive, identity or installation log missing")
	}
	inner := files["artifacts/"+filename]
	digest := Digest(inner)
	size := int64(len(inner))
	if size <= 0 {
		return fail("actual ZIP bytes absent")
	}
	// Verify the ZIP-in-ZIP identity, not merely the Actions archive's name.
	// Content and installed-runtime acceptance remain with the pre-existing
	// independent native verifier whose exact matching job/log we check below.
	packageArchive, err := zip.NewReader(bytes.NewReader(inner), size)
	if err != nil {
		return fail("inner artifact is not a ZIP")
	}
	rootName := strings.TrimSuffix(filename, ".zip") + "/"
	var packageInventory []byte
	packageMembers := map[string]bool{}
	for _, entry := range packageArchive.File {
		if packageMembers[entry.Name] || !strings.HasPrefix(entry.Name, rootName) {
			return fail("ambiguous or unexpected native ZIP member")
		}
		packageMembers[entry.Name] = true
		if entry.Name != rootName+"package-inventory.json" {
			continue
		}
		if !entry.Mode().IsRegular() || entry.UncompressedSize64 > 4<<20 {
			return fail("unsafe native ZIP inventory")
		}
		stream, err := entry.Open()
		if err != nil {
			return fail("native ZIP inventory unavailable")
		}
		body, readErr := io.ReadAll(io.LimitReader(stream, (4<<20)+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil || len(body) > 4<<20 {
			return fail("native ZIP inventory unreadable")
		}
		packageInventory = body
	}
	var inventory struct {
		SourceRevision string              `json:"source_revision"`
		Version        string              `json:"version"`
		Target         github.NativeTarget `json:"target"`
	}
	if json.Unmarshal(packageInventory, &inventory) != nil || inventory.SourceRevision != source || inventory.Version != version || inventory.Target != target {
		return fail("native ZIP inventory identity differs")
	}

	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(strings.ReplaceAll(string(files["identity.txt"]), "\r\n", "\n"), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || key == "" || value == "" || fields[key] != "" {
			return fail("malformed/duplicate identity field")
		}
		fields[key] = value
	}
	wanted := map[string]string{"source_sha": source, "artifact": filename, "sha256": digest, "size_bytes": strconv.FormatInt(size, 10), "native_target": target.OS + "/" + target.Architecture, "run_id": strconv.FormatInt(runID, 10), "run_attempt": strconv.FormatInt(attempt, 10)}
	if len(fields) != len(wanted) {
		return fail("native ZIP identity field set differs")
	}
	for key, value := range wanted {
		if fields[key] != value {
			return fail("native ZIP identity differs: " + key)
		}
	}
	log := string(files["native-install-test.log"])
	if !strings.Contains(log, "--- PASS: TestGitHubNativeBuildAndInstall (") || !strings.Contains(log, "GitHub native target="+wanted["native_target"]) || !strings.Contains(log, filename+" sha256="+digest+" source="+source) || strings.Contains(log, "--- FAIL: TestGitHubNativeBuildAndInstall") || strings.Contains(log, "--- SKIP: TestGitHubNativeBuildAndInstall") {
		return fail("exact native build and independently verified installation log incomplete")
	}
	candidate := github.NativePackage{FileName: filename, Target: target, ArchiveFormat: "zip", SourceRevision: source, Version: version, SHA256: digest}
	handoff, err := github.ValidateNativePackageOutput(github.NativePackageRequest{Target: target, ArchiveFormat: "zip", SourceRevision: source, Version: version}, candidate, bytes.NewReader(inner))
	if err != nil || handoff.Size() != size {
		return fail("native package bytes do not match producer contract")
	}
	return NativeZIPArtifactEvidence{Origin: proof, Package: handoff.Package(), Size: size}, nil
}

// ReadNativeZIPArtifact is the real read-only GitHub Actions evidence adapter.
// It obtains artifact metadata and bytes independently; callers select the
// candidate IDs, but cannot supply their verification results or digests.
func ReadNativeZIPArtifact(root, source, version string, target github.NativeTarget, runID, attempt, artifactID int64) (NativeZIPArtifactEvidence, error) {
	if artifactID <= 0 {
		return NativeZIPArtifactEvidence{}, fmt.Errorf("invalid native ZIP artifact selection")
	}
	var artifact ActionArtifact
	if err := GitHubReleaseAPI("GET", fmt.Sprintf("%s/artifacts/%d", provenanceRepo, artifactID), nil, &artifact); err != nil || artifact.ID != artifactID {
		return NativeZIPArtifactEvidence{}, fmt.Errorf("G06_NATIVE_ZIP_UNVERIFIED: artifact selection not observed")
	}
	return ObserveNativeZIPArtifact(source, version, target, runID, attempt, artifact, GitHubReleaseAPI, func(jobID int64) ([]byte, error) {
		data, err := Run(root, "gh", "api", "--allow-escape-sequences", fmt.Sprintf("%s/jobs/%d/logs", provenanceRepo, jobID))
		if err != nil {
			return nil, fmt.Errorf("producer job log unavailable")
		}
		return data, nil
	}, func(archiveID int64) ([]byte, error) {
		// Bound the native archive before loading it into memory. No signed
		// URL, credentials, or raw diagnostic output is exposed to callers.
		cmd := exec.Command("gh", "api", fmt.Sprintf("%s/artifacts/%d/zip", provenanceRepo, archiveID))
		cmd.Dir = root
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return nil, fmt.Errorf("native archive reader unavailable")
		}
		if err := cmd.Start(); err != nil {
			return nil, fmt.Errorf("native archive retrieval unavailable")
		}
		const limit = 256 << 20
		raw, readErr := io.ReadAll(io.LimitReader(stdout, limit+1))
		if readErr != nil || len(raw) > limit {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			return nil, fmt.Errorf("native archive unreadable or too large")
		}
		if err := cmd.Wait(); err != nil {
			return nil, fmt.Errorf("native archive retrieval failed")
		}
		return raw, nil
	})
}
