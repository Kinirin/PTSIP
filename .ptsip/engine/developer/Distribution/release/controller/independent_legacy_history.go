package releasecontroller

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	ghhistory "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/history"
	ghquery "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
	pyhistory "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/history"
	"io"
	"net/http"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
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
func observePriorGitHub(readGH func(int64, ...string) ([]byte, error)) (legacyObservation, error) {
	var out legacyObservation
	raw, err := readGH(32<<20, "repos/Kinirin/PTSIP/releases?per_page=100&page=1")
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
	tagRaw, err := readGH(1<<20, "repos/Kinirin/PTSIP/git/ref/tags/"+chosen.Tag)
	if err != nil {
		return out, err
	}
	var tag struct {
		Object struct{ Type, SHA string } `json:"object"`
	}
	if err = json.Unmarshal(tagRaw, &tag); err != nil || tag.Object.Type != "commit" || tag.Object.SHA != revision {
		return out, fmt.Errorf("prior source tag mismatch")
	}
	b, err := readGH(runtimeMemberLimit, "repos/Kinirin/PTSIP/releases/assets/"+strconv.FormatInt(asset.ID, 10), "-H", "Accept: application/octet-stream")
	if err != nil || int64(len(b)) != asset.Size || "sha256:"+Digest(b) != asset.Digest {
		return out, fmt.Errorf("prior published GitHub Wheel bytes mismatch")
	}
	out = legacyObservation{spec.Publication{Platform: "github", Reference: chosen.Tag, Version: version, SourceSHA: revision, ArtifactName: asset.Name, ArtifactSHA256: Digest(b)}, b}
	return out, nil
}

