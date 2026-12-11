package pypi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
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
	filename := "ptsip-"+version+"-py3-none-win_amd64.whl"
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
	publication := specification.Publication{Platform: "pypi", Reference: "PTSIP/"+version, Version: version,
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
		name string
		noOwner bool
		ownerError bool
		change func(*pypi.IndependentlyCheckedWheel)
		changePublication func(*specification.Publication)
		changeMetadata func(*query.Metadata)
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
		{name: "wrong reference", changePublication: func(p *specification.Publication) { p.Reference = "other/"+version }},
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
}
