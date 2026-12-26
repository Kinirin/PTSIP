package releasecontroller

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	ghhistory "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/history"
	pyhistory "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/history"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pyquery "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
	spec "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
)

var legacyBetaWheel = regexp.MustCompile(`^ptsip-(0\.3\.8b[0-9]+)-py3-none-manylinux_[0-9_]+_x86_64\.whl$`)
var legacyPackage = regexp.MustCompile(`^ptsip-(0\.3\.8b[0-9]+)(?:-|\.)`)
var legacyBeta = regexp.MustCompile(`^0\.3\.8b([0-9]+)$`)

type legacyAsset struct {
	Name   string `json:"name"`
	ID     int64  `json:"id"`
	Size   int64  `json:"size"`
	Digest string `json:"digest"`
	State  string `json:"state"`
}
type legacyRelease struct {
	ID        int64         `json:"id"`
	Tag       string        `json:"tag_name"`
	Draft     *bool         `json:"draft"`
	Published *time.Time    `json:"published_at"`
	Assets    []legacyAsset `json:"assets"`
}
type legacyObservation struct {
	publication spec.Publication
	bytes       []byte
}

// Read actual prior GitHub package release independently of PyPI. A Wheel
// from that release is historical input only; no native ZIP is invented.
func observePriorGitHub(root string) (legacyObservation, error) {
	var out legacyObservation
	raw, err := readRuntimeGH(root, 32<<20, "repos/Kinirin/PTSIP/releases?per_page=100&page=1")
	if err != nil {
		return out, err
	}
	if _, err = jsondoc.Decode(raw); err != nil {
		return out, err
	}
	var releases []legacyRelease
	if err = json.Unmarshal(raw, &releases); err != nil {
		return out, err
	}
	if len(releases) == 0 || len(releases) >= 100 {
		return out, fmt.Errorf("complete prior release enumeration unavailable")
	}
	var chosen legacyRelease
	var asset legacyAsset
	version := ""
	// First select the actual latest beta package release; do not silently
	// fall back to an older release if the selected native Wheel is missing.
	for _, rel := range releases {
		if rel.Draft == nil || *rel.Draft || rel.Published == nil || !strings.HasPrefix(rel.Tag, "ptsip-release-") {
			continue
		}
		v := ""
		for _, a := range rel.Assets {
			m := legacyPackage.FindStringSubmatch(a.Name)
			if m == nil {
				continue
			}
			if v != "" && v != m[1] {
				return out, fmt.Errorf("ambiguous prior GitHub package version")
			}
			v = m[1]
		}
		if v == "" {
			continue
		}
		if chosen.Published != nil && rel.Published.Before(*chosen.Published) {
			continue
		}
		if chosen.Published != nil && rel.Published.Equal(*chosen.Published) {
			return out, fmt.Errorf("ambiguous latest prior GitHub release")
		}
		chosen, version = rel, v
	}
	for _, a := range chosen.Assets {
		m := legacyBetaWheel.FindStringSubmatch(a.Name)
		if m == nil || m[1] != version {
			continue
		}
		if asset.ID != 0 {
			return out, fmt.Errorf("ambiguous latest prior GitHub Wheel")
		}
		asset = a
	}
	if chosen.ID == 0 || asset.ID == 0 || asset.State != "uploaded" || asset.Size <= 0 || asset.Size > runtimeMemberLimit || !strings.HasPrefix(asset.Digest, "sha256:") {
		return out, fmt.Errorf("prior actual GitHub Wheel unavailable")
	}
	revision := strings.TrimPrefix(chosen.Tag, "ptsip-release-")
	if !artifactSourcePattern.MatchString(revision) {
		return out, fmt.Errorf("prior GitHub tag revision invalid")
	}
	tagRaw, err := readRuntimeGH(root, 1<<20, "repos/Kinirin/PTSIP/git/ref/tags/"+chosen.Tag)
	if err != nil {
		return out, err
	}
	var tag struct {
		Object struct{ Type, SHA string } `json:"object"`
	}
	if err = json.Unmarshal(tagRaw, &tag); err != nil || tag.Object.Type != "commit" || tag.Object.SHA != revision {
		return out, fmt.Errorf("prior source tag mismatch")
	}
	b, err := readRuntimeGH(root, runtimeMemberLimit, "repos/Kinirin/PTSIP/releases/assets/"+strconv.FormatInt(asset.ID, 10), "-H", "Accept: application/octet-stream")
	if err != nil || int64(len(b)) != asset.Size || "sha256:"+Digest(b) != asset.Digest {
		return out, fmt.Errorf("prior published GitHub Wheel bytes mismatch")
	}
	out = legacyObservation{spec.Publication{Platform: "github", Reference: chosen.Tag, Version: version, SourceSHA: revision, ArtifactName: asset.Name, ArtifactSHA256: Digest(b)}, b}
	return out, nil
}

