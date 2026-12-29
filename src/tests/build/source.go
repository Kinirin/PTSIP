package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"path"
	"path/filepath"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/pelletier/go-toml/v2"
)

const productSourceRoot = "src/ptsip/"

type sourceRules struct {
	ProductPrefix          string   `json:"product_prefix"`
	SchemaConfig           string   `json:"schema_config"`
	SchemaGroups           []string `json:"schema_groups"`
	EngineIndex            string   `json:"engine_index"`
	EnginePins             string   `json:"engine_snapshot"`
	EngineRuntimeResources []string `json:"engine_runtime_resources"`
	CommonRegistry         string   `json:"common_contract_registry"`
}

type sdistRules struct {
	SourceDescriptor string   `json:"source_descriptor"`
	ExcludedPrefixes []string `json:"excluded_prefixes"`
}

type wheelRules struct {
	EngineOriginSuffix   string   `json:"engine_origin_suffix"`
	CommonContractOrigin string   `json:"common_contract_origin"`
	GoEntrypoint         string   `json:"go_entrypoint"`
	ExcludedPrefixes     []string `json:"excluded_prefixes"`
}

// verificationInputs are implementation parameters for the existing
// nonpublishing artifact verifier, not a release contract or policy source.
type verificationInputs struct {
	Source       sourceRules
	SDist        sdistRules
	Wheel        wheelRules
	Installation struct{ Package string }
}

// registeredInputs selects only the existing official product owners and the
// existing artifact protocol. No release index or build projection is read.
// Source identity is enforced by gitSource.read; publication is never enabled
// by the verification entry point. The current packaging interface is unchanged.
func registeredInputs() verificationInputs {
	var inputs verificationInputs
	inputs.Source = sourceRules{
		ProductPrefix: productSourceRoot,
		SchemaConfig:  productSourceRoot + "schemas/config.json",
		SchemaGroups:  []string{"profile", "Responsibility-Authority"},
		EngineIndex:   productSourceRoot + "engines/index.json",
		EnginePins:    productSourceRoot + "engines/contracts/engines_registries/derived-snapshot.json",
		EngineRuntimeResources: []string{
			productSourceRoot + "engines/discovery/profile-support.json",
			productSourceRoot + "engines/validation/profile-transitions.json",
		},
		CommonRegistry: productSourceRoot + "common_contract/registry/manifest.json",
	}
	// Keep the existing retired-resource exclusions and exact artifact checks.
	// These are implementation invariants, not a replacement release contract.
	inputs.SDist = sdistRules{SourceDescriptor: "ptsip-build-source.json", ExcludedPrefixes: []string{
		".ptsip/contracts/compile-sealed-rbac/",
		".ptsip/contracts/release/",
		productSourceRoot + "compile_sealed_rbac/",
		productSourceRoot + "schemas/storage/profile/history/",
		productSourceRoot + "specdata/compile-sealed-rbac/",
		productSourceRoot + "specdata/ptsip-profile-pp-1.01.schema.json",
		productSourceRoot + "specdata/ptsip-profile-pp-1.02.schema.json",
		productSourceRoot + "specdata/ptsip-profile-pp-2.00.candidate.schema.json",
		productSourceRoot + "specdata/ptsip-profile-pp-2.00.schema.json",
	}}
	inputs.Wheel = wheelRules{
		EngineOriginSuffix:   ".dist-info/ptsip-engines.json",
		CommonContractOrigin: "ptsip/common_contract/origin.json",
		GoEntrypoint:         "ptsip-go",
		ExcludedPrefixes: []string{
			"ptsip/compile_sealed_rbac/",
			"ptsip/schemas/storage/profile/history/",
			"ptsip/specdata/compile-sealed-rbac/",
			"ptsip/specdata/ptsip-profile-pp-1.01.schema.json",
			"ptsip/specdata/ptsip-profile-pp-1.02.schema.json",
			"ptsip/specdata/ptsip-profile-pp-2.00.candidate.schema.json",
			"ptsip/specdata/ptsip-profile-pp-2.00.schema.json",
		},
	}
	inputs.Installation.Package = "ptsip"
	return inputs
}

type gitSource struct {
	root, revision string
}

func gitOutput(root string, args ...string) ([]byte, error) {
	command := exec.Command("git", append([]string{"-C", root, "--no-replace-objects"}, args...)...)
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return output, nil
}

