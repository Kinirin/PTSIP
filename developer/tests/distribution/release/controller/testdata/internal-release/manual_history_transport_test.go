package releasecontroller

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	spec "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestMAN038HistoryTransportRejectsMutationAndForeignEndpoints(t *testing.T) {
	for _, tc := range []struct{ method, url string }{
		{"POST", "https://api.github.com/repos/Kinirin/PTSIP/releases"},
		{"PATCH", "https://api.github.com/repos/Kinirin/PTSIP/releases/1"},
		{"DELETE", "https://api.github.com/repos/Kinirin/PTSIP/releases/1"},
		{"GET", "https://uploads.github.com/repos/Kinirin/PTSIP/releases/1"},
		{"GET", "https://api.github.com/repos/other/repo/releases"},
		{"GET", "http://api.github.com/repos/Kinirin/PTSIP/releases"},
	} {
		req, e := http.NewRequest(tc.method, tc.url, nil)
		if e != nil {
			t.Fatal(e)
		}
		resp, e := (historyGitHubReadTransport{root: t.TempDir()}).RoundTrip(req)
		if e == nil || resp != nil || !strings.Contains(e.Error(), "read-only") {
			t.Fatalf("forbidden request was not rejected before provider access: %v", e)
		}
	}
}
func TestMAN038HistoryTransportPreservesPaginationAndRejectsBadResponse(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/Kinirin/PTSIP/releases", nil)
	for _, nl := range []string{"\n", "\r\n"} {
		raw := []byte("HTTP/2.0 200 OK" + nl + "Content-Type: application/json" + nl + "Link: <https://api.github.com/repositories/1/releases?page=2>; rel=\"next\"" + nl + nl + "[]")
		resp, e := decodeHistoryGitHubReadResponse(req, raw)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		if e != nil || string(b) != "[]" || !strings.Contains(resp.Header.Get("Link"), "rel=\"next\"") {
			t.Fatalf("read identity lost: %s %v", b, e)
		}
	}
	for _, raw := range []string{"malformed", "HTTP/2.0 403 Forbidden\n\n{}", "HTTP/2.0 200 OK\ninvalid header\n\n[]"} {
		if resp, e := decodeHistoryGitHubReadResponse(req, []byte(raw)); resp != nil || e == nil {
			t.Fatalf("invalid provider response accepted: %s", raw)
		}
	}
}

