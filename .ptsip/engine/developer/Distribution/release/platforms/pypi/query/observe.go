// Package query reads PyPI JSON release metadata independently of other services.
package query

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

var (
	projectName    = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)
	nameSeparators = regexp.MustCompile(`[-_.]+`)
	versionName    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+!-]*$`)
	digestPattern  = regexp.MustCompile(`^[a-f0-9]{64}$`)
)

type Client struct {
	client http.Client
	base   string
}

func New(config pypi.QueryInput, transport http.RoundTripper) (*Client, error) {
	if config.APIBaseURL != "https://pypi.org" && config.APIBaseURL != "https://test.pypi.org" {
		return nil, fmt.Errorf("invalid PyPI JSON API origin")
	}
	client := http.Client{
		Transport: transport, Timeout: 15 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	return &Client{client: client, base: config.APIBaseURL}, nil
}

type LookupFailure struct {
	HTTPStatus int
}

func (e LookupFailure) Error() string {
	return fmt.Sprintf("PyPI release lookup returned HTTP %d", e.HTTPStatus)
}

type ReleaseInfo struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type FileDigests struct {
	SHA256 *string `json:"sha256"`
}

type DistributionFile struct {
	Name        string      `json:"filename"`
	PackageType string      `json:"packagetype"`
	Size        int64       `json:"size"`
	URL         string      `json:"url"`
	Yanked      *bool       `json:"yanked"`
	Digests     FileDigests `json:"digests"`
}

type Metadata struct {
	Info       ReleaseInfo        `json:"info"`
	Files      []DistributionFile `json:"urls"`
	ObservedAt time.Time          `json:"observed_at"`
}

func normalizedName(name string) string {
	return nameSeparators.ReplaceAllString(strings.ToLower(name), "-")
}

// Release returns the selected version's metadata without fetching or admitting files.
func (c *Client) Release(ctx context.Context, name, version string) (Metadata, error) {
	if !projectName.MatchString(name) || !versionName.MatchString(version) {
		return Metadata{}, fmt.Errorf("invalid PyPI project or version selection")
	}
	address := c.base + "/pypi/" + normalizedName(name) + "/" + url.PathEscape(version) + "/json"
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Metadata{}, err
	}
	request.Header.Set("Accept", "application/json")
	response, err := c.client.Do(request)
	if err != nil {
		return Metadata{}, fmt.Errorf("PyPI release lookup: %w", err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Metadata{}, LookupFailure{HTTPStatus: response.StatusCode}
	}
	const maxMetadata = 8 << 20
	raw, err := io.ReadAll(io.LimitReader(response.Body, maxMetadata+1))
	if err != nil {
		return Metadata{}, fmt.Errorf("read PyPI metadata: %w", err)
	}
	if len(raw) > maxMetadata {
		return Metadata{}, fmt.Errorf("PyPI metadata exceeds the supported size")
	}
	if _, err := jsondoc.Decode(raw); err != nil {
		return Metadata{}, fmt.Errorf("invalid PyPI metadata: %w", err)
	}
	var observed Metadata
	if err := json.Unmarshal(raw, &observed); err != nil {
		return Metadata{}, fmt.Errorf("invalid PyPI metadata: %w", err)
	}
	if normalizedName(observed.Info.Name) != normalizedName(name) || observed.Info.Version != version {
		return Metadata{}, fmt.Errorf("PyPI metadata differs from the requested project or version")
	}
	if observed.Files == nil {
		return Metadata{}, fmt.Errorf("PyPI metadata does not provide a distribution file list")
	}
	seen := make(map[string]bool, len(observed.Files))
	for _, file := range observed.Files {
		if file.Name == "" || file.PackageType == "" || file.Size < 0 || seen[file.Name] {
			return Metadata{}, fmt.Errorf("invalid PyPI distribution file record")
		}
		if file.Digests.SHA256 != nil && !digestPattern.MatchString(*file.Digests.SHA256) {
			return Metadata{}, fmt.Errorf("invalid PyPI distribution digest for %q", file.Name)
		}
		seen[file.Name] = true
	}
	observed.ObservedAt = time.Now().UTC()
	return observed, nil
}
