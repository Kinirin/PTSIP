package build

import (
	"archive/zip"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// WriteZIP renders product members with deterministic path ordering and modes.
// Platform owners determine package layout and the meaning of its contents.
func WriteZIP(out io.Writer, members Members) error {
	if len(members) == 0 {
		return errors.New("empty product archive")
	}
	archive := zip.NewWriter(out)
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(members)) {
		key := strings.ToLower(name)
		if !safePath(name) || strings.Contains(name, ":") || seen[key] {
			return fmt.Errorf("invalid or ambiguous archive member %q", name)
		}
		seen[key] = true
		member := members[name]
		header := &zip.FileHeader{Name: name, Method: zip.Deflate}
		if member.Executable {
			header.SetMode(0o755)
		} else {
			header.SetMode(0o644)
		}
		writer, err := archive.CreateHeader(header)
		if err != nil {
			return err
		}
		if _, err = writer.Write(member.Data); err != nil {
			return err
		}
	}
	return archive.Close()
}

// SaveZIP does not overwrite a previous build result. A failed output is
// removed; callers only receive the filename and digest after output closes.
func SaveZIP(dir, name string, members Members) (string, string, error) {
	if dir == "" || !safePath(name) || filepath.Base(name) != name || strings.Contains(name, ":") {
		return "", "", errors.New("explicit output directory and safe file name required")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", "", err
	}
	destination := filepath.Join(dir, name)
	file, err := os.OpenFile(destination, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", err
	}
	hasher := sha256.New()
	writeErr := WriteZIP(io.MultiWriter(file, hasher), members)
	if err := errors.Join(writeErr, file.Close()); err != nil {
		if removeErr := os.Remove(destination); removeErr != nil {
			err = errors.Join(err, removeErr)
		}
		return "", "", err
	}
	return destination, fmt.Sprintf("%x", hasher.Sum(nil)), nil
}
