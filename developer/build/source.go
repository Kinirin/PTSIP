// Package build supplies exact-source product inputs to the independent builders.
package build

import (
	"archive/tar"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/resolver"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/versionsource"
)

const productPrefix = "src/ptsip/"
const PackageVersionRef = versionsource.Path + "#package.version"

var fullSHA = regexp.MustCompile(`^[0-9a-f]{40}$`)
var fullDigest = regexp.MustCompile(`^[0-9a-f]{64}$`)

type Source struct {
	Revision   string
	Versions   versionsource.Versions
	root       string
	repository string
}

// OpenSource extracts an exact committed product revision to an isolated
// directory. No checkout changes or working-copy inputs are used.
func OpenSource(ctx context.Context, repository, sha string) (*Source, error) {
	if !fullSHA.MatchString(sha) || repository == "" {
		return nil, errors.New("explicit repository and full source commit SHA required")
	}
	rootCheck := exec.CommandContext(ctx, "git", "-C", repository, "rev-parse", "--show-toplevel")
	checkout, err := rootCheck.Output()
	if err != nil {
		return nil, fmt.Errorf("locate Git checkout: %w", err)
	}
	repository = strings.TrimRight(string(checkout), "\r\n")
	check := exec.CommandContext(ctx, "git", "-C", repository, "cat-file", "-t", sha)
	got, err := check.Output()
	if err != nil || strings.TrimSpace(string(got)) != "commit" {
		return nil, fmt.Errorf("source %s is not an exact available commit", sha)
	}
	root, err := os.MkdirTemp("", "ptsip-build-source-")
	if err != nil {
		return nil, err
	}
	s := &Source{root: root, Revision: sha, repository: repository}
	cmd := exec.CommandContext(ctx, "git", "-C", repository, "-c", "core.autocrlf=false", "archive", "--format=tar", sha,
		"src/VERSION", "src/ptsip", "src/policy", "pyproject.toml", "License-Authority")
	stream, err := cmd.StdoutPipe()
	if err != nil {
		s.Close()
		return nil, err
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		s.Close()
		return nil, err
	}
	extractErr := extract(root, sha, stream)
	if extractErr == nil {
		_, extractErr = io.Copy(io.Discard, stream)
	}
	stream.Close()
	if err := errors.Join(extractErr, cmd.Wait()); err != nil {
		s.Close()
		return nil, fmt.Errorf("read committed product source: %w: %s", err, stderr.String())
	}
	s.Versions, err = versionsource.Read(root)
	if err != nil {
		s.Close()
		return nil, err
	}
	config, err := s.Read("src/ptsip/schemas/config.json")
	if err != nil {
		s.Close()
		return nil, err
	}
	manifest, err := s.Read("src/ptsip/common_contract/registry/manifest.json")
	if err == nil {
		err = s.Versions.VerifyOwners(config, manifest)
	}
	if err != nil {
		s.Close()
		return nil, err
	}
	return s, nil
}

