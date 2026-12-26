package wire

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
)

var tagPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
var commitPattern = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ReleaseLookup constructs only a read request. A tag is not proof of source.
func ReleaseLookup(ctx context.Context, version, tag string) (*http.Request, error) {
	if !tagPattern.MatchString(tag) {
		return nil, fmt.Errorf("invalid release tag")
	}
	if _, err := time.Parse("2006-01-02", version); err != nil {
		return nil, fmt.Errorf("invalid API version")
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/repos/Kinirin/PTSIP/releases/tags/"+url.PathEscape(tag), nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("Accept", "application/vnd.github+json")
	r.Header.Set("X-GitHub-Api-Version", version)
	return r, nil
}

// ResolveRelease checks the release response against separately observed tag
// commit identity. It does not resolve tags, authenticate evidence or authorize writes.
func ResolveRelease(status int, body io.Reader, tag, expectedCommit, observedTagCommit string) (int64, error) {
	if status != http.StatusOK || body == nil || !tagPattern.MatchString(tag) || !commitPattern.MatchString(expectedCommit) || expectedCommit != observedTagCommit {
		return 0, fmt.Errorf("release identity unresolved")
	}
	raw, err := io.ReadAll(io.LimitReader(body, 1<<20+1))
	if err != nil || len(raw) > 1<<20 {
		return 0, fmt.Errorf("release response exceeds bound or unreadable")
	}
	var v struct {
		ID     int64  `json:"id"`
		Tag    string `json:"tag_name"`
		Draft  *bool  `json:"draft"`
		Upload string `json:"upload_url"`
	}
	if json.Unmarshal(raw, &v) != nil || v.ID <= 0 || v.Tag != tag || v.Draft == nil || *v.Draft {
		return 0, fmt.Errorf("release response mismatch")
	}
	expected := fmt.Sprintf("https://uploads.github.com/repos/Kinirin/PTSIP/releases/%d/assets{?name,label}", v.ID)
	if strings.TrimSpace(v.Upload) != expected {
		return 0, fmt.Errorf("release upload endpoint mismatch")
	}
	return v.ID, nil
}
