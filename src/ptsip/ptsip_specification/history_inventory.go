package specification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/versionsource"
)

// RegisteredPublicationResources reads the current contract owners at one
// exact source revision for use as the PublishedWheelVerifier inventory.
// The supplied reader must retrieve the file from that immutable revision.
func RegisteredPublicationResources(ctx context.Context, revision string, readSource func(context.Context, string, string) ([]byte, error)) ([]PublishedResource, error) {
	if readSource == nil || !publicationSHA.MatchString(revision) {
		return nil, errors.New("exact revision and source reader required for publication inventory")
	}
	read := func(name string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !source.Relative(name) || !filepath.IsLocal(filepath.FromSlash(name)) {
			return nil, fmt.Errorf("unsafe registered source path %q", name)
		}
		body, err := readSource(ctx, revision, name)
		if err != nil {
			return nil, fmt.Errorf("read %s at %s: %w", name, revision, err)
		}
		return body, nil
	}
	versionBody, err := read("src/VERSION")
	if err != nil {
		return nil, err
	}
	versions, err := versionsource.Parse(versionBody)
	if err != nil {
		return nil, err
	}
	catalog, err := read("src/ptsip/schemas/config.json")
	if err != nil {
		return nil, err
	}
	manifest, err := read("src/ptsip/common_contract/registry/manifest.json")
	if err != nil {
		return nil, err
	}
	schemas, err := registeredSchemas(versions, catalog, manifest)
	if err != nil {
		return nil, err
	}
	resources := make([]PublishedResource, 0, len(schemas)+len(versions.Engines))
	for _, key := range slices.Sorted(maps.Keys(schemas)) {
		entry := schemas[key]
		if !source.Relative(entry.Path) || strings.HasPrefix(entry.Path, "history/") {
			return nil, fmt.Errorf("invalid current schema resource for %s: %s", key, entry.Path)
		}
		name := "src/ptsip/schemas/" + entry.Path
		body, err := read(name)
		if err != nil {
			return nil, err
		}
		if _, err := verifyRegisteredSchema(key, entry, body); err != nil {
			return nil, fmt.Errorf("verify registered publication schema %s: %w", name, err)
		}
		resources = append(resources, PublishedResource{
			Key: key, Domain: entry.domain, ID: entry.ID, Version: entry.Version,
			SourcePath: name, WheelPath: strings.TrimPrefix(name, "src/"),
		})
	}
	engines, err := registeredPublicationEngines(versions.Engines, read)
	if err != nil {
		return nil, err
	}
	resources = append(resources, engines...)
	if _, err := RegisteredHistoryTargets(resources); err != nil {
		return nil, err
	}
	return resources, nil
}

type publicationEngineEntry struct {
	Kind       string `json:"kind"`
	ID         string `json:"engine_id"`
	Version    string `json:"version"`
	Manifest   string `json:"manifest_ref"`
	Capability string `json:"capability_id"`
	Contract   string `json:"contract_ref"`
}

func registeredPublicationEngines(versions map[string]string, read func(string) ([]byte, error)) ([]PublishedResource, error) {
	var index struct {
		Schema    string                   `json:"schema_version"`
		Authority string                   `json:"authority_role"`
		Entries   []publicationEngineEntry `json:"official_engine_entries"`
	}
	if err := readPublicationJSON(read, "src/ptsip/engines/index.json", &index); err != nil {
		return nil, err
	}
	if index.Schema != "ptsip-official-engine-index/v1" || index.Authority != "REGISTERED_OFFICIAL_ENGINE_CONTRACT_ROUTE" || len(index.Entries) != len(versions) {
		return nil, errors.New("incomplete official publication engine inventory")
	}
	byEngine := make(map[string]publicationEngineEntry, len(versions))
	engineIDs := make(map[string]bool, len(versions))
	for _, entry := range index.Entries {
		kind := strings.ToLower(entry.Kind)
		if entry.Kind != strings.ToUpper(kind) || versions[kind] == "" || versions[kind] != entry.Version ||
			byEngine[kind].ID != "" || !absoluteContractID(entry.ID) || engineIDs[entry.ID] {
			return nil, fmt.Errorf("invalid or ambiguous official engine publication entry %q", entry.Kind)
		}
		byEngine[kind], engineIDs[entry.ID] = entry, true
	}
	resources := make([]PublishedResource, 0, len(versions))
	for _, kind := range slices.Sorted(maps.Keys(byEngine)) {
		resource, err := registeredPublicationCapability("engines/"+kind, byEngine[kind], read)
		if err != nil {
			return nil, err
		}
		resources = append(resources, resource)
	}
	return resources, nil
}

