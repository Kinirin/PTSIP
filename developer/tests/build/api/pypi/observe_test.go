package pypi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func client(t *testing.T, status int, metadata string) *query.Client {
	t.Helper()
	observer, err := query.New(pypi.QueryInput{APIBaseURL: "https://test.pypi.org"}, transportFunc(func(request *http.Request) (*http.Response, error) {
		if request.Method != http.MethodGet || request.URL.String() != "https://test.pypi.org/pypi/ptsip/0.3.8b5/json" ||
			request.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected PyPI request: %s %s", request.Method, request.URL)
		}
		return &http.Response{
			StatusCode: status, Header: http.Header{"Location": {"https://example.test/unapproved"}},
			Body: io.NopCloser(strings.NewReader(metadata)),
		}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	return observer
}

func TestPyPIReleaseReturnsFilesAndObservedDigestOnly(t *testing.T) {
	ctx := context.Background()
	metadata := `{"info":{"name":"PTSIP","version":"0.3.8b5"},"urls":[{"filename":"a.whl","packagetype":"bdist_wheel","size":1,"digests":{"sha256":"` + strings.Repeat("a", 64) + `"}},{"filename":"b.whl","packagetype":"bdist_wheel","size":2,"yanked":true}]}`
	result, err := client(t, 200, metadata).Release(ctx, "ptsip", "0.3.8b5")
	if err != nil || len(result.Files) != 2 || result.ObservedAt.IsZero() ||
		result.Files[0].Digests.SHA256 == nil || result.Files[1].Digests.SHA256 != nil ||
		result.Files[1].Yanked == nil || !*result.Files[1].Yanked {
		t.Fatalf("file facts were omitted or inferred: %+v %v", result, err)
	}
}

func TestPyPIObservationRejectsWrongIdentityAndMalformedDigest(t *testing.T) {
	for _, fixture := range []string{
		`{"info":{"name":"wrong","version":"0.3.8b5"},"urls":[]}`,
		`{"info":{"name":"PTSIP","version":"0.3.8"},"urls":[]}`,
		`{"info":{"name":"PTSIP","version":"0.3.8b5"},"urls":[{"filename":"a.whl","packagetype":"bdist_wheel","digests":{"sha256":"bad"}}]}`,
		`{"info":{"name":"PTSIP","version":"0.3.8b5"}}`,
	} {
		if _, err := client(t, 200, fixture).Release(context.Background(), "ptsip", "0.3.8b5"); err == nil {
			t.Fatalf("invalid PyPI response accepted: %s", fixture)
		}
	}
}

func TestPyPIUnavailableCannotBeClaimedAsPublished(t *testing.T) {
	for _, status := range []int{http.StatusNotFound, http.StatusFound, http.StatusServiceUnavailable} {
		_, err := client(t, status, `{}`).Release(context.Background(), "ptsip", "0.3.8b5")
		var missing query.LookupFailure
		if !errors.As(err, &missing) || missing.HTTPStatus != status {
			t.Fatalf("expected PyPI-specific HTTP %d, got %v", status, err)
		}
	}
}

func TestPyPIPublishedWheelRejectsAmbiguousMetadataBeforeDownload(t *testing.T) {
	const filename = "ptsip-0.3.8b5-py3-none-win_amd64.whl"
	digest := wheelDigest([]byte("a"))
	valid := `{"info":{"name":"PTSIP","version":"0.3.8b5"},"urls":[{"filename":"` + filename +
		`","packagetype":"bdist_wheel","size":1,"url":"https://test-files.pythonhosted.org/packages/` + filename +
		`","digests":{"sha256":"` + digest + `"}}]}`
	for _, fields := range []struct{ name, field, duplicate string }{
		{"duplicate release file list", `"urls":`, `"urls":null,`},
		{"duplicate file size", `"size":`, `"size":2,`},
		{"duplicate file digest", `"sha256":`, `"sha256":"` + strings.Repeat("f", 64) + `",`},
	} {
		t.Run(fields.name, func(t *testing.T) {
			const origin = "https://test.pypi.org"
			raw := strings.Replace(valid, fields.field, fields.duplicate+fields.field, 1)
			downloads := 0
			observer, err := query.New(pypi.QueryInput{APIBaseURL: origin}, transportFunc(func(r *http.Request) (*http.Response, error) {
				if r.URL.Host == "test-files.pythonhosted.org" {
					downloads++
					return &http.Response{StatusCode: 200, ContentLength: 1, Body: io.NopCloser(strings.NewReader("a"))}, nil
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			got, err := observer.ObserveWheel(context.Background(), "PTSIP", "0.3.8b5", filename)
			if got != nil || err == nil || !strings.Contains(err.Error(), "DUPLICATE_MAPPING_KEY") || downloads != 0 {
				t.Fatalf("ambiguous metadata reached the wheel download: %q, %v, downloads=%d", got, err, downloads)
			}
		})
	}
}
