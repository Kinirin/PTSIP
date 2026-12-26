// Package wire constructs PyPI legacy upload requests without credentials or execution.
package wire

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
)

var wheelName = regexp.MustCompile(`^ptsip-[A-Za-z0-9_.+]+-[A-Za-z0-9_.]+-[A-Za-z0-9_.]+-[A-Za-z0-9_.]+\.whl$`)

// WheelRequest prepares the PTSIP-only API-token upload wire format. No token
// is resolved or attached. The caller must separately authorize execution.
// Metadata is read from the same checked wheel, not caller-supplied metadata.
func WheelRequest(ctx context.Context, index, name, version, digest string, size int64, source io.Reader) (*http.Request, error) {
	if index != "pypi" || !wheelName.MatchString(name) || version == "" || size <= 0 || size >= 2<<30 || source == nil {
		return nil, fmt.Errorf("invalid PyPI wheel coordinates")
	}
	raw, err := io.ReadAll(io.LimitReader(source, size+1))
	if err != nil || int64(len(raw)) != size {
		return nil, fmt.Errorf("PyPI wheel size mismatch")
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("PyPI wheel digest mismatch")
	}
	zr, err := zip.NewReader(bytes.NewReader(raw), size)
	if err != nil {
		return nil, fmt.Errorf("invalid wheel ZIP")
	}
	var metadata []byte
	count := 0
	for _, f := range zr.File {
		if strings.HasSuffix(f.Name, ".dist-info/METADATA") && strings.Count(f.Name, "/") == 1 {
			count++
			if f.UncompressedSize64 > 1<<20 {
				return nil, fmt.Errorf("wheel metadata too large")
			}
			r, e := f.Open()
			if e != nil {
				return nil, e
			}
			metadata, e = io.ReadAll(io.LimitReader(r, 1<<20+1))
			ce := r.Close()
			if e != nil || ce != nil || len(metadata) > 1<<20 {
				return nil, fmt.Errorf("wheel metadata unreadable")
			}
		}
	}
	if count != 1 {
		return nil, fmt.Errorf("wheel metadata identity ambiguous")
	}
	msg, err := mail.ReadMessage(bytes.NewReader(metadata))
	if err != nil {
		return nil, fmt.Errorf("invalid wheel metadata")
	}
	if !strings.EqualFold(msg.Header.Get("Name"), "PTSIP") || msg.Header.Get("Version") != version || msg.Header.Get("Metadata-Version") == "" || !strings.HasPrefix(name, "ptsip-"+version+"-") {
		return nil, fmt.Errorf("wheel metadata identity mismatch")
	}
	description, err := io.ReadAll(msg.Body)
	if err != nil {
		return nil, fmt.Errorf("invalid wheel description")
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	fields := [][2]string{{":action", "file_upload"}, {"protocol_version", "1"}, {"name", msg.Header.Get("Name")}, {"version", version}, {"metadata_version", msg.Header.Get("Metadata-Version")}, {"filetype", "bdist_wheel"}, {"pyversion", strings.Split(name, "-")[2]}, {"sha256_digest", digest}}
	// Preserve supported core metadata fields from the wheel itself.
	for _, pair := range [][2]string{{"Summary", "summary"}, {"Author", "author"}, {"Author-email", "author_email"}, {"Maintainer", "maintainer"}, {"Maintainer-email", "maintainer_email"}, {"License", "license"}, {"Home-page", "home_page"}, {"Keywords", "keywords"}, {"Requires-Python", "requires_python"}, {"Description-Content-Type", "description_content_type"}, {"Classifier", "classifiers"}, {"Requires-Dist", "requires_dist"}, {"Provides-Extra", "provides_extra"}, {"Project-URL", "project_urls"}} {
		for _, value := range msg.Header[http.CanonicalHeaderKey(pair[0])] {
			fields = append(fields, [2]string{pair[1], value})
		}
	}
	if len(description) > 0 {
		fields = append(fields, [2]string{"description", string(description)})
	}
	for _, kv := range fields {
		if err = w.WriteField(kv[0], kv[1]); err != nil {
			return nil, err
		}
	}
	part, err := w.CreateFormFile("content", name)
	if err != nil {
		return nil, err
	}
	if _, err = part.Write(raw); err != nil {
		return nil, err
	}
	if err = w.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://upload.pypi.org/legacy/", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	return req, nil
}

// CheckUploadResponse only recognizes the upload endpoint's successful response;
// actual published-wheel observation remains a separate obligation.
func CheckUploadResponse(status int) error {
	if status != http.StatusOK {
		return fmt.Errorf("PyPI upload response not successful")
	}
	return nil
}