// Select the newest actually available 0.3.8 prerelease on the PyPI project,
// not the GitHub release's version. The existing query owner checks actual
// file bytes, exact size and provider digest via its production read route.
func observePriorPyPI(ctx context.Context, root string) (legacyObservation, error) {
	var out legacyObservation
	cfg, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		return out, err
	}
	if cfg.QueryInput().APIBaseURL != "https://pypi.org" {
		return out, fmt.Errorf("production PyPI query required")
	}
	client := http.Client{Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://pypi.org/pypi/ptsip/json", nil)
	if err != nil {
		return out, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("prior PyPI inventory unavailable")
	}
	const limit = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit {
		return out, fmt.Errorf("invalid prior PyPI inventory")
	}
	if _, err = jsondoc.Decode(raw); err != nil {
		return out, err
	}
	var inventory struct {
		Info     struct{ Name string }
		Releases map[string][]pyquery.DistributionFile
	}
	if err = json.Unmarshal(raw, &inventory); err != nil || !strings.EqualFold(inventory.Info.Name, "ptsip") || inventory.Releases == nil {
		return out, fmt.Errorf("invalid PyPI project inventory")
	}
	latest := -1
	version := ""
	for v, files := range inventory.Releases {
		m := legacyBeta.FindStringSubmatch(v)
		if m == nil || len(files) == 0 {
			continue
		}
		n, e := strconv.Atoi(m[1])
		if e != nil {
			return out, e
		}
		if n > latest {
			latest, version = n, v
		}
	}
	var chosen *pyquery.DistributionFile
	for i := range inventory.Releases[version] {
		f := &inventory.Releases[version][i]
		if legacyBetaWheel.MatchString(f.Name) && strings.HasPrefix(f.Name, "ptsip-"+version+"-") && f.PackageType == "bdist_wheel" && f.Yanked != nil && !*f.Yanked {
			if chosen != nil {
				return out, fmt.Errorf("ambiguous prior PyPI artifact")
			}
			chosen = f
		}
	}
	if version == "" || chosen == nil || chosen.Digests.SHA256 == nil {
		return out, fmt.Errorf("newest prior actual PyPI Wheel unavailable")
	}
	q, err := pyquery.New(cfg.QueryInput(), nil)
	if err != nil {
		return out, err
	}
	b, err := q.ObserveWheel(ctx, "ptsip", version, chosen.Name)
	if err != nil {
		return out, err
	}
	if int64(len(b)) != chosen.Size || Digest(b) != *chosen.Digests.SHA256 {
		return out, fmt.Errorf("prior exact PyPI bytes mismatch")
	}
	// The published Wheel composition carries the exact source coordinate.
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return out, err
	}
	revision := ""
	for _, f := range z.File {
		if f.Name != "ptsip/package-composition.json" {
			continue
		}
		if revision != "" || !f.Mode().IsRegular() || f.UncompressedSize64 > source.MaxBytes {
			return out, fmt.Errorf("ambiguous prior source composition")
		}
		rd, e := f.Open()
		if e != nil {
			return out, e
		}
		c, e := io.ReadAll(io.LimitReader(rd, source.MaxBytes+1))
		rd.Close()
		if e != nil || len(c) > source.MaxBytes {
			return out, fmt.Errorf("prior composition unavailable")
		}
		v, e := jsondoc.Decode(c)
		if e != nil {
			return out, e
		}
		revision = source.String(source.Object(v)["source_sha"])
	}
	if !artifactSourcePattern.MatchString(revision) {
		return out, fmt.Errorf("prior exact source unavailable")
	}
	return legacyObservation{spec.Publication{Platform: "pypi", Reference: "ptsip/" + version, Version: version, SourceSHA: revision, ArtifactName: chosen.Name, ArtifactSHA256: Digest(b)}, b}, nil
}

// The immutable Git tree controls complete inventory and blob identities.
// Git blob reads never substitute working-tree bytes or accept path arguments.
type exactHistorySource struct {
	root  string
	trees map[string]map[string]string
	cache map[string][]byte
}