// Nonproduction exact Git fixture. The real checkout is a read-only source of
// the registered resource payloads. All new Git objects and refs are confined
// to t.TempDir; no production repository branch/worktree is created.
func fixtureGit(t *testing.T, root string, input []byte, extraEnv []string, args ...string) []byte {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root, "-c", "core.autocrlf=false", "-c", "core.longpaths=true", "-c", "user.name=MAN038 fixture", "-c", "user.email=fixture@example.invalid"}, args...)...)
	cmd.Stdin = bytes.NewReader(input)
	cmd.Env = append(os.Environ(), extraEnv...)
	b, e := cmd.CombinedOutput()
	if e != nil {
		t.Fatalf("fixture git %v: %v: %s", args, e, b)
	}
	return b
}
func fixtureSHA(t *testing.T, root string, args ...string) string {
	t.Helper()
	return strings.TrimSpace(string(fixtureGit(t, root, nil, nil, args...)))
}
func fixtureJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
func fixtureArchive(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	ns := make([]string, 0, len(files))
	for n := range files {
		ns = append(ns, n)
	}
	slices.Sort(ns)
	for _, n := range ns {
		w, e := z.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = w.Write(files[n]); e != nil {
			t.Fatal(e)
		}
	}
	if e := z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func fixtureHistoryRepository(t *testing.T) (string, string, string, map[string][]byte, []byte) {
	t.Helper()
	ctx := context.Background()
	wd, e := os.Getwd()
	if e != nil {
		t.Fatal(e)
	}
	sourceRoot := fixtureSHA(t, wd, "rev-parse", "--show-toplevel")
	root := t.TempDir()
	// Reuse committed resources and governing contracts, not arbitrary local files.
	raw := fixtureGit(t, sourceRoot, nil, nil, "archive", "--format=zip", "HEAD", "src", ".ptsip/contracts/release", ".github/release-config", ".github/config-release.json", "developer/policy/ARCH/MPD-ARCH-5000.yaml", "developer/planning/0.3.8/build-release-platform-reconstruction.yaml")
	z, e := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if e != nil {
		t.Fatal(e)
	}
	for _, f := range z.File {
		name := filepath.FromSlash(strings.TrimSuffix(f.Name, "/"))
		if !filepath.IsLocal(name) {
			t.Fatal("fixture archive path invalid")
		}
		dest := filepath.Join(root, name)
		if f.FileInfo().IsDir() {
			if e = os.MkdirAll(dest, 0755); e != nil {
				t.Fatal(e)
			}
			continue
		}
		if !f.Mode().IsRegular() {
			t.Fatalf("fixture archive nonregular %s", f.Name)
		}
		if e = os.MkdirAll(filepath.Dir(dest), 0755); e != nil {
			t.Fatal(e)
		}
		rd, e := f.Open()
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(rd)
		rd.Close()
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(dest, b, 0644); e != nil {
			t.Fatal(e)
		}
	}
	fixtureGit(t, root, nil, nil, "init", "-q")
	fixtureGit(t, root, nil, nil, "add", "--force", ".")
	fixtureGit(t, root, nil, nil, "commit", "--no-gpg-sign", "-qm", "nonproduction current resource fixture")
	current := fixtureSHA(t, root, "rev-parse", "HEAD")
	view := newExactHistorySource(root)
	resources, e := spec.RegisteredPublicationResources(ctx, current, view.read)
	if e != nil {
		t.Fatal(e)
	}
	currentFiles := map[string][]byte{}
	old := map[string][]byte{}
	load := func(name string) []byte { t.Helper(); return fixtureGit(t, root, nil, nil, "show", current+":"+name) }
	// Same recoverable/irrecoverable source setup as the accepted R05 fixture:
	// exact old engine index/manifests and one changed contract, old Profile
	// pp.1.02, no fabricated missing source owners.
	for _, r := range resources {
		b := load(r.SourcePath)
		currentFiles[r.WheelPath] = b
		if strings.HasPrefix(r.Domain, "engines/") {
			old[r.SourcePath] = bytes.Clone(b)
		}
	}
	old["src/ptsip/engines/index.json"] = load("src/ptsip/engines/index.json")
	for _, kind := range []string{"context", "discovery", "execution", "projection", "storage", "validation"} {
		n := "src/ptsip/engines/" + kind + "/manifest.json"
		old[n] = load(n)
	}
	contractPath := "src/ptsip/engines/context/contract.json"
	var contract map[string]any
	if e = json.Unmarshal(old[contractPath], &contract); e != nil {
		t.Fatal(e)
	}
	contract["version"] = "1.0.0"
	old[contractPath] = fixtureJSON(t, contract)
	manifestPath := "src/ptsip/engines/context/manifest.json"
	var manifest map[string]any
	if e = json.Unmarshal(old[manifestPath], &manifest); e != nil {
		t.Fatal(e)
	}
	for _, x := range manifest["capabilities"].([]any) {
		v := x.(map[string]any)
		if v["path"] == contractPath {
			v["version"] = "1.0.0"
			v["sha256"] = Digest(old[contractPath])
		}
	}
	old[manifestPath] = fixtureJSON(t, manifest)
	profilePath := "schemas/ptsip-profile-pp-1.02.schema.json"
	profileBytes := load("src/ptsip/schemas/history/profile/project-profile-pp.1.02.schema.json")
	old[profilePath] = profileBytes
	old["src/ptsip/specdata/ptsip-profile-pp-1.02.schema.json"] = profileBytes
	old["src/ptsip/specdata/project-profile-contracts.yaml"] = []byte("schema_version: ptsip-project-profile-contract-registry/v1\nauthority: PTSIP_PROJECT_PROFILE_CONTRACT_IDENTITY\ncurrent: pp.1.02\ncontracts:\n  - version: pp.1.02\n    lifecycle: CURRENT\n    schema: schemas/ptsip-profile-pp-1.02.schema.json\n")
	old["src/policy/registries/ptsip-support-authority-schema-registry.yaml"] = []byte("schema_version: ptsip-support-authority-schema-registry/v1\npolicy_class: PTSIP_SUPPORT_FEATURE\nregistry_role: SUPPORT_AUTHORITY_CAPABILITY_CATALOG_NOT_PROJECT_AUTHORITY\n")
	old["src/ptsip/specdata/compile-sealed-rbac/candidate-index.json"] = []byte(`{"status":"DRAFT_NON_NORMATIVE"}`)
	old["src/ptsip/specdata/compile-sealed-rbac-registry-fields.json"] = []byte(`{"purpose":"ID_AND_FILE_REFERENCE_DISCOVERY_NOT_CONTRACT_OWNERSHIP"}`)
	// Construct a separate prior commit object with its own exact tree, through
	// a private index outside the fixture checkout. The current index never changes.
	idx := filepath.Join(t.TempDir(), "prior-index")
	env := []string{"GIT_INDEX_FILE=" + idx}
	fixtureGit(t, root, nil, env, "read-tree", "--empty")
	var index bytes.Buffer
	names := make([]string, 0, len(old))
	for n := range old {
		names = append(names, n)
	}
	slices.Sort(names)
	for _, n := range names {
		oid := strings.TrimSpace(string(fixtureGit(t, root, old[n], nil, "hash-object", "-w", "--stdin")))
		fmt.Fprintf(&index, "100644 %s\t%s\n", oid, n)
	}
	fixtureGit(t, root, index.Bytes(), env, "update-index", "--index-info")
	tree := strings.TrimSpace(string(fixtureGit(t, root, nil, env, "write-tree")))
	prior := strings.TrimSpace(string(fixtureGit(t, root, []byte("nonproduction prior resource fixture\n"), nil, "commit-tree", tree)))
	oldWheel := map[string][]byte{"ptsip/package-composition.json": fixtureJSON(t, map[string]string{"source_sha": prior})}
	for n, b := range old {
		if strings.HasPrefix(n, "src/policy/") {
			oldWheel["ptsip/support/"+strings.TrimPrefix(n, "src/policy/")] = b
		} else if strings.HasPrefix(n, "src/") {
			oldWheel[strings.TrimPrefix(n, "src/")] = b
		}
	}
	if fixtureSHA(t, root, "status", "--porcelain") != "" {
		t.Fatal("source fixture not clean")
	}
	return root, current, prior, currentFiles, fixtureArchive(t, oldWheel)
}

type fixtureReadTransport func(*http.Request) (*http.Response, error)

func (f fixtureReadTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type manualProviderFixture struct {
	t                                                              *testing.T
	service, source, prior, priorName                              string
	priorBytes                                                     []byte
	current                                                        map[string][]byte
	githubIDs                                                      map[int64]string
	apiData                                                        map[string]any
	logs, archives                                                 map[int64][]byte
	coords                                                         []boundary.TargetVerificationCoordinate
	published                                                      bool
	previousDiscovery, priorExact, currentByteReads, producerReads int
	partial, corrupt                                               bool
}

func newManualProviderFixture(t *testing.T, service, source, prior string, currentFiles map[string][]byte, oldWheel []byte) *manualProviderFixture {
	f := &manualProviderFixture{t: t, service: service, source: source, prior: prior, priorName: "ptsip-0.3.8b5-py3-none-manylinux_2_34_x86_64.whl", priorBytes: oldWheel, current: map[string][]byte{}, githubIDs: map[int64]string{101: "prior"}, apiData: map[string]any{}, logs: map[int64][]byte{}, archives: map[int64][]byte{}}
	f.apiData["repos/Kinirin/PTSIP/git/ref/heads/main"] = map[string]any{"object": map[string]string{"sha": source}}
	checks := map[string]bool{"installed-version": true, "official-engine-installation": true, "common-contract-lookup": true, "registered-profile-verification": true}
	for i, target := range approvedReleaseTargets {
		runID, jobID, assetID := int64(100+i), int64(200+i), int64(301+i*2)
		attempt := int64(3)
		f.coords = append(f.coords, boundary.TargetVerificationCoordinate{Platform: target, WorkflowRunID: runID, WorkflowRunAttempt: attempt})
		osname, arch, _ := strings.Cut(target, "-")
		filename := "ptsip-0.3.8-" + target + ".zip"
		step, build, job, testName := "Preserve exact native ZIP and installation evidence", "Build the committed source and verify the isolated installation", "Build and install / github / ubuntu-24.04", "TestGitHubNativeBuildAndInstall"
		archiveName := "github-" + target + "-zip-evidence-" + source + "-attempt-3"
		if target == "windows-amd64" {
			job = "Build and install / github / windows-2025"
		}
		if target == "linux-arm64" {
			job = "Build and install / github / ubuntu-24.04-arm"
			step = "Run actions/upload-artifact@v7"
			build = "Build exact committed GitHub ZIP and verify native installation"
			archiveName = "github-" + target + "-zip-evidence-" + source
		}
		tag := map[string]string{"linux-amd64": "manylinux_2_34_x86_64", "linux-arm64": "manylinux_2_34_aarch64", "windows-amd64": "win_amd64"}[target]
		if service == boundary.ServicePyPI {
			filename = "ptsip-0.3.8-py3-none-" + tag + ".whl"
			step, build, testName = "Preserve exact verified Wheel bytes", "Bind exact native Wheel bytes to the successful verification", "TestPyPINativeBuildAndInstall"
			job = map[string]string{"windows-amd64": "Build and install / pypi / windows-2025", "linux-amd64": "Build and install / pypi / Debian Bookworm amd64", "linux-arm64": "Build and install / pypi / Debian Bookworm arm64"}[target]
			archiveName = "wheel-distribution-" + target + "-attempt-3"
		}
		payload := map[string][]byte{}
		for n, b := range currentFiles {
			if service == boundary.ServiceGitHub {
				n = strings.TrimSuffix(filename, ".zip") + "/" + n
			}
			payload[n] = b
		}
		if service == boundary.ServiceGitHub {
			payload[strings.TrimSuffix(filename, ".zip")+"/fixture-target.txt"] = []byte(target)
		} else {
			payload["fixture-target.txt"] = []byte(target)
		}
		raw := fixtureArchive(t, payload)
		digest := Digest(raw)
		f.current[filename] = raw
		f.githubIDs[int64(110+i)] = filename
		var log string
		names := map[int64]string{assetID: archiveName}
		steps := []any{map[string]any{"name": build, "status": "completed", "conclusion": "success"}, map[string]any{"name": step, "status": "completed", "conclusion": "success", "started_at": "2026-12-25T08:57:38Z", "completed_at": "2026-12-25T08:57:39Z"}}
		if service == boundary.ServiceGitHub {
			pkg := github.NativePackage{FileName: filename, Target: github.NativeTarget{OS: osname, Architecture: arch}, ArchiveFormat: "zip", SourceRevision: source, Version: "0.3.8", SHA256: digest}
			log = "publisher-github-measurement=" + string(fixtureJSON(t, github.VerifiedReleasePackage{Package: pkg, ByteCount: int64(len(raw)), CompositionPassed: true, InstallSmoke: checks})) + "\n"
		} else {
			wheel := pypi.WheelFile{Filename: filename, Version: "0.3.8", Revision: source, BytesSHA256: digest, Compatibility: pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: tag, NativeTarget: pypi.NativeTarget{OS: osname, Architecture: arch}}}
			producer := fixtureJSON(t, map[string]any{"wheel_path": "fixture", "wheel": wheel, "production_checks": pypi.WheelChecks{FilenameAndTagsMatch: true, BytesMatchDigest: true}, "size": len(raw)})
			independent := fixtureJSON(t, pypi.IndependentlyCheckedWheel{Wheel: wheel, MeasuredSize: int64(len(raw)), ContentsPassed: true, InstallResults: checks})
			f.archives[assetID+1] = fixtureArchive(t, map[string][]byte{"producer.json": producer, "independent.json": independent})
			names[assetID+1] = "wheel-verification-" + target + "-attempt-3"
			steps = append(steps, map[string]any{"name": "Preserve producer and independent Wheel measurements", "status": "completed", "conclusion": "success", "started_at": "2026-12-25T08:57:33Z", "completed_at": "2026-12-25T08:57:34Z"})
		}
		log += fmt.Sprintf("artifact=%s sha256=%s source=%s\n--- PASS: %s (0.1s)\n", filename, digest, source, testName)
		f.archives[assetID] = fixtureArchive(t, map[string][]byte{filename: raw, "native-install-test.log": []byte(log)})
		var metadata []any
		for _, id := range []int64{assetID, assetID + 1} {
			name, ok := names[id]
			if !ok {
				continue
			}
			m := map[string]any{"id": id, "name": name, "digest": "sha256:" + Digest(f.archives[id]), "expired": false, "workflow_run": map[string]any{"id": runID, "head_sha": source}}
			metadata = append(metadata, m)
			f.apiData[fmt.Sprintf("%s/artifacts/%d", provenanceRepo, id)] = m
			begin, end := "38", "39"
			if id == assetID+1 {
				begin, end = "33", "34"
			}
			f.logs[jobID] = append(f.logs[jobID], []byte(fmt.Sprintf("2026-12-25T08:57:%s.01Z SHA256 digest of uploaded artifact is %s\n2026-12-25T08:57:%s.01Z Artifact %s successfully finalized. Artifact ID %d\n", begin, Digest(f.archives[id]), end, name, id))...)
		}
		prefix := fmt.Sprintf("%s/runs/%d", provenanceRepo, runID)
		runPath := fmt.Sprintf("%s/attempts/%d", prefix, attempt)
		f.apiData[runPath] = map[string]any{"id": runID, "run_attempt": attempt, "head_sha": source, "path": toolingVerificationWorkflow, "event": "workflow_dispatch", "status": "completed", "conclusion": "success", "repository": map[string]string{"full_name": "Kinirin/PTSIP"}}
		f.apiData[runPath+"/jobs?per_page=100&page=1"] = map[string]any{"jobs": []any{map[string]any{"id": jobID, "run_id": runID, "run_attempt": attempt, "head_sha": source, "name": job, "status": "completed", "conclusion": "success", "steps": steps}}}
		f.apiData[prefix+"/artifacts?per_page=100&page=1"] = map[string]any{"artifacts": metadata}
	}
	return f
}
func (f *manualProviderFixture) assetRows(prior bool) []any {
	rows := []any{}
	for id, name := range f.githubIDs {
		if prior != (name == "prior") {
			continue
		}
		var b []byte
		if prior {
			name = f.priorName
			b = f.priorBytes
		} else {
			b = f.current[name]
		}
		rows = append(rows, map[string]any{"id": id, "name": name, "size": len(b), "digest": "sha256:" + Digest(b), "state": "uploaded"})
	}
	if f.partial && !prior && len(rows) > 0 {
		rows = rows[:len(rows)-1]
	}
	return rows
}
func (f *manualProviderFixture) githubRelease(prior bool) map[string]any {
	id, sha, title, when := int64(2), f.source, "PTSIP_Package 0.3.8", "2026-12-27T08:00:00Z"
	if prior {
		id, sha, title, when = 1, f.prior, "PTSIP_Package 0.3.8b5", "2026-12-20T08:00:00Z"
	}
	return map[string]any{"id": id, "tag_name": "ptsip-release-" + sha, "name": title, "draft": false, "prerelease": prior, "published_at": when, "assets": f.assetRows(prior)}
}
func (f *manualProviderFixture) ghData(endpoint string) ([]byte, error) {
	p := "repos/Kinirin/PTSIP/"
	switch endpoint {
	case p + "releases?per_page=100&page=1":
		rows := []any{f.githubRelease(true)}
		if f.published {
			rows = append(rows, f.githubRelease(false))
		}
		return fixtureJSON(f.t, rows), nil
	case p + "releases/tags/ptsip-release-" + f.prior:
		f.priorExact++
		return fixtureJSON(f.t, f.githubRelease(true)), nil
	case p + "releases/tags/ptsip-release-" + f.source:
		if f.published {
			return fixtureJSON(f.t, f.githubRelease(false)), nil
		}
	case p + "releases/1/assets?per_page=100&page=1":
		return fixtureJSON(f.t, f.assetRows(true)), nil
	case p + "releases/2/assets?per_page=100&page=1":
		if f.published {
			return fixtureJSON(f.t, f.assetRows(false)), nil
		}
	case p + "git/ref/tags/ptsip-release-" + f.prior:
		return fixtureJSON(f.t, map[string]any{"ref": "refs/tags/ptsip-release-" + f.prior, "object": map[string]string{"type": "commit", "sha": f.prior}}), nil
	case p + "git/ref/tags/ptsip-release-" + f.source:
		if f.published {
			return fixtureJSON(f.t, map[string]any{"ref": "refs/tags/ptsip-release-" + f.source, "object": map[string]string{"type": "commit", "sha": f.source}}), nil
		}
	}
	return nil, fmt.Errorf("unexpected GitHub fixture endpoint %s", endpoint)
}
func fixtureResponse(r *http.Request, code int, b []byte) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(b)), ContentLength: int64(len(b)), Request: r}
}
func (f *manualProviderFixture) pyRows(prior bool) []any {
	rows := []any{}
	add := func(name string, b []byte) {
		rows = append(rows, map[string]any{"filename": name, "packagetype": "bdist_wheel", "size": len(b), "digests": map[string]string{"sha256": Digest(b)}, "yanked": false, "url": "https://files.pythonhosted.org/packages/fixture/" + name})
	}
	if prior {
		add(f.priorName, f.priorBytes)
	} else {
		for n, b := range f.current {
			add(n, b)
		}
		if f.partial && len(rows) > 0 {
			rows = rows[:len(rows)-1]
		}
	}
	return rows
}
func (f *manualProviderFixture) reads() manualHistoryReads {
	return manualHistoryReads{
		api: func(method, endpoint string, payload, out any) error {
			if method != "GET" || payload != nil {
				f.t.Fatalf("mutation attempted %s %s", method, endpoint)
			}
			v, ok := f.apiData[endpoint]
			if !ok {
				return fmt.Errorf("unexpected producer fixture endpoint %s", endpoint)
			}
			f.producerReads++
			return json.Unmarshal(fixtureJSON(f.t, v), out)
		},
		jobLog: func(id int64) ([]byte, error) {
			b, ok := f.logs[id]
			if !ok {
				return nil, fmt.Errorf("unknown job")
			}
			return b, nil
		},
		archive: func(id int64) ([]byte, error) {
			b, ok := f.archives[id]
			if !ok {
				return nil, fmt.Errorf("unknown archive")
			}
			return b, nil
		},
		githubRaw: func(limit int64, args ...string) ([]byte, error) {
			if len(args) == 0 {
				return nil, fmt.Errorf("missing read endpoint")
			}
			if args[0] == "repos/Kinirin/PTSIP/releases?per_page=100&page=1" {
				f.previousDiscovery++
				if f.published {
					f.t.Fatal("latest rediscovered after handoff")
				}
			}
			for id, name := range f.githubIDs {
				if args[0] == fmt.Sprintf("repos/Kinirin/PTSIP/releases/assets/%d", id) {
					if name == "prior" {
						return f.priorBytes, nil
					}
					f.currentByteReads++
					b := f.current[name]
					if f.corrupt {
						return append(bytes.Clone(b), 0), nil
					}
					return b, nil
				}
			}
			return f.ghData(args[0])
		},
		githubTransport: fixtureReadTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.URL.Host != "api.github.com" || r.Header.Get("Authorization") != "" {
				f.t.Fatalf("mutation/credentials requested: %s %s", r.Method, r.URL)
			}
			b, e := f.ghData(strings.TrimPrefix(r.URL.RequestURI(), "/"))
			if e != nil {
				return nil, e
			}
			return fixtureResponse(r, 200, b), nil
		}),
		pypiTransport: fixtureReadTransport(func(r *http.Request) (*http.Response, error) {
			if r.Method != "GET" || r.Header.Get("Authorization") != "" {
				f.t.Fatalf("mutation/credentials requested: %s %s", r.Method, r.URL)
			}
			if r.URL.Host == "pypi.org" {
				switch r.URL.Path {
				case "/pypi/ptsip/json":
					f.previousDiscovery++
					if f.published {
						f.t.Fatal("latest rediscovered after handoff")
					}
					return fixtureResponse(r, 200, fixtureJSON(f.t, map[string]any{"info": map[string]string{"name": "ptsip"}, "releases": map[string]any{"0.3.8b5": f.pyRows(true)}})), nil
				case "/pypi/ptsip/0.3.8b5/json":
					f.priorExact++
					return fixtureResponse(r, 200, fixtureJSON(f.t, map[string]any{"info": map[string]string{"name": "ptsip", "version": "0.3.8b5"}, "urls": f.pyRows(true)})), nil
				case "/pypi/ptsip/0.3.8/json":
					if !f.published {
						return fixtureResponse(r, 404, []byte("{}")), nil
					}
					return fixtureResponse(r, 200, fixtureJSON(f.t, map[string]any{"info": map[string]string{"name": "ptsip", "version": "0.3.8"}, "urls": f.pyRows(false)})), nil
				}
			}
			if r.URL.Host == "files.pythonhosted.org" {
				name := filepath.Base(r.URL.Path)
				if name == f.priorName {
					return fixtureResponse(r, 200, f.priorBytes), nil
				}
				if b, ok := f.current[name]; ok && f.published {
					f.currentByteReads++
					if f.corrupt {
						b = append(bytes.Clone(b), 0)
					}
					return fixtureResponse(r, 200, b), nil
				}
			}
			return nil, fmt.Errorf("unexpected PyPI fixture endpoint %s", r.URL)
		}),
	}
}

