// Package contractfile provides local file and JSON Schema mechanics.
package contractfile

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/resolver"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/validator"
)

const maxConfigSize = 1 << 20

// RelativePath determines lexical repository containment. Resolution also
// checks filesystem aliases when reading a configuration or schema.
func RelativePath(relative string) bool {
	if relative == "." || !fs.ValidPath(relative) || !filepath.IsLocal(filepath.FromSlash(relative)) {
		return false
	}
	for _, segment := range strings.Split(relative, "/") {
		if strings.TrimSpace(segment) != segment || strings.ContainsAny(segment, "\\:#") ||
			strings.ContainsFunc(segment, func(c rune) bool { return c < 32 || c == 127 }) {
			return false
		}
	}
	return true
}

func Read(root, relative string) ([]byte, error) {
	if root == "" || !RelativePath(relative) {
		return nil, fmt.Errorf("explicit repository root and relative configuration path required")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	root, err = filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	name := filepath.Join(root, filepath.FromSlash(relative))
	resolved, err := filepath.EvalSymlinks(name)
	if err != nil {
		return nil, err
	}
	if resolved != name {
		return nil, fmt.Errorf("aliased configuration path %q", relative)
	}
	info, err := os.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("configuration path must be a regular file: %q", relative)
	}
	file, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, maxConfigSize+1))
	if err != nil {
		return nil, err
	}
	if len(raw) > maxConfigSize {
		return nil, fmt.Errorf("configuration exceeds the local decoding limit")
	}
	return raw, nil
}

// Decode validates a local config against the caller's own local schema.
func Decode(root, configPath, schemaPath string, target any) error {
	raw, err := Read(root, configPath)
	if err != nil {
		return err
	}
	value, err := jsondoc.Decode(raw)
	if err != nil {
		return err
	}
	schemaBytes, err := Read(root, schemaPath)
	if err != nil {
		return err
	}
	schema, err := jsondoc.Decode(schemaBytes)
	if err != nil {
		return err
	}
	document, ok := schema.(map[string]any)
	if !ok || document["$schema"] != validator.Draft {
		return fmt.Errorf("release configuration requires a Draft 2020-12 schema")
	}
	const uri = "urn:ptsip:local-release-config-schema"
	compiled, err := validator.Compile(resolver.Graph{Root: uri, Docs: map[string]map[string]any{uri: document}})
	if err != nil {
		return err
	}
	if err := compiled.Validate(value); err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}
