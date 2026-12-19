package specification

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

const historyRoot = "src/ptsip/schemas/history"

//go:embed history-domain-mapping.json
var historyDomainMapping string

var (
	publicationSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)
	contractSHA    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	contractSuffix = regexp.MustCompile(`^(SCH\.|pp\.)?([0-9]+(\.[0-9]+)+)$`)
)

// Publication identifies an observed immutable platform artifact. A selector
// is not proof that its publication completed.
type Publication struct {
	Platform       string `json:"platform"`
	Reference      string `json:"reference"`
	Version        string `json:"version"`
	SourceSHA      string `json:"source_sha"`
	ArtifactName   string `json:"artifact_name"`
	ArtifactSHA256 string `json:"artifact_sha256"`
}

// PublishedContract binds a registered contract to bytes read from the
// published artifact and verified against its exact source revision.
type PublishedContract struct {
	Key        string
	Domain     string
	ID         string
	Version    string
	SourcePath string
	SHA256     string
	Bytes      []byte
}

// PublicationVerifier is supplied by the existing release evidence owner. It
// must check actual platform publication and join creation evidence, artifact
// digest, exact source revision, and the complete registered inventory.
type PublicationVerifier func(context.Context, Publication) ([]PublishedContract, error)

// PublishedResource is one explicit member of the complete exact-revision
// contract registration. SourcePath and WheelPath identify independent copies.
type PublishedResource struct {
	Key, Domain, ID, Version, SourcePath, WheelPath string
}

// A Wheel observation returns bytes bound by the release evidence owner to
// the selected platform, reference, version, revision, filename and digest.
type wheelObservation = func(context.Context, string, string, string, string, string, string) ([]byte, error)
type revisionReader = func(context.Context, string, string) ([]byte, error)
type wheelRegistration = func(context.Context, string) ([]PublishedResource, error)

type publishedWheelView struct {
	publication Publication
	members     map[string]*zip.File
	resources   []PublishedResource
	contracts   []PublishedContract
	readSource  revisionReader
}

// PublishedWheelVerifier joins an actual platform observation with the owner
// registry and exact Git source.
func PublishedWheelVerifier(observe wheelObservation, registration wheelRegistration, readSource revisionReader) PublicationVerifier {
	return func(ctx context.Context, p Publication) ([]PublishedContract, error) {
		view, err := openPublishedWheel(ctx, p, observe, registration, readSource)
		if err != nil {
			return nil, err
		}
		return view.contracts, nil
	}
}

