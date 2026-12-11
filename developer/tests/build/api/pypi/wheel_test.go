package pypi_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
)

func wheelDigest(body []byte) string { return fmt.Sprintf("%x", sha256.Sum256(body)) }

func publicationMetadata(version, filename, host string, body []byte) query.Metadata {
	digest := wheelDigest(body)
	return query.Metadata{
		Info: query.ReleaseInfo{Name: "PTSIP", Version: version},
		Files: []query.DistributionFile{{
			Name: filename, PackageType: "bdist_wheel", Size: int64(len(body)),
			URL: "https://" + host + "/packages/ab/cd/" + filename,
			Digests: query.FileDigests{SHA256: &digest},
		}},
	}
}

func wheelClient(t *testing.T, origin, version string, metadata query.Metadata, body []byte,
	downloadStatus int, downloadErr error, downloads *int,
) *query.Client {
	t.Helper()
	c, err := query.New(pypi.QueryInput{APIBaseURL: origin}, wheelTransport(t, origin, version, metadata, body, downloadStatus, downloadErr, downloads))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func wheelTransport(t *testing.T, origin, version string, metadata query.Metadata, body []byte,
	downloadStatus int, downloadErr error, downloads *int,
) transportFunc {
	t.Helper()
	return transportFunc(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Fatalf("unexpected authenticated or non-GET request: %s %s", r.Method, r.URL)
		}
		if r.URL.String() == origin+"/pypi/ptsip/"+version+"/json" {
			raw, err := json.Marshal(metadata)
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(raw))}, nil
		}
		(*downloads)++
		if len(metadata.Files) == 0 || r.URL.String() != metadata.Files[0].URL || r.Header.Get("Accept-Encoding") != "identity" {
			t.Fatalf("unexpected file request: %s", r.URL)
		}
		if downloadErr != nil {
			return nil, downloadErr
		}
		return &http.Response{
			StatusCode: downloadStatus, ContentLength: -1,
			Header: http.Header{"Location": {"https://example.test/redirect"}},
			Body: io.NopCloser(bytes.NewReader(body)),
		}, nil
	})
}

func TestPyPIPublishedWheelObservation(t *testing.T) {
	const version = "0.3.8b5"
	const filename = "ptsip-0.3.8b5-py3-none-win_amd64.whl"
	body := []byte("fixture wheel bytes")
	for _, index := range []struct{ origin, host string }{
		{"https://pypi.org", "files.pythonhosted.org"},
		{"https://test.pypi.org", "test-files.pythonhosted.org"},
	} {
		t.Run(index.host, func(t *testing.T) {
			downloads := 0
			c := wheelClient(t, index.origin, version, publicationMetadata(version, filename, index.host, body), body, 200, nil, &downloads)
			got, err := c.ObserveWheel(context.Background(), "PTSIP", version, filename)
			if err != nil || !bytes.Equal(got, body) || downloads != 1 {
				t.Fatalf("published bytes not observed: %q, %v, downloads=%d", got, err, downloads)
			}
		})
	}
}

func TestPyPIPublishedWheelObservationRejectsInvalidEvidence(t *testing.T) {
	const version = "0.3.8b5"
	const filename = "ptsip-0.3.8b5-py3-none-win_amd64.whl"
	body := []byte("fixture wheel bytes")
	for _, tc := range []struct {
		name string
		change func(*query.Metadata)
		downloadBody []byte
		status int
		downloadErr error
		wantDownloads int
	}{
		{name: "missing file", change: func(m *query.Metadata) { m.Files = []query.DistributionFile{} }},
		{name: "duplicate file", change: func(m *query.Metadata) { m.Files = append(m.Files, m.Files[0]) }},
		{name: "wrong package", change: func(m *query.Metadata) { m.Info.Name = "other" }},
		{name: "wrong version", change: func(m *query.Metadata) { m.Info.Version = "0.3.7" }},
		{name: "wrong file type", change: func(m *query.Metadata) { m.Files[0].PackageType = "sdist" }},
		{name: "missing digest", change: func(m *query.Metadata) { m.Files[0].Digests.SHA256 = nil }},
		{name: "invalid digest", change: func(m *query.Metadata) { invalid := "abc"; m.Files[0].Digests.SHA256 = &invalid }},
		{name: "digest mismatch", downloadBody: bytes.Repeat([]byte("x"), len(body)), wantDownloads: 1},
		{name: "truncated bytes", downloadBody: body[:len(body)-1], wantDownloads: 1},
		{name: "extra bytes", downloadBody: append(bytes.Clone(body), 'x'), wantDownloads: 1},
		{name: "missing size", change: func(m *query.Metadata) { m.Files[0].Size = 0 }},
		{name: "oversize", change: func(m *query.Metadata) { m.Files[0].Size = 1 << 40 }},
		{name: "download HTTP failure", status: 503, wantDownloads: 1},
		{name: "download network failure", downloadErr: errors.New("fixture network failure"), wantDownloads: 1},
		{name: "redirect", status: 302, wantDownloads: 1},
		{name: "other host", change: func(m *query.Metadata) { m.Files[0].URL = strings.Replace(m.Files[0].URL, "files.pythonhosted.org", "example.test", 1) }},
		{name: "wrong index host", change: func(m *query.Metadata) { m.Files[0].URL = strings.Replace(m.Files[0].URL, "files.pythonhosted.org", "test-files.pythonhosted.org", 1) }},
		{name: "http", change: func(m *query.Metadata) { m.Files[0].URL = strings.Replace(m.Files[0].URL, "https:", "http:", 1) }},
		{name: "userinfo", change: func(m *query.Metadata) { m.Files[0].URL = strings.Replace(m.Files[0].URL, "https://", "https://user@", 1) }},
		{name: "port", change: func(m *query.Metadata) { m.Files[0].URL = strings.Replace(m.Files[0].URL, ".org/", ".org:443/", 1) }},
		{name: "wrong filename URL", change: func(m *query.Metadata) { m.Files[0].URL += ".zip" }},
		{name: "path traversal", change: func(m *query.Metadata) { m.Files[0].URL = strings.Replace(m.Files[0].URL, "/ab/", "/../", 1) }},
		{name: "query string", change: func(m *query.Metadata) { m.Files[0].URL += "?next=other" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := publicationMetadata(version, filename, "files.pythonhosted.org", body)
			if tc.change != nil {
				tc.change(&m)
			}
			download := tc.downloadBody
			if download == nil {
				download = body
			}
			status := tc.status
			if status == 0 {
				status = 200
			}
			downloads := 0
			c := wheelClient(t, "https://pypi.org", version, m, download, status, tc.downloadErr, &downloads)
			got, err := c.ObserveWheel(context.Background(), "PTSIP", version, filename)
			if err == nil || got != nil || downloads != tc.wantDownloads {
				t.Fatalf("invalid evidence escaped: bytes=%q err=%v downloads=%d want=%d", got, err, downloads, tc.wantDownloads)
			}
		})
	}
	for _, name := range []string{"other-0.3.8b5-py3-none-win_amd64.whl", "ptsip-0.3.7-py3-none-win_amd64.whl",
		"../"+filename, "ptsip-0.3.8b5.whl", strings.Replace(filename, ".whl", ".zip", 1)} {
		downloads := 0
		c := wheelClient(t, "https://pypi.org", version, publicationMetadata(version, filename, "files.pythonhosted.org", body), body, 200, nil, &downloads)
		if got, err := c.ObserveWheel(context.Background(), "PTSIP", version, name); got != nil || err == nil || downloads != 0 {
			t.Fatalf("invalid selected filename accepted: %s", name)
		}
	}
}