func openSource(root string) (gitSource, error) {
	absolute, err := filepath.Abs(root)
	if err != nil {
		return gitSource{}, err
	}
	top, err := gitOutput(absolute, "rev-parse", "--show-toplevel")
	if err != nil {
		return gitSource{}, err
	}
	relative, err := filepath.Rel(absolute, strings.TrimSpace(string(top)))
	if err != nil || relative != "." {
		return gitSource{}, fmt.Errorf("verify-build must select the exact Git checkout root")
	}
	head, err := gitOutput(absolute, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil {
		return gitSource{}, err
	}
	return gitSource{absolute, strings.TrimSpace(string(head))}, nil
}

func safePath(name string) bool {
	return name != "" && name != "." && name != ".." && !strings.HasPrefix(name, "../") &&
		!path.IsAbs(name) && !strings.ContainsAny(name, "\\:\x00\r\n") && path.Clean(name) == name
}

func (source gitSource) read(name string) ([]byte, error) {
	if !safePath(name) {
		return nil, fmt.Errorf("invalid release source reference %q", name)
	}
	meta, err := gitOutput(source.root, "ls-tree", "--full-tree", source.revision, "--", name)
	if err != nil {
		return nil, err
	}
	entry, member, ok := strings.Cut(strings.TrimSuffix(string(meta), "\n"), "\t")
	if !ok || member != name || !(strings.HasPrefix(entry, "100644 blob ") || strings.HasPrefix(entry, "100755 blob ")) {
		return nil, fmt.Errorf("release source is missing or not a regular Git file: %s", name)
	}
	return gitOutput(source.root, "show", source.revision+":"+name)
}

func decode(raw []byte, target any) error {
	if _, err := jsondoc.Decode(raw); err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

func (source gitSource) decode(name string, target any) ([]byte, error) {
	raw, err := source.read(name)
	if err != nil {
		return nil, err
	}
	if err := decode(raw, target); err != nil {
		return nil, fmt.Errorf("invalid release JSON %s: %w", name, err)
	}
	return raw, nil
}

func sha(data []byte) string {
	value := sha256.Sum256(data)
	return hex.EncodeToString(value[:])
}

func digestReader(reader io.Reader) (string, error) {
	digest := sha256.New()
	if _, err := io.Copy(digest, reader); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

type engineEntry struct {
	Kind    string `json:"kind"`
	ID      string `json:"engine_id"`
	Version string `json:"version"`
}

type registeredAssets struct {
	productPrefix        string
	digests              map[string]string
	exactDigestPaths     map[string]bool
	engines              map[string]engineEntry
	activeProfile        string
	activeProfilePath    string
	commonRegistryDigest string
}

func loadAssets(source gitSource, rules sourceRules) (registeredAssets, error) {
	assets := registeredAssets{productPrefix: rules.ProductPrefix, digests: map[string]string{}, engines: map[string]engineEntry{}}
	read := func(name string, target any) ([]byte, error) {
		if !strings.HasPrefix(name, rules.ProductPrefix) {
			return nil, fmt.Errorf("registered asset outside product root: %s", name)
		}
		raw, err := source.decode(name, target)
		if err == nil {
			assets.digests[name] = canonicalJSONDigest(raw)
		}
		return raw, err
	}
	var config struct {
		Storage map[string]map[string]struct {
			ID        string `json:"$id"`
			Path      string `json:"path"`
			Digest    string `json:"schema_sha256"`
			Version   string `json:"version"`
			Lifecycle string `json:"registered_lifecycle"`
		} `json:"storage"`
	}
	if _, err := read(rules.SchemaConfig, &config); err != nil {
		return assets, err
	}
	seenIDs := map[string]bool{}
	for _, group := range rules.SchemaGroups {
		if len(config.Storage[group]) == 0 {
			return assets, fmt.Errorf("required storage schema group missing: %s", group)
		}
		for selector, entry := range config.Storage[group] {
			if !safePath(entry.Path) || !schemaRegistrationPath(group, selector, entry.Path, entry.Version, entry.Lifecycle) ||
				entry.ID == "" || entry.Version == "" || seenIDs[entry.ID] {
				return assets, fmt.Errorf("invalid schema registration %s/%s", group, selector)
			}
			seenIDs[entry.ID] = true
			name := path.Join(path.Dir(rules.SchemaConfig), entry.Path)
			var identity struct {
				ID string `json:"$id"`
			}
			raw, err := read(name, &identity)
			if err != nil {
				return assets, err
			}
			if identity.ID != entry.ID || (entry.Digest != "" && sha(bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))) != entry.Digest) {
				return assets, fmt.Errorf("schema identity or registered digest mismatch: %s", name)
			}
			if group == "profile" && entry.Lifecycle == "ACTIVE" {
				if assets.activeProfile != "" {
					return assets, fmt.Errorf("more than one active Profile registration")
				}
				assets.activeProfile = entry.Version
				assets.activeProfilePath = strings.TrimPrefix(name, rules.ProductPrefix)
			}
		}
	}
	if assets.activeProfile == "" {
		return assets, fmt.Errorf("active Profile registration is missing")
	}
	var index struct {
		Entries []engineEntry     `json:"official_engine_entries"`
		Schemas map[string]string `json:"engine_schema_refs"`
	}
	if _, err := read(rules.EngineIndex, &index); err != nil {
		return assets, err
	}
	for _, engine := range index.Entries {
		kind := strings.ToLower(engine.Kind)
		if !safePath(kind) || path.Base(kind) != kind || engine.ID == "" || engine.Version == "" || assets.engines[kind].ID != "" {
			return assets, fmt.Errorf("invalid or duplicate registered engine %s", engine.Kind)
		}
		assets.engines[kind] = engine
	}
	if len(assets.engines) == 0 {
		return assets, fmt.Errorf("official engine inventory is empty")
	}
	for _, reference := range index.Schemas {
		var document map[string]any
		if _, err := read(reference, &document); err != nil {
			return assets, err
		}
	}
	for _, reference := range rules.EngineRuntimeResources {
		var document map[string]any
		if _, err := read(reference, &document); err != nil {
			return assets, err
		}
	}
	var snapshot struct {
		Refs []struct {
			Path   string `json:"path"`
			Digest string `json:"sha256"`
		} `json:"source_refs"`
	}
	if _, err := read(rules.EnginePins, &snapshot); err != nil {
		return assets, err
	}
	for _, pin := range snapshot.Refs {
		var document map[string]any
		raw, err := read(pin.Path, &document)
		if err != nil {
			return assets, err
		}
		if sha(raw) != pin.Digest {
			return assets, fmt.Errorf("registered engine asset digest mismatch: %s", pin.Path)
		}
	}
	err := assets.loadCommonAssets(source, rules.CommonRegistry)
	return assets, err
}

func schemaRegistrationPath(group, selector, name, version, lifecycle string) bool {
	if group != "profile" {
		return strings.HasPrefix(name, "storage/")
	}
	if selector == "ptsip.project-profile" {
		return lifecycle == "ACTIVE" && name == "storage/profile/project-profile.schema.json"
	}
	return lifecycle == "DEPRECATED" && path.Dir(name) == "history/profile" &&
		path.Base(name) == "project-profile-"+version+".schema.json"
}

func (assets *registeredAssets) loadCommonAssets(source gitSource, registry string) error {
	if !strings.HasPrefix(registry, assets.productPrefix) {
		return fmt.Errorf("common-contract registry outside product root: %s", registry)
	}
	type resource struct {
		Path   string `json:"resource"`
		Digest string `json:"sha256"`
	}
	var common struct {
		Format      string     `json:"format"`
		Revision    string     `json:"revision"`
		Contracts   []resource `json:"contracts"`
		Diagnostics []resource `json:"diagnostics"`
	}
	registryBytes, err := source.decode(registry, &common)
	if err != nil {
		return err
	}
	if common.Format != "ptsip-common-contract-registry/v1" || common.Revision != "v2" || len(common.Contracts) == 0 || len(common.Diagnostics) == 0 {
		return fmt.Errorf("common-contract registry must declare v2 contracts and diagnostics: %s", registry)
	}
	assets.commonRegistryDigest = sha(registryBytes)
	assets.digests[registry] = assets.commonRegistryDigest
	assets.exactDigestPaths = map[string]bool{registry: true}
	for _, row := range append(common.Contracts, common.Diagnostics...) {
		if !safePath(row.Path) || !(strings.HasPrefix(row.Path, "schemas/policy/") || strings.HasPrefix(row.Path, "schemas/plan/")) {
			return fmt.Errorf("invalid common-contract resource: %s", row.Path)
		}
		name := assets.productPrefix + row.Path
		if assets.exactDigestPaths[name] {
			if assets.digests[name] != row.Digest {
				return fmt.Errorf("conflicting common-contract resource digests: %s", row.Path)
			}
			continue
		}
		var document map[string]any
		raw, err := source.decode(name, &document)
		if err != nil {
			return err
		}
		if document == nil || sha(raw) != row.Digest {
			return fmt.Errorf("common-contract resource digest mismatch: %s", row.Path)
		}
		assets.digests[name], assets.exactDigestPaths[name] = row.Digest, true
	}
	return nil
}

// prebuildProblems observes the exact committed frontend rather than requiring
// a legacy index-selected file. The existing frontend remains supported while
// D02 (build interface) is held; only a safe product/build-local module may be
// selected, and no code is executed here.
func prebuildProblems(source gitSource) []string {
	metadata, err := source.read("pyproject.toml")
	if err != nil {
		return []string{err.Error()}
	}
	var frontend struct {
		BuildSystem struct {
			Backend string   `toml:"build-backend"`
			Paths   []string `toml:"backend-path"`
		} `toml:"build-system"`
	}
	if err := toml.Unmarshal(metadata, &frontend); err != nil {
		return []string{"invalid Wheel frontend declaration: " + err.Error()}
	}
	backend := frontend.BuildSystem.Backend
	parts := strings.Split(backend, ".")
	if backend == "" || len(frontend.BuildSystem.Paths) != 1 {
		return []string{"Wheel frontend requires one local backend declaration"}
	}
	for _, part := range parts {
		if !safePath(part) || strings.ContainsAny(part, "/. ") {
			return []string{"unsafe Wheel frontend backend"}
		}
	}
	root := frontend.BuildSystem.Paths[0]
	if !safePath(root) || (root != "src/build" && !strings.HasPrefix(root, productSourceRoot)) {
		return []string{"wheel input outside the product and build roots: " + root}
	}
	member := path.Join(root, strings.Join(parts, "/")+".py")
	if _, err := source.read(member); err != nil {
		return []string{err.Error()}
	}
	return nil
}
