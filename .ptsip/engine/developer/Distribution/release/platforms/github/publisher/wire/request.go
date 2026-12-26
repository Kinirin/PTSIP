// Package wire constructs GitHub release API requests without credentials or execution.
package wire

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var assetName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*\.zip$`)

// AssetRequest prepares an upload to an already resolved release ID. Resolving
// the release/tag/source and authorizing execution remain publisher obligations.
// The caller supplies the independently measured size and digest, not a path.
func AssetRequest(ctx context.Context, releaseID int64, apiVersion, name, digest string, size int64, source io.Reader) (*http.Request, error) {
	if releaseID <= 0 || !assetName.MatchString(name) || size <= 0 || size >= 2<<30 || source == nil {
		return nil, fmt.Errorf("invalid GitHub asset coordinates")
	}
	if _, err := time.Parse("2006-01-02", apiVersion); err != nil {
		return nil, fmt.Errorf("invalid GitHub API version")
	}
	raw, err := io.ReadAll(io.LimitReader(source, size+1))
	if err != nil || int64(len(raw)) != size {
		return nil, fmt.Errorf("GitHub asset size mismatch")
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != digest {
		return nil, fmt.Errorf("GitHub asset digest mismatch")
	}
	u := url.URL{Scheme: "https", Host: "uploads.github.com", Path: "/repos/Kinirin/PTSIP/releases/" + strconv.FormatInt(releaseID, 10) + "/assets", RawQuery: url.Values{"name": {name}}.Encode()}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/zip")
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	return req, nil
}

// CheckAssetResponse validates provider facts, not publication authority or history.
func CheckAssetResponse(status int, expectedName, expectedDigest string, expectedSize int64, name, digest string, size int64, state string) error {
	if status != http.StatusCreated || name != expectedName || size != expectedSize || state != "uploaded" || digest != "sha256:"+expectedDigest || strings.TrimSpace(expectedDigest) == "" {
		return fmt.Errorf("GitHub asset response not verified")
	}
	return nil
}