func openPublishedWheel(ctx context.Context, p Publication, observe wheelObservation, registration wheelRegistration, readSource revisionReader) (*publishedWheelView, error) {
	if observe == nil || registration == nil || readSource == nil || !validPublication(p) {
		return nil, errors.New("published wheel observation and exact-source registration required")
	}
	raw, err := observe(ctx, p.Platform, p.Reference, p.Version, p.SourceSHA, p.ArtifactName, p.ArtifactSHA256)
	if err != nil {
		return nil, err
	}
	if digestHistory(raw) != p.ArtifactSHA256 {
		return nil, errors.New("published wheel digest differs")
	}
	resources, err := registration(ctx, p.SourceSHA)
	if err != nil {
		return nil, err
	}
	if len(resources) == 0 {
		return nil, errors.New("published contract inventory is empty")
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	files := make(map[string]*zip.File, len(archive.File))
	for _, f := range archive.File {
		if files[f.Name] != nil {
			return nil, fmt.Errorf("duplicate published wheel member: %s", f.Name)
		}
		files[f.Name] = f
	}
	view := &publishedWheelView{publication: p, members: files, resources: resources, readSource: readSource}
	result := make([]PublishedContract, 0, len(resources))
	wheelPaths := map[string]bool{}
	for _, resource := range resources {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !source.Relative(resource.SourcePath) || !source.Relative(resource.WheelPath) || wheelPaths[resource.WheelPath] {
			return nil, fmt.Errorf("invalid published wheel resource mapping for %s", resource.Key)
		}
		wheelPaths[resource.WheelPath] = true
		member, err := view.read(ctx, resource.SourcePath, resource.WheelPath)
		if err != nil {
			return nil, fmt.Errorf("verify published %s: %w", resource.Key, err)
		}
		result = append(result, PublishedContract{
			Key: resource.Key, Domain: resource.Domain, ID: resource.ID, Version: resource.Version,
			SourcePath: resource.SourcePath, SHA256: digestHistory(member), Bytes: member,
		})
	}
	if _, err := validatePublishedContracts(result); err != nil {
		return nil, err
	}
	view.contracts = result
	return view, nil
}

func (v *publishedWheelView) read(ctx context.Context, sourcePath, wheelPath string) ([]byte, error) {
	member, err := readWheelContract(v.members[wheelPath])
	if err != nil {
		return nil, err
	}
	expected, err := v.readSource(ctx, v.publication.SourceSHA, sourcePath)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(member, expected) {
		return nil, fmt.Errorf("published wheel member differs from exact source: %s", sourcePath)
	}
	return member, nil
}

func (v *publishedWheelView) readReference(ctx context.Context, p Publication, name string) ([]byte, error) {
	if p != v.publication || !source.Relative(name) || !strings.HasPrefix(name, "src/ptsip/") || !strings.HasSuffix(name, ".json") {
		return nil, fmt.Errorf("reference outside the published product view: %s", name)
	}
	return v.read(ctx, name, strings.TrimPrefix(name, "src/"))
}

// PreparePublishedWheelHistory uses the same authenticated Wheel observation
// for its registered contracts and their referenced resources. The caller
// supplies the independent historical view and any owner-specific resolver.
func PreparePublishedWheelHistory(ctx context.Context, root string, previous, current Publication, observe wheelObservation, readSource revisionReader, readHistorical HistoryResourceReader, legacy HistoryReferenceVerifier) (HistoryPlan, error) {
	register := func(ctx context.Context, sha string) ([]PublishedResource, error) {
		return RegisteredPublicationResources(ctx, sha, readSource)
	}
	targets := make(map[string]HistoryTarget)
	var readCurrent HistoryResourceReader
	verify := func(ctx context.Context, p Publication) ([]PublishedContract, error) {
		view, err := openPublishedWheel(ctx, p, observe, register, readSource)
		if err != nil {
			return nil, err
		}
		if p == current {
			leaves, err := RegisteredHistoryTargets(view.resources)
			if err != nil {
				return nil, err
			}
			maps.Copy(targets, leaves)
			readCurrent = view.readReference
		}
		return view.contracts, nil
	}
	verifyRefs := func(ctx context.Context, record HistoryRecord, published, archived []byte) error {
		return FileAnchorHistoryVerifier(readCurrent, readHistorical, legacy)(ctx, record, published, archived)
	}
	return PrepareHistory(ctx, root, previous, current, verify, targets, verifyRefs)
}

func readWheelContract(file *zip.File) ([]byte, error) {
	if file == nil || !file.Mode().IsRegular() || file.UncompressedSize64 > source.MaxBytes {
		return nil, errors.New("verified regular contract file missing from published wheel")
	}
	stream, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	raw, err := io.ReadAll(io.LimitReader(stream, source.MaxBytes+1))
	if err != nil || len(raw) > source.MaxBytes {
		return nil, errors.New("published contract exceeds readable size limit or has corrupt bytes")
	}
	return raw, nil
}

// HistoryTarget binds both leaves explicitly. The evidence sidecar preserves
// original provenance without adding fields to a schema or engine contract.
type HistoryTarget struct {
	ArchivePath  string
	EvidencePath string
}

type HistoryRecord struct {
	Publication  Publication `json:"publication"`
	Key          string      `json:"key"`
	SourcePath   string      `json:"published_source_path"`
	OriginalID   string      `json:"published_id"`
	Version      string      `json:"published_version"`
	OriginalSHA  string      `json:"published_sha256"`
	ArchiveID    string      `json:"archive_id"`
	ArchivePath  string      `json:"archive_path"`
	ArchiveSHA   string      `json:"archive_sha256"`
	EvidencePath string      `json:"evidence_path"`
}

// HistoryReferenceVerifier verifies that published and archived references
// resolve to the same exact target and anchor after the resource is moved.
// The release owner must supply it whenever there are outbound references.
type HistoryReferenceVerifier func(context.Context, HistoryRecord, []byte, []byte) error

type archiveEntry struct {
	record   HistoryRecord
	archive  []byte
	evidence []byte
}

// HistoryPlan holds checked archive bytes. Its zero value cannot write.
type HistoryPlan struct {
	root    string
	entries []archiveEntry
}

func (p HistoryPlan) Records() []HistoryRecord {
	records := make([]HistoryRecord, 0, len(p.entries))
	for _, entry := range p.entries {
		records = append(records, entry.record)
	}
	return records
}

// PrepareHistory compares two observed publication inventories. New keys
// without a prior published version establish a baseline without an archive.
// Exact paths and provenance are validated before any files can be written.
func PrepareHistory(ctx context.Context, root string, previous, current Publication, verify PublicationVerifier, targets map[string]HistoryTarget, verifyRefs HistoryReferenceVerifier) (HistoryPlan, error) {
	if verify == nil || !validPublication(previous) || !validPublication(current) || previous.Platform != current.Platform {
		return HistoryPlan{}, errors.New("verified prior and current platform publications required")
	}
	directories, err := historyDirectories()
	if err != nil {
		return HistoryPlan{}, err
	}
	prior, err := readPublishedContracts(ctx, previous, verify)
	if err != nil {
		return HistoryPlan{}, err
	}
	observed, err := readPublishedContracts(ctx, current, verify)
	if err != nil {
		return HistoryPlan{}, err
	}
	root, err = canonicalRoot(root)
	if err != nil {
		return HistoryPlan{}, err
	}
	plan := HistoryPlan{root: root}
	ids, paths := map[string]bool{}, map[string]bool{}
	keys := make([]string, 0, len(observed))
	for key := range observed {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		if err := ctx.Err(); err != nil {
			return HistoryPlan{}, err
		}
		contract := observed[key]
		old, exists := prior[contract.Key]
		if !exists || old.SHA256 == contract.SHA256 {
			continue
		}
		before, _ := jsondoc.Decode(old.Bytes)
		after, _ := jsondoc.Decode(contract.Bytes)
		if reflect.DeepEqual(before, after) {
			continue
		}
		if old.Version == contract.Version {
			return HistoryPlan{}, fmt.Errorf("published contract %s changed without a version change", contract.Key)
		}
		target, ok := targets[contract.Key]
		if !ok || !validHistoryTarget(directories[contract.Domain], target) {
			return HistoryPlan{}, fmt.Errorf("approved exact history and evidence paths unresolved for %s", contract.Key)
		}
		entry, err := prepareArchive(ctx, current, contract, target, source.Object(after), verifyRefs)
		if err != nil {
			return HistoryPlan{}, err
		}
		archivePath, evidencePath := strings.ToLower(target.ArchivePath), strings.ToLower(target.EvidencePath)
		if ids[entry.record.ArchiveID] || paths[archivePath] || paths[evidencePath] || archivePath == evidencePath {
			return HistoryPlan{}, fmt.Errorf("duplicate archive ID or output path for %s", contract.Key)
		}
		ids[entry.record.ArchiveID], paths[archivePath], paths[evidencePath] = true, true, true
		plan.entries = append(plan.entries, entry)
	}
	if _, err := plan.preflight(); err != nil {
		return HistoryPlan{}, err
	}
	return plan, nil
}

func validPublication(p Publication) bool {
	return (p.Platform == "github" || p.Platform == "pypi") && p.Reference != "" && p.Version != "" &&
		p.ArtifactName != "" && path.Base(p.ArtifactName) == p.ArtifactName && source.Relative(p.ArtifactName) &&
		publicationSHA.MatchString(p.SourceSHA) && contractSHA.MatchString(p.ArtifactSHA256)
}

func readPublishedContracts(ctx context.Context, p Publication, verify PublicationVerifier) (map[string]PublishedContract, error) {
	contracts, err := verify(ctx, p)
	if err != nil {
		return nil, err
	}
	return validatePublishedContracts(contracts)
}

// validatePublishedContracts applies the same inventory evidence checks to
// both the Wheel verifier and History's independently supplied verifier.
func validatePublishedContracts(contracts []PublishedContract) (map[string]PublishedContract, error) {
	if len(contracts) == 0 {
		return nil, errors.New("published contract inventory is empty")
	}
	byKey, ids := map[string]PublishedContract{}, map[string]bool{}
	for _, c := range contracts {
		value, err := jsondoc.Decode(c.Bytes)
		document := source.Object(value)
		identity, parseErr := url.Parse(c.ID)
		if err != nil || parseErr != nil || !identity.IsAbs() || identity.Fragment != "" ||
			c.Key == "" || c.Domain == "" || byKey[c.Key].Key != "" || ids[c.ID] ||
			!source.Relative(c.SourcePath) || !strings.HasSuffix(c.SourcePath, ".json") ||
			digestHistory(c.Bytes) != c.SHA256 || !publishedIdentity(c, document) {
			return nil, fmt.Errorf("invalid published contract evidence for %s", c.Key)
		}
		c.Bytes = bytes.Clone(c.Bytes)
		byKey[c.Key], ids[c.ID] = c, true
	}
	return byKey, nil
}

func publishedIdentity(c PublishedContract, document map[string]any) bool {
	if c.Version == "" {
		return false
	}
	if strings.HasPrefix(c.Domain, "engines/") {
		return document["contract_id"] == c.ID && document["version"] == c.Version
	}
	version := document["version"]
	if c.Domain == "profile" {
		identity := source.Object(source.Object(document["properties"])["ptsip"])
		version = source.Object(source.Object(identity["properties"])["version"])["const"]
	}
	return document["$id"] == c.ID && version == c.Version
}

func historyDirectories() (map[string]string, error) {
	value, err := jsondoc.Decode([]byte(historyDomainMapping))
	if err != nil {
		return nil, fmt.Errorf("invalid history domain mapping: %w", err)
	}
	document := source.Object(value)
	root := source.String(document["history_root"])
	domains := source.Object(document["domains"])
	if len(document) != 2 || root != historyRoot+"/" || len(domains) == 0 {
		return nil, errors.New("invalid history domain mapping root or domains")
	}
	directories := make(map[string]string, len(domains))
	for domain, value := range domains {
		directory := source.String(value)
		if !source.Relative(domain) || !filepath.IsLocal(filepath.FromSlash(domain)) || directory != domain+"/" {
			return nil, fmt.Errorf("invalid history domain directory for %q", domain)
		}
		directories[domain] = root + strings.TrimSuffix(directory, "/")
	}
	return directories, nil
}

func validHistoryTarget(directory string, t HistoryTarget) bool {
	if directory == "" {
		return false
	}
	for _, name := range []string{t.ArchivePath, t.EvidencePath} {
		if !source.Relative(name) || !filepath.IsLocal(filepath.FromSlash(name)) || path.Dir(name) != directory || !strings.HasSuffix(name, ".json") {
			return false
		}
	}
	return true
}

func prepareArchive(ctx context.Context, p Publication, c PublishedContract, t HistoryTarget, doc map[string]any, verify HistoryReferenceVerifier) (archiveEntry, error) {
	suffix := contractSuffix.FindStringSubmatch(c.Version)
	if suffix == nil {
		return archiveEntry{}, fmt.Errorf("history ID version form unresolved for %s", c.Key)
	}
	id := c.ID + ":" + strings.ReplaceAll(suffix[2], ".", "_")
	record := HistoryRecord{
		Publication: p, Key: c.Key, SourcePath: c.SourcePath, OriginalID: c.ID, Version: c.Version,
		OriginalSHA: c.SHA256, ArchiveID: id, ArchivePath: t.ArchivePath, EvidencePath: t.EvidencePath,
	}
	field := "$id"
	if strings.HasPrefix(c.Domain, "engines/") {
		field = "contract_id"
	}
	doc[field] = id
	archive, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return archiveEntry{}, err
	}
	archive = append(archive, '\n')
	record.ArchiveSHA = digestHistory(archive)
	if verify != nil {
		if err := verify(ctx, record, bytes.Clone(c.Bytes), bytes.Clone(archive)); err != nil {
			return archiveEntry{}, fmt.Errorf("archive reference resolution differs for %s: %w", c.Key, err)
		}
	} else {
		files := map[string]bool{}
		if delegated := collectHistoryFileAnchors(doc, true, false, files); delegated || len(files) != 0 {
			return archiveEntry{}, fmt.Errorf("archive reference resolution is unverified for %s", c.Key)
		}
	}
	evidence, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return archiveEntry{}, err
	}
	return archiveEntry{record: record, archive: archive, evidence: append(evidence, '\n')}, nil
}