// RequireWheelSourceProof consumes the existing independent engine-source
// verification receipt. It does not generate a receipt or grant publication
// authority. The CI caller supplies the artifact from the successful proof job.
func (s *Source) RequireWheelSourceProof(ctx context.Context, filename string) error {
	if filename == "" || !filepath.IsAbs(filename) {
		return errors.New("Wheel build requires an absolute independent engine source proof path")
	}
	info, err := os.Lstat(filename)
	if err != nil {
		return fmt.Errorf("locate independent engine source proof: %w", err)
	}
	const limit = 8 << 20
	if !info.Mode().IsRegular() || info.Size() > limit {
		return errors.New("independent engine source proof must be a bounded regular file")
	}
	file, err := os.Open(filename)
	if err != nil {
		return err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return err
	}
	if len(raw) > limit {
		return errors.New("independent engine source proof exceeds size limit")
	}
	value, err := jsondoc.Decode(raw)
	if err != nil {
		return fmt.Errorf("decode independent engine source proof: %w", err)
	}
	object, ok := value.(map[string]any)
	if !ok {
		return errors.New("invalid independent engine source proof shape")
	}
	var proof struct {
		Source        string `json:"source_sha"`
		Sync          string `json:"sync_sha"`
		Kind          string `json:"proof_kind"`
		VersionDigest string `json:"version_source_sha256"`
		Snapshot      string `json:"snapshot_sha256"`
		Graph         string `json:"dependency_graph_sha256"`
	}
	if err := json.Unmarshal(raw, &proof); err != nil {
		return err
	}
	_, hasKind := object["proof_kind"]
	current := hasKind && proof.Kind == "CURRENT_SOURCE_ASSURANCE"
	if hasKind && !current {
		return errors.New("invalid historical engine synchronization proof shape")
	}
	requiredKeys := []string{"source_sha", "snapshot_sha256", "dependency_graph_sha256"}
	if current {
		requiredKeys = append(requiredKeys, "proof_kind", "version_source_sha256")
	} else {
		requiredKeys = append(requiredKeys, "sync_sha")
	}
	for _, key := range requiredKeys {
		if _, exists := object[key]; !exists {
			return errors.New("independent engine source proof is missing a required field")
		}
	}
	if current {
		_, hasSync := object["sync_sha"]
		if len(object) != 5 || hasSync || !fullDigest.MatchString(proof.VersionDigest) {
			return errors.New("invalid current engine source assurance proof shape")
		}
	} else if hasKind || len(object) != 4 || !fullSHA.MatchString(proof.Sync) || proof.VersionDigest != "" {
		return errors.New("invalid historical engine synchronization proof shape")
	}
	if !fullSHA.MatchString(proof.Source) || proof.Source != s.Revision ||
		!fullDigest.MatchString(proof.Snapshot) || !fullDigest.MatchString(proof.Graph) {
		return errors.New("independent engine proof does not bind the exact Wheel source and sync revision")
	}
	if s.root == "" || s.repository == "" {
		return errors.New("Wheel proof requires an open committed source")
	}
	git := func(args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, "git", append([]string{"-C", s.repository, "--no-replace-objects"}, args...)...).Output()
	}
	checkHead := func() error {
		head, err := git("rev-parse", "--verify", "HEAD^{commit}")
		if err != nil || strings.TrimSpace(string(head)) != proof.Source {
			return errors.New("Wheel build checkout must equal the independently verified source SHA")
		}
		status, err := git("status", "--porcelain", "--untracked-files=all")
		if err != nil || len(status) != 0 {
			return errors.New("Wheel build requires a clean verified source checkout")
		}
		return nil
	}
	if err := checkHead(); err != nil {
		return err
	}
	if current {
		version, err := s.Read(versionsource.Path)
		if err != nil || digest(version) != proof.VersionDigest {
			return errors.New("current engine proof differs from committed src/VERSION")
		}
	} else {
		if _, err := git("merge-base", "--is-ancestor", proof.Sync, proof.Source); err != nil {
			return fmt.Errorf("Wheel source must descend from the version synchronization commit: %w", err)
		}
		if _, err := git("diff", "--quiet", proof.Sync, proof.Source, "--", versionsource.Path); err != nil {
			return fmt.Errorf("Wheel version source differs from the synchronized source: %w", err)
		}
	}
	for _, item := range []struct{ path, sha string }{
		{productPrefix + "engines/contracts/engines_registries/derived-snapshot.json", proof.Snapshot},
		{productPrefix + "engines/contracts/dependency-graph.json", proof.Graph},
	} {
		data, err := s.Read(item.path)
		if err != nil {
			return err
		}
		if digest(data) != item.sha {
			return fmt.Errorf("independent engine source proof differs from committed %s", item.path)
		}
	}
	return checkHead()
}

func (s *Source) Close() error {
	if s.root == "" {
		return nil
	}
	err := os.RemoveAll(s.root)
	s.root = ""
	return err
}

func safePath(name string) bool {
	return source.Relative(name) && filepath.IsLocal(filepath.FromSlash(name))
}