func (s *exactHistorySource) list(ctx context.Context, rev string) ([]string, error) {
	if !artifactSourcePattern.MatchString(rev) {
		return nil, fmt.Errorf("exact source revision required")
	}
	if s.trees[rev] == nil {
		cmd := exec.CommandContext(ctx, "git", "-C", s.root, "rev-parse", "--verify", rev+"^{commit}")
		out, err := cmd.Output()
		if err != nil || strings.TrimSpace(string(out)) != rev {
			return nil, fmt.Errorf("exact historical Git commit unavailable")
		}
		cmd = exec.CommandContext(ctx, "git", "-C", s.root, "ls-tree", "-r", "-z", "--full-tree", rev)
		out, err = cmd.Output()
		if err != nil || len(out) > 16<<20 {
			return nil, fmt.Errorf("prior Git inventory unavailable")
		}
		tree := map[string]string{}
		for _, line := range bytes.Split(out, []byte{0}) {
			if len(line) == 0 {
				continue
			}
			metadata, p, ok := bytes.Cut(line, []byte{'\t'})
			fields := strings.Fields(string(metadata))
			if !ok || len(fields) != 3 || fields[1] != "blob" || !artifactSourcePattern.MatchString(fields[2]) || tree[string(p)] != "" {
				return nil, fmt.Errorf("invalid or incomplete Git tree entry")
			}
			tree[string(p)] = fields[2]
		}
		if len(tree) == 0 {
			return nil, fmt.Errorf("empty exact Git tree")
		}
		s.trees[rev] = tree
	}
	names := make([]string, 0, len(s.trees[rev]))
	for n := range s.trees[rev] {
		names = append(names, n)
	}
	slices.Sort(names)
	return names, nil
}
func (s *exactHistorySource) read(ctx context.Context, rev, name string) ([]byte, error) {
	if s.trees[rev] == nil {
		if _, e := s.list(ctx, rev); e != nil {
			return nil, e
		}
	}
	id := s.trees[rev][name]
	if id == "" {
		return nil, fmt.Errorf("exact source file unavailable: %s", name)
	}
	if b, ok := s.cache[id]; ok {
		return bytes.Clone(b), nil
	}
	cmd := exec.CommandContext(ctx, "git", "-C", s.root, "cat-file", "blob", id)
	b, e := cmd.Output()
	if e != nil || len(b) > source.MaxBytes {
		return nil, fmt.Errorf("exact source blob unavailable: %s", name)
	}
	hash := sha1.New()
	fmt.Fprintf(hash, "blob %d\x00", len(b))
	hash.Write(b)
	if fmt.Sprintf("%x", hash.Sum(nil)) != id {
		return nil, fmt.Errorf("exact Git blob digest mismatch")
	}
	s.cache[id] = bytes.Clone(b)
	return b, nil
}

type legacyHistoryPreparation struct {
	prior  legacyObservation
	report spec.HistoricalComparisonReport
}

func (p legacyHistoryPreparation) observePrior(_ context.Context, platform, reference, version, sha, filename, digest string) ([]byte, error) {
	expected := spec.Publication{Platform: platform, Reference: reference, Version: version, SourceSHA: sha, ArtifactName: filename, ArtifactSHA256: digest}
	if p.prior.publication != expected {
		return nil, fmt.Errorf("historical observation binding differs")
	}
	return p.prior.bytes, nil
}
func newExactHistorySource(root string) *exactHistorySource {
	return &exactHistorySource{root: root, trees: map[string]map[string]string{}, cache: map[string][]byte{}}
}
func prepareIndependentLegacyHistory(root, service, revision, version, filename, digest string, current []byte) (legacyHistoryPreparation, error) {
	var out legacyHistoryPreparation
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var err error
	var platform, reference string
	switch service {
	case boundary.ServiceGitHub:
		platform = "github"
		reference = "ptsip-release-" + revision
		out.prior, err = observePriorGitHub(root)
	case boundary.ServicePyPI:
		platform = "pypi"
		reference = "ptsip/" + version
		out.prior, err = observePriorPyPI(ctx, root)
	default:
		return out, fmt.Errorf("independent legacy History service not registered")
	}
	if err != nil {
		return out, err
	}
	view := newExactHistorySource(root)
	candidate := spec.Publication{Platform: platform, Reference: reference, Version: version, SourceSHA: revision, ArtifactName: filename, ArtifactSHA256: digest}
	out.report, err = spec.Assess038HistoricalComparisons(ctx, root, out.prior.publication, candidate, out.observePrior, current, view.read, view.list)
	return out, err
}