type historyFile struct {
	relative string
	contents []byte
}

func existingHistoryIDs(root string) (map[string]string, error) {
	exists, err := checkHistoryDirectory(root, historyRoot, false)
	if err != nil || !exists {
		return nil, err
	}
	seen := map[string]string{}
	if err := filepath.WalkDir(filepath.Join(root, filepath.FromSlash(historyRoot)), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("history contains a path alias: %s", name)
		}
		if entry.IsDir() || !strings.HasSuffix(name, ".json") {
			return nil
		}
		relative, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		raw, err := asset(root, filepath.ToSlash(relative))
		if err != nil {
			return err
		}
		value, err := jsondoc.Decode(raw)
		if err != nil {
			return err
		}
		document := source.Object(value)
		for _, field := range []string{"$id", "contract_id"} {
			if id := source.String(document[field]); id != "" {
				if seen[id] != "" {
					return fmt.Errorf("duplicate existing history ID %s", id)
				}
				seen[id] = name
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return seen, nil
}

func (p HistoryPlan) preflight() ([]historyFile, error) {
	if p.root == "" {
		return nil, errors.New("history plan is unverified")
	}
	if len(p.entries) == 0 {
		return nil, nil
	}
	seen, err := existingHistoryIDs(p.root)
	if err != nil {
		return nil, err
	}
	files := make([]historyFile, 0, len(p.entries)*2)
	for _, entry := range p.entries {
		archive := filepath.Join(p.root, filepath.FromSlash(entry.record.ArchivePath))
		if found := seen[entry.record.ArchiveID]; found != "" && found != archive {
			return nil, fmt.Errorf("archive ID already exists at %s", found)
		}
		// Provenance is installed before its archive. Interrupted creation can
		// resume without an archive ever missing its corresponding evidence.
		for _, file := range []historyFile{
			{entry.record.EvidencePath, entry.evidence},
			{entry.record.ArchivePath, entry.archive},
		} {
			exists, err := checkHistoryDirectory(p.root, path.Dir(file.relative), false)
			if err != nil {
				return nil, err
			}
			if !exists {
				files = append(files, file)
				continue
			}
			name := filepath.Join(p.root, filepath.FromSlash(file.relative))
			info, err := os.Lstat(name)
			if errors.Is(err, os.ErrNotExist) {
				files = append(files, file)
				continue
			}
			if err != nil || !info.Mode().IsRegular() {
				return nil, fmt.Errorf("unsafe history leaf: %s", name)
			}
			data, err := asset(p.root, file.relative)
			if err != nil || !bytes.Equal(data, file.contents) {
				return nil, fmt.Errorf("immutable history conflicts: %s", name)
			}
		}
	}
	return files, nil
}

// Check each path segment before descending, including the parents of the
// history root. Only materialization can create an absent segment.
func checkHistoryDirectory(root, relative string, create bool) (bool, error) {
	current := root
	for _, segment := range strings.Split(relative, "/") {
		current = filepath.Join(current, segment)
		info, err := os.Lstat(current)
		if errors.Is(err, os.ErrNotExist) {
			if !create {
				return false, nil
			}
			if err := os.Mkdir(current, 0755); err != nil && !errors.Is(err, os.ErrExist) {
				return false, fmt.Errorf("create approved history directory %s: %w", current, err)
			}
			info, err = os.Lstat(current)
		}
		if err != nil || !info.IsDir() {
			return false, fmt.Errorf("approved history directory unavailable: %s", current)
		}
		if resolved, err := filepath.EvalSymlinks(current); err != nil || resolved != current {
			return false, fmt.Errorf("history contains a path alias: %s", current)
		}
	}
	return true, nil
}

// Materialize exclusively installs the prepared archive and its evidence.
// Existing matching bytes are idempotent. Conflicting history is immutable.
func (p HistoryPlan) Materialize(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if p.root == "" {
		return errors.New("history plan is unverified")
	}
	if len(p.entries) == 0 {
		return nil
	}
	if _, err := checkHistoryDirectory(p.root, historyRoot, true); err != nil {
		return err
	}
	historyDirectory := filepath.Join(p.root, filepath.FromSlash(historyRoot))
	lockName := filepath.Join(historyDirectory, ".ptsip-history.lock")
	lock, err := os.OpenFile(lockName, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return fmt.Errorf("history installation lock unavailable: %w", err)
	}
	defer os.Remove(lockName)
	if err := lock.Close(); err != nil {
		return err
	}
	files, err := p.preflight()
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		if _, err := checkHistoryDirectory(p.root, path.Dir(file.relative), true); err != nil {
			return err
		}
		if err := installHistoryFile(p.root, file); err != nil {
			return err
		}
	}
	return nil
}

func installHistoryFile(root string, file historyFile) error {
	name := filepath.Join(root, filepath.FromSlash(file.relative))
	temp, err := os.CreateTemp(filepath.Dir(name), ".ptsip-history-*")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, writeErr := temp.Write(file.contents)
	if err := errors.Join(writeErr, temp.Chmod(0644), temp.Sync(), temp.Close()); err != nil {
		return err
	}
	if err := os.Link(temp.Name(), name); err != nil {
		return fmt.Errorf("cannot install immutable history %s: %w", name, err)
	}
	return nil
}

func digestHistory(raw []byte) string { return fmt.Sprintf("%x", sha256.Sum256(raw)) }
