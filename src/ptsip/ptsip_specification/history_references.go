package specification

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"net/url"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
	"github.com/santhosh-tekuri/jsonschema/v6"
)

// HistoryResourceReader supplies a resource from a verified publication or its
// exact historical view. The release owner must bind the reader to that view.
type HistoryResourceReader func(context.Context, Publication, string) ([]byte, error)

var historyAnchorName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_.-]*$`)

// FileAnchorHistoryVerifier compares exact repository-relative file and anchor
// targets. legacy handles ID-based, dynamic and otherwise unsupported references
// using the owning resolver. Missing owner verification rejects those references.
func FileAnchorHistoryVerifier(readPublished, readHistorical HistoryResourceReader, legacy HistoryReferenceVerifier) HistoryReferenceVerifier {
	return func(ctx context.Context, record HistoryRecord, published, archived []byte) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if readPublished == nil || readHistorical == nil {
			return errors.New("exact published and historical resource readers required")
		}
		if !source.Relative(record.SourcePath) || !source.Relative(record.ArchivePath) || !strings.HasPrefix(record.ArchivePath, historyRoot+"/") {
			return errors.New("invalid published or archive resource path")
		}
		original, err := jsondoc.Decode(published)
		if err != nil {
			return err
		}
		history, err := jsondoc.Decode(archived)
		if err != nil {
			return err
		}
		before, after := source.Object(original), source.Object(history)
		identity := "$id"
		if _, exists := before[identity]; !exists {
			identity = "contract_id"
		}
		if record.OriginalID == "" || record.ArchiveID == "" || before[identity] != record.OriginalID || after[identity] != record.ArchiveID ||
			digestHistory(published) != record.OriginalSHA || digestHistory(archived) != record.ArchiveSHA {
			return errors.New("reference verification documents differ from the archive record")
		}
		before[identity] = record.ArchiveID
		if !reflect.DeepEqual(before, after) {
			return errors.New("archived contract differs beyond the root identity")
		}
		files := map[string]bool{}
		delegated := collectHistoryFileAnchors(after, true, false, files)
		for _, ref := range slices.Sorted(maps.Keys(files)) {
			if err := ctx.Err(); err != nil {
				return err
			}
			parsed, _ := url.Parse(ref)
			sourceTarget, err := historyReferencePath(record.SourcePath, parsed.Path)
			if err != nil {
				return err
			}
			historyTarget, err := historyReferencePath(record.ArchivePath, parsed.Path)
			if err != nil {
				return err
			}
			if sourceTarget != historyTarget {
				return fmt.Errorf("reference %q resolves to different files: %s and %s", ref, sourceTarget, historyTarget)
			}
			if err := verifyHistoryAnchor(ctx, record.Publication, sourceTarget, parsed.Fragment, readPublished, readHistorical); err != nil {
				return err
			}
		}
		if delegated {
			if legacy == nil {
				return errors.New("archive contains references requiring an owner resolver")
			}
			return legacy(ctx, record, published, archived)
		}
		return nil
	}
}

func collectHistoryFileAnchors(value any, root, inheritedScope bool, files map[string]bool) bool {
	delegated := false
	switch node := value.(type) {
	case map[string]any:
		_, nestedID := node["$id"].(string)
		inheritedScope = inheritedScope || (!root && nestedID)
		for key, child := range node {
			reference, stringValue := child.(string)
			switch key {
			case "$ref":
				if stringValue {
					if !inheritedScope && strings.HasPrefix(reference, "#") {
						continue
					}
					if !inheritedScope && isHistoryFileAnchor(reference) {
						files[reference] = true
					} else {
						delegated = true
					}
				}
			case "$dynamicRef", "$recursiveRef":
				delegated = delegated || stringValue
			}
			if collectHistoryFileAnchors(child, false, inheritedScope, files) {
				delegated = true
			}
		}
	case []any:
		for _, child := range node {
			if collectHistoryFileAnchors(child, false, inheritedScope, files) {
				delegated = true
			}
		}
	}
	return delegated
}

func isHistoryFileAnchor(ref string) bool {
	parsed, err := url.Parse(ref)
	return err == nil && parsed.Scheme == "" && parsed.Host == "" && parsed.User == nil && parsed.RawPath == "" &&
		parsed.RawQuery == "" && !parsed.ForceQuery && parsed.RawFragment == "" && !strings.ContainsAny(ref, "%\\\r\n\t ") &&
		strings.HasSuffix(parsed.Path, ".json") && !path.IsAbs(parsed.Path) && historyAnchorName.MatchString(parsed.Fragment)
}

func historyReferencePath(base, relative string) (string, error) {
	resolved := path.Join(path.Dir(base), relative)
	if !source.Relative(resolved) || !filepath.IsLocal(filepath.FromSlash(resolved)) {
		return "", fmt.Errorf("reference %q escapes the repository view", relative)
	}
	return resolved, nil
}

type unavailableHistoryResource struct{}

func (unavailableHistoryResource) Load(location string) (any, error) {
	return nil, fmt.Errorf("unverified external schema dependency %s", location)
}

func verifyHistoryAnchor(ctx context.Context, publication Publication, name, anchor string, readPublished, readHistorical HistoryResourceReader) error {
	before, err := readPublished(ctx, publication, name)
	if err != nil {
		return fmt.Errorf("read published reference target %s: %w", name, err)
	}
	after, err := readHistorical(ctx, publication, name)
	if err != nil {
		return fmt.Errorf("read historical reference target %s: %w", name, err)
	}
	if !bytes.Equal(before, after) {
		return fmt.Errorf("reference target %s changed between publication and history", name)
	}
	target, err := jsondoc.Decode(after)
	if err != nil {
		return fmt.Errorf("invalid anchor target %s: %w", name, err)
	}
	// Use a fixed retrieval URI for JSON Schema anchor resolution. The compiler
	// cannot read other files or access the network when resolving this target.
	location := (&url.URL{Scheme: "https", Host: "ptsip-history.invalid", Path: "/" + name}).String()
	compiler := jsonschema.NewCompiler()
	compiler.DefaultDraft(jsonschema.Draft2020)
	compiler.UseLoader(unavailableHistoryResource{})
	if err := compiler.AddResource(location, target); err != nil {
		return fmt.Errorf("invalid anchor target %s: %w", name, err)
	}
	if _, err := compiler.Compile(location + "#" + anchor); err != nil {
		return fmt.Errorf("resolve exact anchor %s#%s: %w", name, anchor, err)
	}
	return nil
}