func extract(root, revision string, stream io.Reader) error {
	archive := tar.NewReader(stream)
	seenRevision := false
	for {
		entry, err := archive.Next()
		if err == io.EOF {
			if !seenRevision {
				return errors.New("git archive source revision is missing")
			}
			return nil
		}
		if err != nil {
			return err
		}
		if entry.Typeflag == tar.TypeXGlobalHeader && !seenRevision && entry.PAXRecords["comment"] == revision {
			seenRevision = true
			continue
		}
		name := strings.TrimSuffix(entry.Name, "/")
		if !safePath(name) || !sourceMember(name) {
			return fmt.Errorf("unexpected committed product input %q", name)
		}
		destination := filepath.Join(root, filepath.FromSlash(name))
		switch entry.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(destination, 0o755); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(destination), 0o755); err != nil {
				return err
			}
			file, err := os.OpenFile(destination, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
			if err != nil {
				return err
			}
			_, writeErr := io.Copy(file, archive)
			if err := errors.Join(writeErr, file.Close()); err != nil {
				return err
			}
		default:
			return fmt.Errorf("non-regular committed product input %q", entry.Name)
		}
	}
}

func sourceMember(name string) bool {
	for _, root := range []string{"src", "src/VERSION", "src/ptsip", "src/policy", "pyproject.toml", "License-Authority"} {
		if name == root || (root != "src" && strings.HasPrefix(name, root+"/")) {
			return true
		}
	}
	return false
}

func (s *Source) Read(relative string) ([]byte, error) {
	if s.root == "" || !safePath(relative) || !sourceMember(relative) {
		return nil, fmt.Errorf("invalid committed product input %q", relative)
	}
	return os.ReadFile(filepath.Join(s.root, filepath.FromSlash(relative)))
}

func (s *Source) decode(relative string, v any) error {
	raw, err := s.Read(relative)
	if err != nil {
		return err
	}
	doc, err := jsondoc.Decode(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", relative, err)
	}
	// Use strict parsing for duplicate keys but preserve owner-defined fields.
	raw, err = json.Marshal(doc)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, v)
}

func digest(data []byte) string { return fmt.Sprintf("%x", sha256.Sum256(data)) }

type Member struct {
	Data       []byte
	Executable bool
}

type Members map[string]Member

type ResourceRef struct {
	Path    string
	Pointer string
}

type Composition struct {
	Resources []ResourceRef
	Excludes  []string
}

type SchemaEntry struct {
	Path   string `json:"path"`
	SHA256 string `json:"schema_sha256"`
}

type Engine struct {
	Kind             string `json:"kind"`
	ID               string `json:"engine_id"`
	Version          string `json:"version"`
	Manifest         string `json:"manifest_ref"`
	Capability       string `json:"contract_ref"`
	ExecutionBinding string `json:"execution_binding_ref"`
	CargoManifest    string `json:"cargo_manifest_ref"`
	CapabilityID     string `json:"capability_id"`
}

type engineIndex struct {
	SchemaVersion string            `json:"schema_version"`
	PolicyClass   string            `json:"policy_class"`
	Schemas       map[string]string `json:"engine_schema_refs"`
	Transport     string            `json:"transport_contract_ref"`
	Engines       []Engine          `json:"official_engine_entries"`
	Federation    struct {
		Owner     string `json:"owner_id"`
		Static    string `json:"static_registry_ref"`
		Execution string `json:"execution_registry_ref"`
	} `json:"federation"`
}

func (s *Source) engineIndex() (engineIndex, error) {
	var index engineIndex
	if err := s.decode(productPrefix+"engines/index.json", &index); err != nil {
		return index, err
	}
	if index.SchemaVersion != "ptsip-official-engine-index/v1" || index.PolicyClass != "PTSIP_SUPPORT_FEATURE" ||
		len(index.Engines) != len(s.Versions.Engines) || index.Transport == "" || len(index.Schemas) == 0 {
		return index, errors.New("official engine index does not match the integrated product")
	}
	seenKind, seenID := map[string]bool{}, map[string]bool{}
	for _, engine := range index.Engines {
		kind := strings.ToLower(engine.Kind)
		expected := productPrefix + "engines/" + kind + "/"
		if seenKind[kind] || seenID[engine.ID] || engine.ID == "" ||
			s.Versions.Engines[kind] == "" || s.Versions.Engines[kind] != engine.Version ||
			engine.CargoManifest != expected+"Cargo.toml" ||
			!strings.HasPrefix(engine.Manifest, expected) ||
			!strings.HasPrefix(engine.Capability, expected) || !strings.HasPrefix(engine.ExecutionBinding, expected) ||
			engine.CapabilityID == "" {
			return index, fmt.Errorf("unresolved official engine identity, version or path: %s", engine.Kind)
		}
		seenKind[kind], seenID[engine.ID] = true, true
	}
	return index, nil
}