// Complete only the already prepared History after separately observing the
// actual published bytes through the registered platform observer. No Git
// mutation is performed; immutable generated files are carried as evidence.
func (p legacyHistoryPreparation) complete(root, output string, sel IndependentSelection) ([]spec.HistoryRecord, error) {
	if !p.report.HistoryReady || !p.report.ComparisonReady {
		return nil, fmt.Errorf("History preflight unresolved")
	}
	c := p.report.Candidate
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var observe func(context.Context, string, string, string, string, string, string) ([]byte, error)
	switch sel.Service {
	case boundary.ServiceGitHub:
		cfg, err := github.LoadConfig(root, github.ConfigPath)
		if err != nil {
			return nil, err
		}
		query, _, err := operationalTransports(sel.Service)
		if err != nil {
			return nil, err
		}
		observer := ghhistory.Observer(root, cfg, query, func(_ context.Context, pub ghhistory.Publication) (github.NativePackageHandoff, github.VerifiedReleasePackage, error) {
			return GitHubHistoryProducer(root, pub.SourceSHA, pub.Version, pub.ArtifactName, pub.ArtifactSHA256, sel)
		}, func(_ context.Context, id int64) ([]byte, error) {
			return readRuntimeGH(root, runtimeMemberLimit, "repos/Kinirin/PTSIP/releases/assets/"+strconv.FormatInt(id, 10), "-H", "Accept: application/octet-stream")
		})
		observe = func(ctx context.Context, platform, reference, version, sha, name, digest string) ([]byte, error) {
			return observer(ctx, ghhistory.Publication{Platform: platform, Reference: reference, Version: version, SourceSHA: sha, ArtifactName: name, ArtifactSHA256: digest})
		}
	case boundary.ServicePyPI:
		cfg, err := pypi.LoadConfig(root, pypi.ConfigPath)
		if err != nil {
			return nil, err
		}
		observe = pyhistory.Observer(cfg, "ptsip", nil, func(_ context.Context, project, version, sha, name, digest string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
			return PyPIHistoryProducer(root, sha, version, name, digest, sel)
		})
	default:
		return nil, fmt.Errorf("unregistered publication observer")
	}
	view := newExactHistorySource(root)
	plan, report, err := spec.Prepare038PublishedHistory(ctx, root, p.prior.publication, c, p.observePrior, observe, view.read, view.list)
	if err != nil {
		return nil, err
	}
	reportPath, err := SafePath(root, output+"/history-"+c.Platform+"/actual-comparison.json")
	if err != nil {
		return nil, err
	}
	if err = WriteJSON(reportPath, report); err != nil {
		return nil, err
	}
	if err = plan.Materialize(ctx); err != nil {
		return nil, err
	}
	records := plan.Records()
	for _, rec := range records {
		for _, name := range []string{rec.ArchivePath, rec.EvidencePath} {
			src, err := SafePath(root, name)
			if err != nil {
				return records, err
			}
			raw, err := os.ReadFile(src)
			if err != nil {
				return records, err
			}
			dst, err := SafePath(root, output+"/history-"+c.Platform+"/"+name)
			if err != nil {
				return records, err
			}
			if err = os.MkdirAll(filepath.Dir(dst), 0755); err != nil {
				return records, err
			}
			if err = os.WriteFile(dst, raw, 0644); err != nil {
				return records, err
			}
		}
	}
	return records, nil
}

// AssessIndependentHistoryPreparation is a nonpublishing diagnostic using the
// existing authentic registered producer/installation materializer, not an
// arbitrary local artifact or caller's assertion of verification.
func AssessIndependentHistoryPreparation(root, revision, version string, sel IndependentSelection) (spec.HistoricalComparisonReport, error) {
	var empty spec.HistoricalComparisonReport
	m, raw, err := IndependentHistoryProducer(root, revision, version, sel)
	if err != nil {
		return empty, err
	}
	if m.PublicationAuthorized || m.Evidence.Artifact == nil {
		return empty, fmt.Errorf("exact nonpublishing candidate evidence missing")
	}
	a := m.Evidence.Artifact
	p, err := prepareIndependentLegacyHistory(root, sel.Service, revision, version, a.FileName, a.SHA256, raw)
	return p.report, err
}
