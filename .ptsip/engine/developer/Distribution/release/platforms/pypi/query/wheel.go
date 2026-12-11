package query

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
)

var wheelTag = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)*$`)
var wheelBuildTag = regexp.MustCompile(`^[0-9][a-zA-Z0-9_]*$`)

// ObserveWheel retrieves one actual published wheel from the configured index.
// The returned bytes establish publication and digest/size consistency only,
// not a source revision or verification/installation authority.
func (c *Client) ObserveWheel(ctx context.Context, project, version, filename string) ([]byte, error) {
	if c == nil || !validPublishedFilename(project, version, filename) {
		return nil, fmt.Errorf("invalid published wheel filename or identity")
	}
	metadata, err := c.Release(ctx, project, version)
	if err != nil {
		return nil, err
	}
	var selected *DistributionFile
	for i := range metadata.Files {
		file := &metadata.Files[i]
		if file.Name != filename {
			continue
		}
		if selected != nil {
			return nil, fmt.Errorf("ambiguous published wheel")
		}
		selected = file
	}
	if selected == nil {
		return nil, fmt.Errorf("published wheel not found: %s", filename)
	}
	if selected.PackageType != "bdist_wheel" || selected.Digests.SHA256 == nil ||
		!digestPattern.MatchString(*selected.Digests.SHA256) {
		return nil, fmt.Errorf("published wheel type or digest is missing or invalid")
	}
	// Bound memory consumption of this byte-returning consumer; this is a
	// transport resource limit, not a publication eligibility rule.
	const maxWheelBytes = 512 << 20
	if selected.Size <= 0 || selected.Size > maxWheelBytes {
		return nil, fmt.Errorf("published wheel size is missing or outside download bounds")
	}
	if err := c.validateWheelURL(selected.URL, filename); err != nil {
		return nil, err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, selected.URL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Accept-Encoding", "identity")
	response, err := c.client.Do(request)
	if err != nil {
		return nil, fmt.Errorf("download published wheel: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("published wheel download returned HTTP %d", response.StatusCode)
	}
	if encoding := response.Header.Get("Content-Encoding"); encoding != "" && encoding != "identity" {
		return nil, fmt.Errorf("unexpected published wheel content encoding")
	}
	if response.ContentLength >= 0 && response.ContentLength != selected.Size {
		return nil, fmt.Errorf("published wheel response size differs from metadata")
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, selected.Size+1))
	if err != nil {
		return nil, fmt.Errorf("read published wheel: %w", err)
	}
	if int64(len(body)) != selected.Size {
		return nil, fmt.Errorf("published wheel byte size differs from metadata")
	}
	if fmt.Sprintf("%x", sha256.Sum256(body)) != *selected.Digests.SHA256 {
		return nil, fmt.Errorf("published wheel bytes differ from index digest")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return body, nil
}

func validPublishedFilename(project, version, filename string) bool {
	if !projectName.MatchString(project) || !versionName.MatchString(version) || !strings.HasSuffix(filename, ".whl") {
		return false
	}
	parts := strings.Split(strings.TrimSuffix(filename, ".whl"), "-")
	if len(parts) != 5 && len(parts) != 6 {
		return false
	}
	if parts[0] != strings.ReplaceAll(normalizedName(project), "-", "_") || parts[1] != version {
		return false
	}
	if len(parts) == 6 && !wheelBuildTag.MatchString(parts[2]) {
		return false
	}
	for _, tag := range parts[len(parts)-3:] {
		if !wheelTag.MatchString(tag) {
			return false
		}
	}
	return true
}

func (c *Client) validateWheelURL(raw, filename string) error {
	host := ""
	switch c.base {
	case "https://pypi.org":
		host = "files.pythonhosted.org"
	case "https://test.pypi.org":
		host = "test-files.pythonhosted.org"
	}
	u, err := url.Parse(raw)
	if err != nil || host == "" || u.Scheme != "https" || u.Host != host || u.User != nil ||
		u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" ||
		!strings.HasPrefix(u.Path, "/packages/") || path.Clean(u.Path) != u.Path || path.Base(u.Path) != filename ||
		strings.ContainsAny(u.Path, "\\:%") {
		return fmt.Errorf("published wheel download URL is outside the configured index file origin")
	}
	return nil
}