// Resources resolves installed data from the registered product owners.
// Explicit additional resources are confined to product data and cannot
// remove mandatory members.
func (s *Source) Resources(selection Composition) (Members, error) {
	files := Members{}
	required := func(name, pin string) error {
		if name == versionsource.Path {
			raw, err := s.Read(name)
			if err == nil {
				files["ptsip/VERSION"] = Member{Data: raw}
			}
			return err
		}
		if !installedResource(name) {
			return fmt.Errorf("unsupported installed resource: %s", name)
		}
		raw, err := s.Read(name)
		if err != nil {
			return err
		}
		if pin != "" && digest(raw) != pin {
			return fmt.Errorf("registered resource digest mismatch: %s (expected %s, found %s)", name, pin, digest(raw))
		}
		files[strings.TrimPrefix(name, "src/")] = Member{Data: raw}
		return nil
	}
	for _, name := range []string{
		versionsource.Path,
		productPrefix + "schemas/config.json",
		productPrefix + "engines/index.json",
		// Discovery selects, and Validation independently reads, this exact
		// owner-local table to determine supported installed Profile operations.
		productPrefix + "engines/discovery/profile-support.json",
		productPrefix + "common_contract/registry/manifest.json",
		productPrefix + "common_contract/cmd/ptsip-common-contract/protocol.json",
	} {
		if err := required(name, ""); err != nil {
			return nil, err
		}
	}
	if err := s.schemaResources(required); err != nil {
		return nil, err
	}
	if err := s.engineResources(required); err != nil {
		return nil, err
	}
	if err := s.supportResources(files); err != nil {
		return nil, err
	}
	for _, ref := range selection.Resources {
		if ref.Pointer != "" {
			raw, err := s.Read(ref.Path)
			if err != nil {
				return nil, err
			}
			doc, err := jsondoc.Decode(raw)
			if err != nil {
				return nil, fmt.Errorf("invalid resource for %s#%s: %w", ref.Path, ref.Pointer, err)
			}
			if _, found := resolver.Pointer(doc, ref.Pointer); !found {
				return nil, fmt.Errorf("undefined resource pointer: %s#%s", ref.Path, ref.Pointer)
			}
		}
		if err := required(ref.Path, ""); err != nil {
			return nil, err
		}
	}
	for _, ref := range selection.Excludes {
		if !safePath(ref) {
			return nil, fmt.Errorf("invalid product exclusion %q", ref)
		}
		for member := range files {
			sourcePath := "src/" + member
			if member == "ptsip/VERSION" {
				sourcePath = versionsource.Path
			} else if strings.HasPrefix(member, "ptsip/support/policy/") {
				sourcePath = "src/policy/" + strings.TrimPrefix(member, "ptsip/support/policy/")
			}
			if sourcePath == ref || strings.HasPrefix(sourcePath, strings.TrimSuffix(ref, "/")+"/") {
				return nil, fmt.Errorf("exclusion removes supplied required product resource %s", ref)
			}
		}
	}
	return files, nil
}

func installedResource(name string) bool {
	if !safePath(name) || !strings.HasPrefix(name, productPrefix) {
		return false
	}
	rel := strings.TrimPrefix(name, productPrefix)
	return strings.HasSuffix(rel, ".json") && (strings.HasPrefix(rel, "schemas/") ||
		strings.HasPrefix(rel, "engines/") || strings.HasPrefix(rel, "common_contract/"))
}

