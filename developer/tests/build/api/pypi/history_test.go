package pypi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/history"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
	"github.com/Kinirin/PTSIP/developer/build"
	specification "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
)

func TestPyPIPublishedWheelHistoryConsumer(t *testing.T) {
	ctx := context.Background()
	rootBytes, err := exec.CommandContext(ctx, "git", "rev-parse", "--show-toplevel").Output()
	if err != nil {
		t.Fatal(err)
	}
	root := strings.TrimSpace(string(rootBytes))
	git := func(ctx context.Context, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...).Output()
	}
	head, err := git(ctx, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	revision := strings.TrimSpace(string(head))
	source, err := build.OpenSource(ctx, root, revision)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = source.Close() })
	read := func(ctx context.Context, sha, name string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if sha != source.Revision {
			return nil, errors.New("fixture has no other source revision")
		}
		return source.Read(name)
	}
	configRoot := t.TempDir()
	schemaPath := ".github/release-config/pypi.schema.json"
	for _, file := range []struct{ source, dest string }{
		{schemaPath, schemaPath},
		{"developer/tests/build/pypi/testdata/pypi.json", pypi.ConfigPath},
	} {
		raw, err := git(ctx, "show", revision+":"+file.source)
		if err != nil {
			t.Fatal(err)
		}
		if file.dest == pypi.ConfigPath {
			raw = bytes.ReplaceAll(raw, []byte("test.pypi.org"), []byte("pypi.org"))
			raw = bytes.ReplaceAll(raw, []byte("testpypi"), []byte("pypi"))
		}
		dest := filepath.Join(configRoot, filepath.FromSlash(file.dest))
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	config, err := pypi.LoadConfig(configRoot, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	version := source.Versions.DistributionVersion()
	filename := "ptsip-" + version + "-py3-none-win_amd64.whl"
	inventory, err := specification.RegisteredPublicationResources(ctx, revision, read)
	if err != nil || len(inventory) == 0 {
		t.Fatalf("registered source inventory: %v", err)
	}
	targets, err := specification.RegisteredHistoryTargets(inventory)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	for _, resource := range inventory {
		body, err := read(ctx, revision, resource.SourcePath)
		if err != nil {
			t.Fatal(err)
		}
		entry, err := archive.Create(resource.WheelPath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	// A self-declared source revision must not replace independent evidence.
	entry, err := archive.Create("ptsip-asserted-source.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(entry, "{\"source_sha\":\""+revision+"\"}"); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	body := raw.Bytes()
	wheel := pypi.WheelFile{Filename: filename, Version: version, Revision: revision,
		Compatibility: config.BuildInput().Targets[0], BytesSHA256: wheelDigest(body)}
	production := pypi.WheelProduction{Project: "PTSIP", Release: version, GitCommit: revision, RequestedTag: wheel.Compatibility}
	handoff, err := pypi.ValidateWheelOutput(production, wheel, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	publication := specification.Publication{Platform: "pypi", Reference: "PTSIP/" + version, Version: version,
		SourceSHA: revision, ArtifactName: filename, ArtifactSHA256: wheel.BytesSHA256}
	// This is a test-only owner fixture. No real build, install, publication,
	// attestation or runtime evidence-owner registration is asserted.
	evidence := pypi.IndependentlyCheckedWheel{Wheel: wheel, MeasuredSize: handoff.Size(),
		ContentsPassed: true, InstallResults: map[string]bool{"fixture-wheel-start": true}}
	owner := func(_ context.Context, project, selectedVersion, sha, name, digest string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
		if project != "PTSIP" || selectedVersion != version || sha != revision || name != filename || digest != wheel.BytesSHA256 {
			return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, errors.New("fixture evidence coordinates differ")
		}
		return handoff, evidence, nil
	}
	register := func(ctx context.Context, sha string) ([]specification.PublishedResource, error) {
		return specification.RegisteredPublicationResources(ctx, sha, read)
	}
	metadata := publicationMetadata(version, filename, "files.pythonhosted.org", body)
	downloads := 0
	transport := wheelTransport(t, "https://pypi.org", version, metadata, body, 200, nil, &downloads)
	verify := specification.PublishedWheelVerifier(history.Observer(config, "PTSIP", transport, owner), register, read)
	contracts, err := verify(ctx, publication)
	if err != nil || len(contracts) != len(inventory) || downloads != 1 {
		t.Fatalf("history consumer did not receive exact publication inventory: %d %v downloads=%d", len(contracts), err, downloads)
	}
	for _, contract := range contracts {
		want, err := read(ctx, revision, contract.SourcePath)
		if err != nil || !bytes.Equal(want, contract.Bytes) || contract.SHA256 != wheelDigest(want) {
			t.Fatalf("source comparison failed: %s %v", contract.SourcePath, err)
		}
	}
	historyRoot := t.TempDir()
	plan, err := specification.PrepareHistory(ctx, historyRoot, publication, publication, verify, targets, nil)
	if err != nil || len(plan.Records()) != 0 {
		t.Fatalf("identical verified publication produced history: %v %v", plan.Records(), err)
	}
	for _, tc := range []struct {
		name              string
		noOwner           bool
		ownerError        bool
		change            func(*pypi.IndependentlyCheckedWheel)
		changePublication func(*specification.Publication)
		changeMetadata    func(*query.Metadata)
	}{
		{name: "missing owner despite internal SHA", noOwner: true},
		{name: "owner evidence unavailable", ownerError: true},
		{name: "wrong source revision", change: func(e *pypi.IndependentlyCheckedWheel) { e.Wheel.Revision = strings.Repeat("f", 40) }},
		{name: "wrong independent digest", change: func(e *pypi.IndependentlyCheckedWheel) { e.Wheel.BytesSHA256 = strings.Repeat("0", 64) }},
		{name: "wrong independent size", change: func(e *pypi.IndependentlyCheckedWheel) { e.MeasuredSize++ }},
		{name: "failed independent contents", change: func(e *pypi.IndependentlyCheckedWheel) { e.ContentsPassed = false }},
		{name: "missing independent install", change: func(e *pypi.IndependentlyCheckedWheel) { e.InstallResults = nil }},
		{name: "wrong requested SHA", changePublication: func(p *specification.Publication) { p.SourceSHA = strings.Repeat("0", 40) }},
		{name: "wrong requested digest", changePublication: func(p *specification.Publication) { p.ArtifactSHA256 = strings.Repeat("0", 64) }},
		{name: "wrong reference", changePublication: func(p *specification.Publication) { p.Reference = "other/" + version }},
		{name: "CI success without publication", changeMetadata: func(m *query.Metadata) { m.Files = []query.DistributionFile{} }},
		{name: "published other digest", changeMetadata: func(m *query.Metadata) { d := strings.Repeat("0", 64); m.Files[0].Digests.SHA256 = &d }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := publication
			m := publicationMetadata(version, filename, "files.pythonhosted.org", body)
			e := evidence
			if tc.change != nil {
				tc.change(&e)
			}
			if tc.changePublication != nil {
				tc.changePublication(&p)
			}
			if tc.changeMetadata != nil {
				tc.changeMetadata(&m)
			}
			provider := func(ctx context.Context, project, v, sha, name, digest string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
				h, _, err := owner(ctx, project, v, sha, name, digest)
				if tc.ownerError {
					err = errors.New("owner evidence is unavailable")
				}
				return h, e, err
			}
			if tc.noOwner {
				provider = nil
			}
			calls := 0
			transport := wheelTransport(t, "https://pypi.org", version, m, body, 200, nil, &calls)
			registered := 0
			verifier := specification.PublishedWheelVerifier(history.Observer(config, "PTSIP", transport, provider),
				func(ctx context.Context, sha string) ([]specification.PublishedResource, error) {
					registered++
					return register(ctx, sha)
				}, read)
			if got, err := verifier(ctx, p); err == nil || got != nil || registered != 0 {
				t.Fatalf("unverified evidence reached history: %v %v registrations=%d", got, err, registered)
			}
			if got, err := specification.PrepareHistory(ctx, historyRoot, p, p, verifier, targets, nil); err == nil || len(got.Records()) != 0 {
				t.Fatalf("unverified evidence prepared history: %v %v", got.Records(), err)
			}
		})
	}
	if entries, err := os.ReadDir(historyRoot); err != nil || len(entries) != 0 {
		t.Fatalf("read-only fixture wrote history: %v %v", entries, err)
	}
	// TestPyPI cannot be silently treated as the official pypi history platform.
	testConfigPath := filepath.Join(configRoot, filepath.FromSlash(pypi.ConfigPath))
	testSettings, err := git(ctx, "show", revision+":developer/tests/build/pypi/testdata/pypi.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(testConfigPath, testSettings, 0600); err != nil {
		t.Fatal(err)
	}
	testConfig, err := pypi.LoadConfig(configRoot, pypi.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	testDownloads := 0
	testTransport := wheelTransport(t, "https://test.pypi.org", version,
		publicationMetadata(version, filename, "test-files.pythonhosted.org", body), body, 200, nil, &testDownloads)
	testVerifier := specification.PublishedWheelVerifier(history.Observer(testConfig, "PTSIP", testTransport, owner), register, read)
	if got, err := testVerifier(ctx, publication); err == nil || got != nil || testDownloads != 0 {
		t.Fatalf("TestPyPI was admitted as official history: %v %v", got, err)
	}
	t.Run("distinct publications", func(t *testing.T) {
		verifyHistoryOfDistinctPyPIReleases(t, config, source)
	})
}

type wheelPublicationFixture struct {
	publication specification.Publication
	handoff     pypi.WheelHandoff
	independent pypi.IndependentlyCheckedWheel
	body        []byte
}

func fixtureHistoryWheel(t *testing.T, config pypi.Config, revision, version string, members map[string][]byte) wheelPublicationFixture {
	t.Helper()
	var raw bytes.Buffer
	archive := zip.NewWriter(&raw)
	for _, name := range slices.Sorted(maps.Keys(members)) {
		entry, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(members[name]); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	body := raw.Bytes()
	wheel := pypi.WheelFile{Filename: "ptsip-" + version + "-py3-none-win_amd64.whl", Version: version, Revision: revision,
		Compatibility: config.BuildInput().Targets[0], BytesSHA256: wheelDigest(body)}
	production := pypi.WheelProduction{Project: "PTSIP", Release: version, GitCommit: revision, RequestedTag: wheel.Compatibility}
	handoff, err := pypi.ValidateWheelOutput(production, wheel, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	return wheelPublicationFixture{
		publication: specification.Publication{Platform: "pypi", Reference: "PTSIP/" + version, Version: version,
			SourceSHA: revision, ArtifactName: wheel.Filename, ArtifactSHA256: wheel.BytesSHA256},
		handoff: handoff,
		independent: pypi.IndependentlyCheckedWheel{Wheel: wheel, MeasuredSize: handoff.Size(), ContentsPassed: true,
			InstallResults: map[string]bool{"fixture-wheel-start": true}},
		body: body,
	}
}

func verifyHistoryOfDistinctPyPIReleases(t *testing.T, config pypi.Config, baseline *build.Source) {
	ctx := context.Background()
	const key = "AEC_list"
	const schemaPath = "src/ptsip/schemas/storage/rbac/aec-list.schema.json"
	const anchorPath = "src/ptsip/schemas/shared/history-fixture.schema.json"
	const schemaVersion = "SCH.7.00"
	const version = "1.1.0"
	revision := strings.Repeat("a", 40)
	anchor := []byte(`{"$defs":{"condition":{"$anchor":"stable","type":"object"}}}`)
	const catalogPath = "src/ptsip/schemas/config.json"
	catalog, err := baseline.Read(catalogPath)
	if err != nil {
		t.Fatal(err)
	}
	var settings map[string]map[string]json.RawMessage
	if err := json.Unmarshal(catalog, &settings); err != nil {
		t.Fatal(err)
	}
	var rbac map[string]map[string]any
	if err := json.Unmarshal(settings["storage"]["Responsibility-Authority"], &rbac); err != nil {
		t.Fatal(err)
	}
	rbac[key]["version"] = schemaVersion
	settings["storage"]["Responsibility-Authority"], err = json.Marshal(rbac)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err = json.Marshal(settings)
	if err != nil {
		t.Fatal(err)
	}
	versionSource, err := baseline.Read("src/VERSION")
	if err != nil {
		t.Fatal(err)
	}
	oldVersion := fmt.Sprintf("version = %q", baseline.Versions.PackageVersion)
	oldSchemaVersion := fmt.Sprintf("%s = %q", key, baseline.Versions.Schemas[key])
	if !bytes.Contains(versionSource, []byte(oldVersion)) || !bytes.Contains(versionSource, []byte(oldSchemaVersion)) {
		t.Fatal("fixture version declarations do not match the baseline")
	}
	versionSource = bytes.Replace(versionSource, []byte(oldVersion), []byte(fmt.Sprintf("version = %q", version)), 1)
	versionSource = bytes.Replace(versionSource, []byte(oldSchemaVersion), []byte(fmt.Sprintf("%s = %q", key, schemaVersion)), 1)
	schema := []byte(fmt.Sprintf(`{"$id":"urn:ptsip:aec_list","version":%q,"$ref":"../../shared/history-fixture.schema.json#stable"}`, schemaVersion))
	// The previous view is the committed source. Changes for the new simulated
	// release exist only in this exact-revision fixture.
	overlay := map[string][]byte{catalogPath: catalog, "src/VERSION": versionSource, schemaPath: schema, anchorPath: anchor}
	read := func(_ context.Context, sha, name string) ([]byte, error) {
		switch sha {
		case baseline.Revision:
			return baseline.Read(name)
		case revision:
			if body, ok := overlay[name]; ok {
				return body, nil
			}
			return baseline.Read(name)
		default:
			return nil, fmt.Errorf("no fixture source for %s", sha)
		}
	}
	register := func(ctx context.Context, sha string) ([]specification.PublishedResource, error) {
		return specification.RegisteredPublicationResources(ctx, sha, read)
	}
	members := func(resources []specification.PublishedResource, sha string) map[string][]byte {
		files := map[string][]byte{}
		for _, resource := range resources {
			body, err := read(ctx, sha, resource.SourcePath)
			if err != nil {
				t.Fatal(err)
			}
			files[resource.WheelPath] = body
		}
		return files
	}
	priorInventory, err := register(ctx, baseline.Revision)
	if err != nil {
		t.Fatal(err)
	}
	currentInventory, err := register(ctx, revision)
	if err != nil {
		t.Fatal(err)
	}
	targets, err := specification.RegisteredHistoryTargets(currentInventory)
	if err != nil {
		t.Fatal(err)
	}
	previous := fixtureHistoryWheel(t, config, baseline.Revision, baseline.Versions.DistributionVersion(), members(priorInventory, baseline.Revision))
	currentMembers := members(currentInventory, revision)
	currentMembers[strings.TrimPrefix(anchorPath, "src/")] = anchor
	next := fixtureHistoryWheel(t, config, revision, version, currentMembers)
	root := t.TempDir()
	for _, tc := range []struct {
		name, diagnostic                    string
		badMember, badVersion, badReference bool
		missingPublishedReference, changedPublishedReference bool
	}{
		{name: "only changed owner is archived"},
		{name: "published contract differs from its source", badMember: true, diagnostic: "differs from exact source"},
		{name: "schema version differs from its registration", badVersion: true, diagnostic: "identity or version differs"},
		{name: "historical anchor resolves to different bytes", badReference: true, diagnostic: "changed between publication and history"},
		{name: "reference present in source but absent from published Wheel", missingPublishedReference: true, diagnostic: "read published reference target"},
		{name: "reference present in source but modified in published Wheel", changedPublishedReference: true, diagnostic: "differs from exact source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			current := next
			if tc.badMember {
				files := members(currentInventory, revision)
				files[strings.TrimPrefix(schemaPath, "src/")] = append(bytes.Clone(schema), ' ')
				current = fixtureHistoryWheel(t, config, revision, version, files)
			}
			if tc.missingPublishedReference || tc.changedPublishedReference {
				files := maps.Clone(currentMembers)
				member := strings.TrimPrefix(anchorPath, "src/")
				if tc.missingPublishedReference {
					delete(files, member)
				} else {
					files[member] = bytes.Replace(anchor, []byte("object"), []byte("array"), 1)
				}
				current = fixtureHistoryWheel(t, config, revision, version, files)
			}
			if tc.badVersion {
				overlay[schemaPath] = bytes.Replace(schema, []byte(schemaVersion), []byte("SCH.8.00"), 1)
				t.Cleanup(func() { overlay[schemaPath] = schema })
			}
			owner := func(_ context.Context, project, version, sha, name, digest string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
				for _, input := range []wheelPublicationFixture{previous, current} {
					p := input.publication
					if project == "PTSIP" && version == p.Version && sha == p.SourceSHA && name == p.ArtifactName && digest == p.ArtifactSHA256 {
						return input.handoff, input.independent, nil
					}
				}
				return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, errors.New("no producer and independent evidence for those coordinates")
			}
			const origin = "https://pypi.org"
			transportFor := func(input wheelPublicationFixture, downloads *int) http.RoundTripper {
				p := input.publication
				metadata := publicationMetadata(p.Version, p.ArtifactName, "files.pythonhosted.org", input.body)
				return wheelTransport(t, origin, p.Version, metadata, input.body, 200, nil, downloads)
			}
			var previousDownloads, currentDownloads int
			priorTransport, currentTransport := transportFor(previous, &previousDownloads), transportFor(current, &currentDownloads)
			transport := transportFunc(func(r *http.Request) (*http.Response, error) {
				// Route the two requests for each simulated release independently.
				if r.URL.Path == "/pypi/ptsip/"+version+"/json" || strings.HasSuffix(r.URL.Path, "/"+current.publication.ArtifactName) {
					return currentTransport.RoundTrip(r)
				}
				return priorTransport.RoundTrip(r)
			})
			readHistorical := func(_ context.Context, publication specification.Publication, name string) ([]byte, error) {
				if publication != current.publication || name != anchorPath {
					return nil, fmt.Errorf("unknown historical fixture resource %s", name)
				}
				if tc.badReference {
					return bytes.Replace(anchor, []byte("object"), []byte("array"), 1), nil
				}
				return bytes.Clone(anchor), nil
			}
			plan, err := specification.PreparePublishedWheelHistory(ctx, root, previous.publication, current.publication,
				history.Observer(config, "PTSIP", transport, owner), read, readHistorical, nil)
			records := plan.Records()
			if tc.diagnostic != "" {
				if err == nil || !strings.Contains(err.Error(), tc.diagnostic) || len(records) != 0 {
					t.Fatalf("expected %q, got %v, %v", tc.diagnostic, records, err)
				}
			} else if err != nil || len(records) != 1 || records[0].Key != key ||
				records[0].Version != schemaVersion || records[0].Publication != next.publication ||
				records[0].OriginalSHA != wheelDigest(schema) || records[0].ArchivePath != targets[key].ArchivePath {
				t.Fatalf("unexpected planned archive: %v, %v", records, err)
			}
			if previousDownloads != 1 || currentDownloads != 1 {
				t.Fatalf("both publications must be observed: previous=%d current=%d", previousDownloads, currentDownloads)
			}
		})
	}
	if entries, err := os.ReadDir(root); err != nil || len(entries) != 0 {
		t.Fatalf("history dry run wrote files: %v, %v", entries, err)
	}
}
