package build

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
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
		if err := writeDeflated(archive, header, member.Data); err != nil {
			return err
		}
	}
	return archive.Close()
}

// writeDeflated records one regular member without a ZIP data descriptor.
// archive/zip's Writer.CreateHeader streams entries and always sets flag bit 3
// (0x08), which PyPI rejects; CreateRaw receives the already compressed bytes
// and writes the CRC and sizes into the local header when that bit is clear.
func writeDeflated(archive *zip.Writer, header *zip.FileHeader, data []byte) error {
	var compressed bytes.Buffer
	deflater, err := flate.NewWriter(&compressed, 5)
	if err != nil {
		return err
	}
	if _, err = deflater.Write(data); err != nil {
		deflater.Close()
		return err
	}
	if err = deflater.Close(); err != nil {
		return err
	}
	header.Method = zip.Deflate
	header.Flags &^= 0x08
	if zipNameRequiresUTF8(header.Name) {
		header.Flags |= 0x800
	}
	header.CRC32 = crc32.ChecksumIEEE(data)
	header.CompressedSize64 = uint64(compressed.Len())
	header.UncompressedSize64 = uint64(len(data))
	header.CreatorVersion = header.CreatorVersion&0xff00 | 20
	header.ReaderVersion = 20
	if !header.Modified.IsZero() {
		// Match CreateHeader's extended timestamp extra field so timestamps
		// survive in both the local and central headers.
		var extra [9]byte
		binary.LittleEndian.PutUint16(extra[0:2], 0x5455)
		binary.LittleEndian.PutUint16(extra[2:4], 5)
		extra[4] = 1
		binary.LittleEndian.PutUint32(extra[5:9], uint32(header.Modified.Unix()))
		header.Extra = append(header.Extra, extra[:]...)
	}
	writer, err := archive.CreateRaw(header)
	if err != nil {
		return err
	}
	_, err = writer.Write(compressed.Bytes())
	return err
}

func zipNameRequiresUTF8(name string) bool {
	for _, r := range name {
		if r < 0x20 || r > 0x7d || r == '\\' {
			return utf8.ValidString(name)
		}
	}
	return false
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