func (s *Source) schemaResources(add func(string, string) error) error {
	var cfg struct {
		Policy map[string]SchemaEntry `json:"Policy"`
		Plan   map[string]SchemaEntry `json:"plan"`
		Store  struct {
			Profile map[string]SchemaEntry `json:"profile"`
			RBAC    map[string]SchemaEntry `json:"Responsibility-Authority"`
		} `json:"storage"`
	}
	if err := s.decode(productPrefix+"schemas/config.json", &cfg); err != nil {
		return err
	}
	for _, group := range []map[string]SchemaEntry{cfg.Policy, cfg.Plan, cfg.Store.Profile, cfg.Store.RBAC} {
		for _, row := range group {
			if !safePath(row.Path) || !strings.HasSuffix(row.Path, ".schema.json") {
				return fmt.Errorf("invalid registered schema path %q", row.Path)
			}
			if err := add(productPrefix+"schemas/"+row.Path, row.SHA256); err != nil {
				return err
			}
		}
	}
	type resource struct {
		Path   string `json:"resource"`
		SHA256 string `json:"sha256"`
	}
	var registry struct {
		Contracts   []resource `json:"contracts"`
		Diagnostics []resource `json:"diagnostics"`
	}
	if err := s.decode(productPrefix+"common_contract/registry/manifest.json", &registry); err != nil {
		return err
	}
	for _, list := range [][]resource{registry.Contracts, registry.Diagnostics} {
		for _, row := range list {
			if !strings.HasPrefix(row.Path, "schemas/") || len(row.SHA256) != 64 {
				return fmt.Errorf("invalid Common Contract resource %s", row.Path)
			}
			if err := add(productPrefix+row.Path, row.SHA256); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Source) engineResources(add func(string, string) error) error {
	index, err := s.engineIndex()
	if err != nil {
		return err
	}
	if err := s.engineFederationResources(index, add); err != nil {
		return err
	}
	if err := add(index.Transport, ""); err != nil {
		return err
	}
	for _, schema := range index.Schemas {
		if err := add(schema, ""); err != nil {
			return err
		}
	}
	for _, engine := range index.Engines {
		var manifest struct {
			ID           string                                 `json:"engine_id"`
			Version      string                                 `json:"implementation_version"`
			Capabilities []versionsource.EngineBindingReference `json:"capabilities"`
			Extensions   []versionsource.EngineBindingReference `json:"extensions"`
			Dependencies []struct {
				Compatibility versionsource.EngineBindingReference `json:"compatibility_ref"`
			} `json:"dependencies"`
		}
		if err := s.decode(engine.Manifest, &manifest); err != nil {
			return err
		}
		if manifest.ID != engine.ID || manifest.Version != engine.Version || len(manifest.Capabilities) != 1 {
			return fmt.Errorf("official engine manifest mismatch: %s", engine.Kind)
		}
		capability := manifest.Capabilities[0]
		if capability.ID != engine.CapabilityID || capability.Path != engine.Capability {
			return fmt.Errorf("official engine capability mismatch: %s", engine.Kind)
		}
		var declared versionsource.EngineBindings
		if err := s.decode(engine.ExecutionBinding, &declared); err != nil {
			return err
		}
		binding, err := declared.Select(engine.ID, engine.Version, engine.CapabilityID, capability.Version)
		if err != nil {
			return err
		}
		if binding.Transport.Path != index.Transport {
			return fmt.Errorf("official engine transport mismatch: %s", engine.Kind)
		}
		for _, name := range []string{engine.Manifest, engine.ExecutionBinding} {
			if err := add(name, ""); err != nil {
				return err
			}
		}
		if err := add(path.Dir(engine.Manifest)+"/transport.json", binding.Transport.SHA256); err != nil {
			return err
		}
		resources := append(append(manifest.Capabilities, manifest.Extensions...), binding.Transport)
		for _, dependency := range manifest.Dependencies {
			resources = append(resources, dependency.Compatibility)
		}
		for _, resource := range resources {
			if len(resource.SHA256) != 64 {
				return fmt.Errorf("missing engine resource digest: %s", resource.Path)
			}
			if err := add(resource.Path, resource.SHA256); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Source) engineFederationResources(index engineIndex, add func(string, string) error) error {
	federation := index.Federation
	if federation.Owner == "" || federation.Static == federation.Execution ||
		!strings.HasPrefix(federation.Static, productPrefix+"engines/") ||
		!strings.HasPrefix(federation.Execution, productPrefix+"engines/") {
		return errors.New("invalid official engine federation references")
	}
	type registryRow struct {
		Engine   string `json:"engine_id"`
		Manifest string `json:"manifest_ref"`
		Binding  string `json:"binding_ref"`
	}
	type registry struct {
		Owner      string        `json:"owner_id"`
		Permission *bool         `json:"execution_permission"`
		Origin     string        `json:"origin"`
		Entries    []registryRow `json:"entries"`
		Bindings   []registryRow `json:"bindings"`
	}
	var static, execution registry
	if err := s.decode(federation.Static, &static); err != nil {
		return err
	}
	if err := s.decode(federation.Execution, &execution); err != nil {
		return err
	}
	if static.Owner != federation.Owner || execution.Owner != federation.Owner || static.Origin != "OFFICIAL" ||
		static.Permission == nil || *static.Permission || execution.Permission == nil || *execution.Permission ||
		len(static.Entries) != len(index.Engines) || len(execution.Bindings) != len(index.Engines) {
		return errors.New("official engine federation owner or composition mismatch")
	}
	for _, engine := range index.Engines {
		manifests, bindings := 0, 0
		for _, row := range static.Entries {
			if row.Engine == engine.ID && row.Manifest == engine.Manifest {
				manifests++
			}
		}
		for _, row := range execution.Bindings {
			if row.Engine == engine.ID && row.Binding == engine.ExecutionBinding {
				bindings++
			}
		}
		if manifests != 1 || bindings != 1 {
			return fmt.Errorf("official federation does not bind %s to its manifest and invocation adapter", engine.Kind)
		}
	}
	if err := add(federation.Static, ""); err != nil {
		return err
	}
	return add(federation.Execution, "")
}

func (s *Source) supportResources(files Members) error {
	raw, err := s.Read("src/policy/index.yaml")
	if err != nil {
		return err
	}
	index, err := source.Decode(raw)
	if err != nil {
		return err
	}
	if index["schema_version"] != "ptsip-support-feature-policy-index/v1" || index["policy_class"] != "PTSIP_SUPPORT_FEATURE" {
		return errors.New("invalid Support Policy catalog")
	}
	files["ptsip/support/policy/index.yaml"] = Member{Data: raw}
	seen := map[string]bool{}
	for _, raw := range source.Array(index["policies"]) {
		row := source.Object(raw)
		ref := source.String(row["path"])
		id := source.String(row["id"])
		if !safePath(ref) || id == "" || path.Base(ref) != id+".yaml" || seen[ref] {
			return fmt.Errorf("ambiguous or invalid Support Policy path %q", ref)
		}
		seen[ref] = true
		raw, err := s.Read("src/policy/" + ref)
		if err != nil {
			return err
		}
		doc, err := source.Decode(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", ref, err)
		}
		if source.String(source.Identity(doc)["id"]) != id {
			return fmt.Errorf("Support Policy identity differs from catalog: %s", ref)
		}
		projection, err := source.ProjectSupport(doc, ref)
		if err != nil {
			return fmt.Errorf("Support Policy %s: %w", ref, err)
		}
		if projection != nil {
			raw, err = json.MarshalIndent(projection, "", "  ")
			if err != nil {
				return err
			}
			raw = append(raw, '\n')
		}
		files["ptsip/support/policy/"+ref] = Member{Data: raw}
	}
	if len(seen) == 0 {
		return errors.New("Support Policy catalog did not select any sources")
	}
	return nil
}

func (s *Source) LicenseResources() (Members, error) {
	files := Members{}
	err := fs.WalkDir(os.DirFS(s.root), "License-Authority", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		raw, err := s.Read(name)
		if err == nil {
			files[name] = Member{Data: raw}
		}
		return err
	})
	return files, err
}