func TestMAN038ManualHistoryIntegratedPositive(t *testing.T) {
	root, current, prior, currentFiles, priorWheel := fixtureHistoryRepository(t)
	for _, service := range []string{boundary.ServiceGitHub, boundary.ServicePyPI} {
		t.Run(service, func(t *testing.T) {
			f := newManualProviderFixture(t, service, current, prior, currentFiles, priorWheel)
			reads := f.reads()
			h, e := prepareManualHistoryHandoff(root, current, "0.3.8", service, f.coords, reads)
			if e != nil {
				t.Fatalf("prepare actual shared route: %v", e)
			}
			if h.Previous.Previous.SourceSHA != prior || h.Previous.Candidate.SourceSHA != current || h.Previous.Previous.ArtifactSHA256 != Digest(priorWheel) || h.PublicationAuthorized || len(h.Artifacts) != 3 || len(h.ObservedAssets) != 0 || f.previousDiscovery != 1 || h.Review == nil || h.Review.PublicationAuthorized {
				t.Fatalf("exact prepublication preparation not established: %+v", h)
			}
			raw := fixtureJSON(t, h)
			handoffDigest := Digest(raw)
			var restored ManualHistoryHandoff
			if e = json.Unmarshal(raw, &restored); e != nil {
				t.Fatal(e)
			}
			if Digest(fixtureJSON(t, restored)) != handoffDigest {
				t.Fatal("handoff readback identity differs")
			}
			f.published = true
			// Full actual shared production-path observation with fixture transport.
			beforeProducer := f.producerReads
			beforePriorExact := f.priorExact
			out, e := observeManualHistory(root, restored, reads)
			if e != nil {
				t.Fatalf("integrated actual observation: %v", e)
			}
			if out.Status != "SERVICE_ASSETS_OBSERVED_HISTORY_CANDIDATE" || len(out.Artifacts) != 3 || len(out.PlatformMetadata) != 3 || len(out.Records) != 2 || out.PublicationAuthorized || out.HistoryPersisted || out.OwnerPersonalExecution != "INDEPENDENT_CONFIRMATION_REQUIRED" || !out.History.ComparisonReady || !out.History.HistoryReady || out.History.Previous != restored.Previous.Previous || f.previousDiscovery != 1 || f.priorExact <= beforePriorExact || f.currentByteReads != 3 || f.producerReads <= beforeProducer {
				t.Fatalf("integrated result did not reach candidate History plan: %+v; producer reads %d prior reads %d current bytes %d discovery %d", out, f.producerReads, f.priorExact, f.currentByteReads, f.previousDiscovery)
			}
			counts := map[string]int{}
			for _, item := range out.History.Items {
				counts[item.Status]++
				if item.Status == "UNRESOLVED" && (!item.Deferred || item.Lineage == nil || item.PreviousSHA != "") {
					t.Fatalf("R05 invalid deferral %+v", item)
				}
			}
			if counts["CHANGED"] != 2 || counts["UNCHANGED"] != 5 || counts["UNRESOLVED"] != 5 {
				t.Fatalf("unexpected comparison counts %v", counts)
			}
			for _, rec := range out.Records {
				for _, path := range []string{rec.ArchivePath, rec.EvidencePath} {
					if _, e := os.Stat(filepath.Join(root, filepath.FromSlash(path))); !os.IsNotExist(e) {
						t.Fatalf("History persisted or unexpected path %s: %v", path, e)
					}
				}
			}
			if fixtureSHA(t, root, "status", "--porcelain") != "" {
				t.Fatal("fixture worktree mutated")
			}
			// Negative checks now reach the integrated provider boundary, not
			// just malformed input rejection. No current complete record or write.
			f.partial = true
			bad, e := observeManualHistory(root, restored, reads)
			if e == nil || bad.Status != "BLOCKED" || bad.PublicationAuthorized || bad.HistoryPersisted || len(bad.Records) != 0 || len(bad.PlatformMetadata) != 2 {
				t.Fatalf("partial integrated state accepted: %+v %v", bad, e)
			}
			f.partial = false
			f.corrupt = true
			bad, e = observeManualHistory(root, restored, reads)
			if e == nil || bad.Status != "BLOCKED" || len(bad.Records) != 0 || bad.HistoryPersisted || bad.PublicationAuthorized {
				t.Fatalf("conflicting actual bytes accepted: %+v %v", bad, e)
			}
			f.corrupt = false
			// Structurally valid but altered preserved report must fail at
			// the final real comparison equality gate, after provider reads.
			altered := restored
			altered.Previous.SourceInventorySHA = strings.Repeat("f", 64)
			bad, e = observeManualHistory(root, altered, reads)
			if e == nil || !strings.Contains(e.Error(), "preserved prepublication comparison differs") || len(bad.Records) != 0 || bad.HistoryPersisted {
				t.Fatalf("altered comparison accepted: %+v %v", bad, e)
			}
			if fixtureSHA(t, root, "status", "--porcelain") != "" {
				t.Fatal("negative provider cases mutated fixture")
			}
			t.Logf("service=%s current=%s prior=%s handoff_sha256=%s candidate_records=%d comparison_counts=%v complete_byte_reads=3 no_persistence=true", service, current, prior, handoffDigest, len(out.Records), counts)
		})
	}
}