func registeredPublicationCapability(domain string, owner publicationEngineEntry, read func(string) ([]byte, error)) (PublishedResource, error) {
	var manifest struct {
		ID           string `json:"engine_id"`
		Origin       string `json:"origin"`
		Version      string `json:"implementation_version"`
		Capabilities []struct {
			ID      string `json:"id"`
			Version string `json:"version"`
			Path    string `json:"path"`
			SHA256  string `json:"sha256"`
		} `json:"capabilities"`
	}
	if err := readPublicationJSON(read, owner.Manifest, &manifest); err != nil {
		return PublishedResource{}, err
	}
	if manifest.ID != owner.ID || manifest.Version != owner.Version || manifest.Origin != "OFFICIAL" {
		return PublishedResource{}, fmt.Errorf("official engine manifest differs for %s", domain)
	}
	var resource PublishedResource
	var digest string
	for _, registration := range manifest.Capabilities {
		if registration.ID != owner.Capability && registration.Path != owner.Contract {
			continue
		}
		if resource.Key != "" || registration.ID != owner.Capability || registration.Path != owner.Contract || !contractSHA.MatchString(registration.SHA256) {
			return PublishedResource{}, fmt.Errorf("invalid or ambiguous capability registration for %s", domain)
		}
		resource = PublishedResource{
			Key: domain, Domain: domain, ID: registration.ID, Version: registration.Version,
			SourcePath: registration.Path, WheelPath: strings.TrimPrefix(registration.Path, "src/"),
		}
		digest = registration.SHA256
	}
	if resource.Key == "" || !strings.HasPrefix(resource.SourcePath, "src/ptsip/") {
		return PublishedResource{}, fmt.Errorf("published capability path mapping unresolved for %s", domain)
	}
	body, err := read(resource.SourcePath)
	if err != nil {
		return PublishedResource{}, err
	}
	value, err := jsondoc.Decode(body)
	contract := source.Object(value)
	if err != nil || digestHistory(body) != digest || contract["engine_id"] != owner.ID || contract["semantic_owner"] != owner.Kind ||
		!publishedIdentity(PublishedContract{Domain: domain, ID: resource.ID, Version: resource.Version}, contract) {
		return PublishedResource{}, fmt.Errorf("official engine capability differs from registered evidence for %s", domain)
	}
	return resource, nil
}

func readPublicationJSON(read func(string) ([]byte, error), name string, output any) error {
	body, err := read(name)
	if err != nil {
		return err
	}
	if _, err := jsondoc.Decode(body); err != nil {
		return fmt.Errorf("invalid registered publication JSON %s: %w", name, err)
	}
	if err := json.Unmarshal(body, output); err != nil {
		return fmt.Errorf("invalid registered publication structure %s: %w", name, err)
	}
	return nil
}

// RegisteredHistoryTargets binds each published owner resource to its immutable
// archive and provenance leaves under the admitted domain directory mapping.
// The inventory must come from the current published revision.
func RegisteredHistoryTargets(resources []PublishedResource) (map[string]HistoryTarget, error) {
	directories, err := historyDirectories()
	if err != nil {
		return nil, err
	}
	if len(resources) == 0 {
		return nil, errors.New("registered publication inventory is empty")
	}
	targets := make(map[string]HistoryTarget, len(resources))
	identities, paths, inputs := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, item := range resources {
		input := strings.ToLower(item.SourcePath)
		if item.Key == "" || targets[item.Key].ArchivePath != "" || !absoluteContractID(item.ID) || identities[item.ID] || inputs[input] ||
			!contractSuffix.MatchString(item.Version) || !source.Relative(item.SourcePath) || !filepath.IsLocal(filepath.FromSlash(item.SourcePath)) ||
			!strings.HasPrefix(item.SourcePath, "src/ptsip/") || strings.HasPrefix(item.SourcePath, historyRoot+"/") ||
			item.WheelPath != strings.TrimPrefix(item.SourcePath, "src/") || !strings.HasSuffix(item.SourcePath, ".json") {
			return nil, fmt.Errorf("invalid or ambiguous exact publication resource %q", item.Key)
		}
		directory := directories[item.Domain]
		basename := strings.TrimSuffix(path.Base(item.SourcePath), ".json")
		stem := strings.TrimSuffix(basename, ".schema")
		extension := strings.TrimPrefix(basename, stem) + ".json"
		leaf := stem + "-" + item.Version
		target := HistoryTarget{
			ArchivePath: path.Join(directory, leaf+extension), EvidencePath: path.Join(directory, leaf+".evidence.json"),
		}
		archive, evidence := strings.ToLower(target.ArchivePath), strings.ToLower(target.EvidencePath)
		if stem == "" || !validHistoryTarget(directory, target) || paths[archive] || paths[evidence] || archive == evidence {
			return nil, fmt.Errorf("invalid or ambiguous history leaves for %s", item.Key)
		}
		targets[item.Key] = target
		paths[archive], paths[evidence], identities[item.ID], inputs[input] = true, true, true, true
	}
	return targets, nil
}

func absoluteContractID(id string) bool {
	parsed, err := url.Parse(id)
	return err == nil && parsed.IsAbs() && parsed.Fragment == ""
}