// Select the newest actually available 0.3.8 prerelease on the PyPI project,
// not the GitHub release's version. The existing query owner checks actual
// file bytes, exact size and provider digest via its production read route.
func observePriorPyPI(ctx context.Context, root string, transport http.RoundTripper) (legacyObservation, error) {
	var out legacyObservation
	cfg, err := pypi.LoadConfig(root, pypi.ConfigPath)
	if err != nil {
		return out, err
	}
	if cfg.QueryInput().APIBaseURL != "https://pypi.org" {
		return out, fmt.Errorf("production PyPI query required")
	}
	client := http.Client{Transport: transport, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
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
	q, err := pyquery.New(cfg.QueryInput(), transport)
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
	return prepareIndependentLegacyHistoryWithReads(root, service, revision, version, filename, digest, current, actualManualHistoryReads(root))
}
func prepareIndependentLegacyHistoryWithReads(root, service, revision, version, filename, digest string, current []byte, reads manualHistoryReads) (legacyHistoryPreparation, error) {
	var out legacyHistoryPreparation
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	var err error
	var platform, reference string
	switch service {
	case boundary.ServiceGitHub:
		platform = "github"
		reference = "ptsip-release-" + revision
		out.prior, err = observePriorGitHub(reads.githubRaw)
	case boundary.ServicePyPI:
		platform = "pypi"
		reference = "ptsip/" + version
		out.prior, err = observePriorPyPI(ctx, root, reads.pypiTransport)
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
		observer := ghhistory.Observer(root, cfg, historyGitHubReadTransport{root}, func(_ context.Context, pub ghhistory.Publication) (github.NativePackageHandoff, github.VerifiedReleasePackage, error) {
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

// manualHistoryReads contains only provider reads, never an acceptance,
// publication, or History-plan callback. Production entrypoints construct
// it internally with fixed authenticated/read-only provider routes. Tests
// can replace only transport data in the same package-private execution path.
type manualHistoryReads struct {
	api                            ReleaseAPI
	jobLog, archive                func(int64) ([]byte, error)
	githubRaw                      func(int64, ...string) ([]byte, error)
	githubTransport, pypiTransport http.RoundTripper
}

func actualManualHistoryReads(root string) manualHistoryReads {
	return manualHistoryReads{
		api: GitHubReleaseAPI,
		jobLog: func(id int64) ([]byte, error) {
			return readRuntimeGH(root, 32<<20, "--allow-escape-sequences", fmt.Sprintf("%s/jobs/%d/logs", provenanceRepo, id))
		},
		archive: func(id int64) ([]byte, error) {
			return readRuntimeGH(root, runtimeArchiveLimit, fmt.Sprintf("%s/artifacts/%d/zip", provenanceRepo, id))
		},
		githubRaw:       func(limit int64, args ...string) ([]byte, error) { return readRuntimeGH(root, limit, args...) },
		githubTransport: historyGitHubReadTransport{root},
	}
}

// historyGitHubReadTransport uses the existing authenticated gh read route
// rather than constructing an upload credential or any mutation transport.
// The query client supplies only exact GitHub API GET endpoints.
type historyGitHubReadTransport struct{ root string }

func (t historyGitHubReadTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodGet || req.URL.Scheme != "https" || req.URL.Host != "api.github.com" ||
		req.URL.User != nil || !strings.HasPrefix(req.URL.Path, "/repos/Kinirin/PTSIP/") || req.Body != nil {
		return nil, fmt.Errorf("History GitHub transport is read-only")
	}
	raw, err := readRuntimeGH(t.root, 32<<20, "--include", strings.TrimPrefix(req.URL.RequestURI(), "/"))
	if err != nil {
		return nil, err
	}
	return decodeHistoryGitHubReadResponse(req, raw)
}
func decodeHistoryGitHubReadResponse(req *http.Request, raw []byte) (*http.Response, error) {
	header, body, ok := bytes.Cut(raw, []byte("\r\n\r\n"))
	if !ok {
		header, body, ok = bytes.Cut(raw, []byte("\n\n"))
	}
	if !ok {
		return nil, fmt.Errorf("GitHub read response headers missing")
	}
	rd := textproto.NewReader(bufio.NewReader(bytes.NewReader(append(bytes.Clone(header), '\n', '\n'))))
	status, err := rd.ReadLine()
	if err != nil || !strings.HasPrefix(status, "HTTP/") {
		return nil, fmt.Errorf("invalid GitHub read status")
	}
	fields := strings.Fields(status)
	if len(fields) < 2 {
		return nil, fmt.Errorf("invalid GitHub read status")
	}
	code, err := strconv.Atoi(fields[1])
	if err != nil || code != http.StatusOK {
		return nil, fmt.Errorf("GitHub read result is not successful")
	}
	h, err := rd.ReadMIMEHeader()
	if err != nil {
		return nil, fmt.Errorf("invalid GitHub read headers")
	}
	return &http.Response{StatusCode: code, Status: status, Header: http.Header(h), Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}

// ManualHistoryHandoff is the nonpublishing, exact prepublication evidence
// returned to the Owner. Its serialized form is a selector, NOT authority.
// Postpublication observation independently checks every producer and actual
// service asset and re-observes the preserved previous selector, never latest.
type ManualHistoryHandoff struct {
	Service               string                                  `json:"service"`
	Source                string                                  `json:"source_sha"`
	Version               string                                  `json:"version"`
	Coordinates           []boundary.TargetVerificationCoordinate `json:"coordinates"`
	Artifacts             []boundary.ArtifactIdentity             `json:"artifacts"`
	Producers             map[string][]ProducingArtifact          `json:"producers"`
	Previous              spec.HistoricalComparisonReport         `json:"prepublication_history"`
	ObservedAssets        []boundary.ArtifactIdentity             `json:"prepublication_matching_assets"`
	ObservedAt            time.Time                               `json:"observed_at"`
	Review                *boundary.AdmissionDecision             `json:"manual_prepublication_review,omitempty"`
	PublicationAuthorized bool                                    `json:"publication_authorized"`
}

type ManualHistoryObservation struct {
	Status           string                          `json:"status"`
	Service          string                          `json:"service"`
	Source           string                          `json:"source_sha"`
	Artifacts        []boundary.ArtifactIdentity     `json:"independently_observed_exact_artifacts"`
	PlatformMetadata []boundary.ArtifactIdentity     `json:"observed_platform_metadata,omitempty"`
	History          spec.HistoricalComparisonReport `json:"history"`
	Records          []spec.HistoryRecord            `json:"candidate_history_records"`
	// Platform observations do not establish personal execution or approval.
	OwnerPersonalExecution string `json:"owner_personal_execution"`
	HistoryPersisted       bool   `json:"history_persisted"`
	PublicationAuthorized  bool   `json:"publication_authorized"`
}

// ValidateManualHistoryHandoff checks structural exact bindings, not the
// authenticity or time of a caller-provided prepublication record.
func ValidateManualHistoryHandoff(h ManualHistoryHandoff) error {
	if h.Review != nil && (h.Review.PublicationAuthorized || h.Review.DeclarationGrantsAuthority || h.Review.Status != boundary.AdmissionStatusBlocked || h.Review.ReviewRoute != "OWNER_DIRECT_MANUAL_INDEPENDENT_REVIEW") {
		return fmt.Errorf("manual handoff claims publication authority")
	}
	if h.PublicationAuthorized || h.Version != "0.3.8" || !artifactSourcePattern.MatchString(h.Source) ||
		(h.Service != boundary.ServiceGitHub && h.Service != boundary.ServicePyPI) ||
		len(h.Artifacts) != len(approvedReleaseTargets) || len(h.Coordinates) != len(approvedReleaseTargets) ||
		len(h.Producers) != len(approvedReleaseTargets) || h.ObservedAt.IsZero() || h.ObservedAt.After(time.Now().UTC()) ||
		len(h.ObservedAssets) > len(approvedReleaseTargets) ||
		!h.Previous.ComparisonReady || !h.Previous.HistoryReady || h.Previous.PublicationAuthorized {
		return fmt.Errorf("incomplete or authorizing manual History handoff")
	}
	platform, ref := "github", "ptsip-release-"+h.Source
	if h.Service == boundary.ServicePyPI {
		platform, ref = "pypi", "ptsip/"+h.Version
	}
	prior, current := h.Previous.Previous, h.Previous.Candidate
	if prior.Platform != platform || current.Platform != platform || current.Reference != ref ||
		current.SourceSHA != h.Source || current.Version != h.Version || prior.SourceSHA == h.Source ||
		!artifactSourcePattern.MatchString(prior.SourceSHA) || !legacyBeta.MatchString(prior.Version) ||
		!legacyBetaWheel.MatchString(prior.ArtifactName) || !strings.HasPrefix(prior.ArtifactName, "ptsip-"+prior.Version+"-") ||
		!regexp.MustCompile("^[0-9a-f]{64}$").MatchString(prior.ArtifactSHA256) || (platform == "github" && prior.Reference != "ptsip-release-"+prior.SourceSHA) ||
		(platform == "pypi" && prior.Reference != "ptsip/"+prior.Version) {
		return fmt.Errorf("stale or invalid preserved previous/current selector")
	}
	seen := map[string]bool{}
	for _, a := range h.Artifacts {
		if a.Service != h.Service || a.SourceSHA != h.Source || a.Version != h.Version ||
			a.Stage != "VERIFIED" || a.SizeBytes <= 0 || a.SizeBytes > runtimeMemberLimit ||
			!regexp.MustCompile("^[0-9a-f]{64}$").MatchString(a.SHA256) || seen[a.Platform] ||
			!slices.Contains(approvedReleaseTargets, a.Platform) || len(h.Producers[a.Platform]) == 0 {
			return fmt.Errorf("invalid or duplicate exact artifact handoff")
		}
		seen[a.Platform] = true
		name := "ptsip-0.3.8-" + a.Platform + ".zip"
		arch := strings.TrimPrefix(strings.TrimPrefix(a.Platform, "windows-"), "linux-")
		if h.Service == boundary.ServicePyPI {
			tags := map[string]string{"windows-amd64": "win_amd64", "linux-amd64": "manylinux_2_34_x86_64", "linux-arm64": "manylinux_2_34_aarch64"}
			name = "ptsip-0.3.8-py3-none-" + tags[a.Platform] + ".whl"
		}
		if a.FileName != name || a.Architecture != arch {
			return fmt.Errorf("manual artifact target identity differs")
		}
		if a.Platform == "linux-amd64" && (current.ArtifactName != a.FileName || current.ArtifactSHA256 != a.SHA256) {
			return fmt.Errorf("preserved History candidate differs from authenticated service artifact")
		}
	}
	if err := CompareManualAssetSet(h.Artifacts, h.ObservedAssets, false); err != nil {
		return err
	}
	first := h.Coordinates[0]
	return validateCoverageCoordinates(h.Coordinates, first.Platform, first.WorkflowRunID, first.WorkflowRunAttempt)
}

func manualHistorySource(root, revision, version, service string, coords []boundary.TargetVerificationCoordinate, reads manualHistoryReads) (map[string]IndependentMaterialization, map[string][]byte, error) {
	if !artifactSourcePattern.MatchString(revision) || len(coords) != len(approvedReleaseTargets) {
		return nil, nil, fmt.Errorf("exact source and all three coordinates required")
	}
	for _, c := range boundary.EvaluateManualPublicationReview(root, nil).Conditions {
		if c.Condition == boundary.ConditionPlanContractAligned && c.Status != boundary.ConditionSatisfied {
			return nil, nil, fmt.Errorf("MAN-038 plan/contract alignment not verified: %s", c.Detail)
		}
	}
	first := coords[0]
	if err := CheckServiceCoverageSelection(root, service, version, first.Platform, first.WorkflowRunID, first.WorkflowRunAttempt, coords); err != nil {
		return nil, nil, err
	}
	// This is not final merge authority; only the actually integrated clean source
	// may be used for release evidence, not the implementation candidate branch.
	head, err := Run(root, "git", "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != revision {
		return nil, nil, fmt.Errorf("exact current checkout required")
	}
	status, err := Run(root, "git", "status", "--porcelain", "--untracked-files=no")
	if err != nil || len(bytes.TrimSpace(status)) != 0 {
		return nil, nil, fmt.Errorf("clean tracked checkout required")
	}
	var main struct{ Object struct{ SHA string } }
	if err := reads.api("GET", "repos/Kinirin/PTSIP/git/ref/heads/main", nil, &main); err != nil || main.Object.SHA != revision {
		return nil, nil, fmt.Errorf("exact current integrated main required")
	}
	results := map[string]IndependentMaterialization{}
	raw := map[string][]byte{}
	for _, c := range coords {
		m, b, e := ObserveIndependentCandidate(root, revision, version, IndependentSelection{Service: service, Platform: c.Platform, RunID: c.WorkflowRunID, Attempt: c.WorkflowRunAttempt}, reads.api, reads.jobLog, reads.archive)
		if e != nil {
			return nil, nil, e
		}
		if m.PublicationAuthorized || m.Evidence.Artifact == nil || m.Evidence.Artifact.Platform != c.Platform ||
			int64(len(b)) != m.Evidence.Artifact.SizeBytes || Digest(b) != m.Evidence.Artifact.SHA256 {
			return nil, nil, fmt.Errorf("exact independent evidence unavailable")
		}
		results[c.Platform], raw[c.Platform] = m, b
	}
	return results, raw, nil
}

// compareManualAssetSet rejects extra, duplicate, mismatched or incomplete
// observations independently of candidate construction.
func CompareManualAssetSet(expected []boundary.ArtifactIdentity, observed []boundary.ArtifactIdentity, complete bool) error {
	byName := map[string]boundary.ArtifactIdentity{}
	for _, a := range expected {
		if a.FileName == "" || a.SizeBytes <= 0 || byName[a.FileName].FileName != "" {
			return fmt.Errorf("invalid expected asset set")
		}
		byName[a.FileName] = a
	}
	seen := map[string]bool{}
	for _, a := range observed {
		e, ok := byName[a.FileName]
		if !ok || seen[a.FileName] || e.SizeBytes != a.SizeBytes || e.SHA256 != a.SHA256 {
			return fmt.Errorf("unexpected, duplicate or conflicting observed asset")
		}
		seen[a.FileName] = true
	}
	if complete && len(seen) != len(expected) {
		return fmt.Errorf("partial publication set")
	}
	return nil
}

func manualObservedSet(ctx context.Context, root string, h ManualHistoryHandoff, complete bool, reads manualHistoryReads) ([]boundary.ArtifactIdentity, error) {
	var observed []boundary.ArtifactIdentity
	switch h.Service {
	case boundary.ServiceGitHub:
		cfg, err := github.LoadConfig(root, github.ConfigPath)
		if err != nil {
			return observed, err
		}
		q, err := ghquery.New(cfg.QueryInput(), reads.githubTransport)
		if err != nil {
			return observed, err
		}
		var carriers []github.CarrierIdentity
		var current *ghquery.Release
		tag := "ptsip-release-" + h.Source
		seen := map[int64]bool{}
		for page := 1; page <= 100; page++ {
			rows, more, e := q.Releases(ctx, page)
			if e != nil {
				return observed, e
			}
			for _, row := range rows {
				if seen[row.ID] {
					return observed, fmt.Errorf("duplicate release identity")
				}
				seen[row.ID] = true
				item := github.CarrierIdentity{ID: row.ID, Tag: row.Tag, Title: row.Name}
				if row.Tag == tag {
					copy := row
					current = &copy
				}
				if strings.HasPrefix(row.Tag, "ptsip-release-") {
					for ap := 1; ap <= 100; ap++ {
						assets, e := q.ReleaseAssets(ctx, row.ID, ap)
						if e != nil {
							return observed, e
						}
						for _, a := range assets.Assets {
							item.AssetNames = append(item.AssetNames, a.Name)
							if row.Tag == tag {
								if a.Digest == nil || a.State != "uploaded" {
									return observed, fmt.Errorf("unverified GitHub asset")
								}
								if !complete {
									if a.Size <= 0 || a.Size > runtimeMemberLimit {
										return observed, fmt.Errorf("prepublication GitHub asset size invalid")
									}
									b, e := reads.githubRaw(runtimeMemberLimit, "repos/Kinirin/PTSIP/releases/assets/"+strconv.FormatInt(a.ID, 10), "-H", "Accept: application/octet-stream")
									if e != nil || int64(len(b)) != a.Size || "sha256:"+Digest(b) != *a.Digest {
										return observed, fmt.Errorf("prepublication asset byte identity differs")
									}
								}
								observed = append(observed, boundary.ArtifactIdentity{FileName: a.Name, SizeBytes: a.Size, SHA256: strings.TrimPrefix(*a.Digest, "sha256:")})
							}
						}
						if !assets.HasNext {
							break
						}
						if ap == 100 {
							return observed, fmt.Errorf("asset inventory incomplete")
						}
					}
				}
				carriers = append(carriers, item)
			}
			if !more {
				break
			}
			if page == 100 {
				return observed, fmt.Errorf("release inventory incomplete")
			}
		}
		if err := github.CheckPackageCarrierIdentity(carriers, tag, h.Version, "PTSIP_Package "+h.Version); err != nil {
			return observed, err
		}
		if current != nil {
			t, e := q.TagReference(ctx, tag)
			if e != nil || t.Object.Type != "commit" || t.Object.SHA != h.Source {
				return observed, fmt.Errorf("current source tag mismatch")
			}
			if current.Draft == nil || (complete && (*current.Draft || current.PublishedAt == nil || current.Prerelease == nil || *current.Prerelease)) {
				return observed, fmt.Errorf("actual stable GitHub publication not observed")
			}
		} else if complete {
			return observed, fmt.Errorf("actual GitHub release not observed")
		}
	case boundary.ServicePyPI:
		cfg, err := pypi.LoadConfig(root, pypi.ConfigPath)
		if err != nil {
			return observed, err
		}
		if cfg.QueryInput().APIBaseURL != "https://pypi.org" {
			return observed, fmt.Errorf("production PyPI query required")
		}
		q, err := pyquery.New(cfg.QueryInput(), reads.pypiTransport)
		if err != nil {
			return observed, err
		}
		rel, e := q.Release(ctx, "ptsip", h.Version)
		if e != nil {
			var absent pyquery.LookupFailure
			if !complete && errors.As(e, &absent) && absent.HTTPStatus == http.StatusNotFound {
				return observed, nil
			}
			return observed, e
		}
		for _, f := range rel.Files {
			if f.PackageType != "bdist_wheel" || f.Digests.SHA256 == nil || f.Yanked == nil || *f.Yanked {
				return observed, fmt.Errorf("non-Wheel or unverified PyPI file")
			}
			if !complete {
				if f.Size <= 0 || f.Size > runtimeMemberLimit {
					return observed, fmt.Errorf("prepublication Wheel size invalid")
				}
				b, e := q.ObserveWheel(ctx, "ptsip", h.Version, f.Name)
				if e != nil || int64(len(b)) != f.Size || Digest(b) != *f.Digests.SHA256 {
					return observed, fmt.Errorf("prepublication Wheel byte identity differs")
				}
			}
			observed = append(observed, boundary.ArtifactIdentity{FileName: f.Name, SizeBytes: f.Size, SHA256: *f.Digests.SHA256})
		}
	default:
		return observed, fmt.Errorf("unregistered service")
	}
	if err := CompareManualAssetSet(h.Artifacts, observed, complete); err != nil {
		return observed, err
	}
	return observed, nil
}

// exactManualPrior re-observes the preserved prior coordinate, never a
// newly selected latest release. The original comparison is reproduced below.
func exactManualPrior(ctx context.Context, root string, prior spec.Publication, reads manualHistoryReads) ([]byte, error) {
	switch prior.Platform {
	case "github":
		cfg, e := github.LoadConfig(root, github.ConfigPath)
		if e != nil {
			return nil, e
		}
		q, e := ghquery.New(cfg.QueryInput(), reads.githubTransport)
		if e != nil {
			return nil, e
		}
		rel, e := q.ReleaseByTag(ctx, prior.Reference)
		if e != nil || rel.Draft == nil || *rel.Draft || rel.PublishedAt == nil {
			return nil, fmt.Errorf("preserved previous GitHub release unavailable")
		}
		tag, e := q.TagReference(ctx, prior.Reference)
		if e != nil || tag.Object.Type != "commit" || tag.Object.SHA != prior.SourceSHA {
			return nil, fmt.Errorf("previous source tag mismatch")
		}
		var found ghquery.Asset
		for page := 1; page <= 100; page++ {
			rows, e := q.ReleaseAssets(ctx, rel.ID, page)
			if e != nil {
				return nil, e
			}
			for _, a := range rows.Assets {
				if a.Name == prior.ArtifactName {
					if found.ID != 0 {
						return nil, fmt.Errorf("ambiguous previous asset")
					}
					found = a
				}
			}
			if !rows.HasNext {
				break
			}
			if page == 100 {
				return nil, fmt.Errorf("previous assets incomplete")
			}
		}
		if found.ID <= 0 || found.State != "uploaded" || found.Digest == nil || *found.Digest != "sha256:"+prior.ArtifactSHA256 || found.Size <= 0 || found.Size > runtimeMemberLimit {
			return nil, fmt.Errorf("previous asset identity differs")
		}
		b, e := reads.githubRaw(runtimeMemberLimit, "repos/Kinirin/PTSIP/releases/assets/"+strconv.FormatInt(found.ID, 10), "-H", "Accept: application/octet-stream")
		if e != nil || int64(len(b)) != found.Size || Digest(b) != prior.ArtifactSHA256 {
			return nil, fmt.Errorf("previous asset bytes differ")
		}
		return b, nil
	case "pypi":
		cfg, e := pypi.LoadConfig(root, pypi.ConfigPath)
		if e != nil {
			return nil, e
		}
		q, e := pyquery.New(cfg.QueryInput(), reads.pypiTransport)
		if e != nil {
			return nil, e
		}
		b, e := q.ObserveWheel(ctx, "ptsip", prior.Version, prior.ArtifactName)
		if e != nil || Digest(b) != prior.ArtifactSHA256 {
			return nil, fmt.Errorf("preserved previous PyPI Wheel differs")
		}
		return b, nil
	}
	return nil, fmt.Errorf("previous platform unregistered")
}

func PrepareManualHistoryHandoff(root, revision, version, service string, coords []boundary.TargetVerificationCoordinate) (ManualHistoryHandoff, error) {
	return prepareManualHistoryHandoff(root, revision, version, service, coords, actualManualHistoryReads(root))
}
func prepareManualHistoryHandoff(root, revision, version, service string, coords []boundary.TargetVerificationCoordinate, reads manualHistoryReads) (ManualHistoryHandoff, error) {
	h := ManualHistoryHandoff{Service: service, Source: revision, Version: version, Coordinates: coords, Producers: map[string][]ProducingArtifact{}}
	results, raw, err := manualHistorySource(root, revision, version, service, coords, reads)
	if err != nil {
		return h, err
	}
	for _, target := range approvedReleaseTargets {
		m := results[target]
		h.Artifacts = append(h.Artifacts, *m.Evidence.Artifact)
		h.Producers[target] = m.Producers
	}
	a := results["linux-amd64"].Evidence.Artifact
	prep, err := prepareIndependentLegacyHistoryWithReads(root, service, revision, version, a.FileName, a.SHA256, raw["linux-amd64"], reads)
	if err != nil {
		return h, err
	}
	h.Previous = prep.report
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	h.ObservedAssets, err = manualObservedSet(ctx, root, h, false, reads)
	if err != nil {
		return h, err
	}
	h.ObservedAt = time.Now().UTC()
	if err := ValidateManualHistoryHandoff(h); err != nil {
		return h, err
	}
	// Record only facts independently established by this nonpublishing
	// preparation. The final human review and current approval/personal
	// execution remain unresolved and do not turn this into an executable grant.
	review := boundary.EvaluateManualPublicationReview(root, nil)
	review.Unsatisfied = nil
	for i := range review.Conditions {
		c := &review.Conditions[i]
		switch c.Condition {
		case boundary.ConditionExactIdentity:
			c.Status = boundary.ConditionSatisfied
			c.Detail = "Exact integrated source and all three service artifacts independently observed from authenticated registered producers"
		case boundary.ConditionMandatoryEvidence:
			c.Status = boundary.ConditionUnresolved
			c.Detail = "All three target producer/build/install/provenance and History readiness technically observed; final independent evidence review is required"
		}
		if c.Status != boundary.ConditionSatisfied {
			review.Unsatisfied = append(review.Unsatisfied, c.Condition+": "+c.Status+": "+c.Detail)
		}
	}
	h.Review = &review
	return h, ValidateManualHistoryHandoff(h)
}

// ObserveManualHistory performs GET-only actual complete service observation.
// It returns candidate immutable History records without Materialize or any
// publication authority. Personal execution still requires independent review.
func ObserveManualHistory(root string, h ManualHistoryHandoff) (ManualHistoryObservation, error) {
	return observeManualHistory(root, h, actualManualHistoryReads(root))
}
func observeManualHistory(root string, h ManualHistoryHandoff, reads manualHistoryReads) (ManualHistoryObservation, error) {
	out := ManualHistoryObservation{Status: "BLOCKED", Service: h.Service, Source: h.Source, OwnerPersonalExecution: "INDEPENDENT_CONFIRMATION_REQUIRED"}
	if err := ValidateManualHistoryHandoff(h); err != nil {
		return out, err
	}
	results, producerRaw, err := manualHistorySource(root, h.Source, h.Version, h.Service, h.Coordinates, reads)
	if err != nil {
		return out, err
	}
	for _, a := range h.Artifacts {
		m := results[a.Platform]
		if m.Evidence.Artifact == nil || *m.Evidence.Artifact != a || !reflect.DeepEqual(m.Producers, h.Producers[a.Platform]) {
			return out, fmt.Errorf("preserved producer/asset identity differs")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	out.PlatformMetadata, err = manualObservedSet(ctx, root, h, true, reads)
	if err != nil {
		return out, err
	}
	prior, err := exactManualPrior(ctx, root, h.Previous.Previous, reads)
	if err != nil {
		return out, err
	}
	prep := legacyHistoryPreparation{prior: legacyObservation{h.Previous.Previous, prior}, report: h.Previous}
	// Observe each expected asset with the existing independently authenticated
	// producer callbacks and platform History observers; never use an upload transport.
	currentBytes := map[string][]byte{}
	for _, a := range h.Artifacts {
		m := results[a.Platform]
		var b []byte
		switch h.Service {
		case boundary.ServiceGitHub:
			cfg, e := github.LoadConfig(root, github.ConfigPath)
			if e != nil {
				return out, e
			}
			obs := ghhistory.Observer(root, cfg, reads.githubTransport, func(_ context.Context, p ghhistory.Publication) (github.NativePackageHandoff, github.VerifiedReleasePackage, error) {
				g := m.Preview.GitHub
				if g == nil || p.SourceSHA != a.SourceSHA || p.Version != a.Version || p.ArtifactName != a.FileName || p.ArtifactSHA256 != a.SHA256 {
					return github.NativePackageHandoff{}, github.VerifiedReleasePackage{}, fmt.Errorf("historical producer selector differs")
				}
				req := github.NativePackageRequest{Target: g.Target, ArchiveFormat: g.ArchiveFormat, SourceRevision: g.SourceRevision, Version: g.Version}
				handoff, e := github.ValidateNativePackageOutput(req, g.Candidate, bytes.NewReader(producerRaw[a.Platform]))
				return handoff, github.VerifiedReleasePackage{Package: g.Candidate, ByteCount: g.Evidence.ByteCount, CompositionPassed: g.Evidence.CompositionPassed, InstallSmoke: g.Evidence.InstallSmoke}, e
			}, func(_ context.Context, id int64) ([]byte, error) {
				return reads.githubRaw(runtimeMemberLimit, "repos/Kinirin/PTSIP/releases/assets/"+strconv.FormatInt(id, 10), "-H", "Accept: application/octet-stream")
			})
			b, err = obs(ctx, ghhistory.Publication{Platform: "github", Reference: "ptsip-release-" + h.Source, Version: h.Version, SourceSHA: h.Source, ArtifactName: a.FileName, ArtifactSHA256: a.SHA256})
		case boundary.ServicePyPI:
			cfg, e := pypi.LoadConfig(root, pypi.ConfigPath)
			if e != nil {
				return out, e
			}
			obs := pyhistory.Observer(cfg, "ptsip", reads.pypiTransport, func(_ context.Context, _, version, sha, name, digest string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
				p := m.Preview.PyPI
				if p == nil || sha != a.SourceSHA || version != a.Version || name != a.FileName || digest != a.SHA256 {
					return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, fmt.Errorf("historical producer selector differs")
				}
				req := pypi.WheelProduction{Project: p.Project, Release: p.Release, GitCommit: p.GitCommit, RequestedTag: p.RequestedTag}
				handoff, e := pypi.ValidateWheelOutput(req, p.Candidate, bytes.NewReader(producerRaw[a.Platform]))
				return handoff, pypi.IndependentlyCheckedWheel{Wheel: p.Candidate, MeasuredSize: p.Evidence.MeasuredSize, ContentsPassed: p.Evidence.ContentsPassed, InstallResults: p.Evidence.InstallResults}, e
			})
			b, err = obs(ctx, "pypi", "ptsip/"+h.Version, h.Version, h.Source, a.FileName, a.SHA256)
		}
		if err != nil || int64(len(b)) != a.SizeBytes || Digest(b) != a.SHA256 {
			return out, fmt.Errorf("actual exact artifact observation failed for %s: %v", a.Platform, err)
		}
		out.Artifacts = append(out.Artifacts, a)
		if a.FileName == h.Previous.Candidate.ArtifactName {
			currentBytes[a.FileName] = b
		}
	}
	// Recheck full metadata inventory after capturing all bytes.
	out.PlatformMetadata, err = manualObservedSet(ctx, root, h, true, reads)
	if err != nil {
		return out, err
	}
	c := h.Previous.Candidate
	view := newExactHistorySource(root)
	plan, report, err := spec.Prepare038PublishedHistory(ctx, root, h.Previous.Previous, c, prep.observePrior,
		func(_ context.Context, platform, reference, version, sha, name, digest string) ([]byte, error) {
			if (spec.Publication{Platform: platform, Reference: reference, Version: version, SourceSHA: sha, ArtifactName: name, ArtifactSHA256: digest}) != c {
				return nil, fmt.Errorf("current selector differs")
			}
			return currentBytes[name], nil
		}, view.read, view.list)
	if err != nil {
		return out, err
	}
	// Compare exported evidence exactly, excluding the internal unexported
	// HistoryPlan. A stale or altered prepublication comparison is rejected.
	old, e := json.Marshal(h.Previous)
	if e != nil {
		return out, e
	}
	now, e := json.Marshal(report)
	if e != nil || !bytes.Equal(old, now) {
		return out, fmt.Errorf("preserved prepublication comparison differs")
	}
	out.Status = "SERVICE_ASSETS_OBSERVED_HISTORY_CANDIDATE"
	out.Artifacts = h.Artifacts
	out.History = report
	out.Records = plan.Records()
	return out, nil
}
