package releasecontroller

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestMAN038HistoryTransportRejectsMutationAndForeignEndpoints(t *testing.T) {
	for _, tc := range []struct{ method, url string }{
		{"POST", "https://api.github.com/repos/Kinirin/PTSIP/releases"},
		{"PATCH", "https://api.github.com/repos/Kinirin/PTSIP/releases/1"},
		{"DELETE", "https://api.github.com/repos/Kinirin/PTSIP/releases/1"},
		{"GET", "https://uploads.github.com/repos/Kinirin/PTSIP/releases/1"},
		{"GET", "https://api.github.com/repos/other/repo/releases"},
		{"GET", "http://api.github.com/repos/Kinirin/PTSIP/releases"},
	} {
		req, e := http.NewRequest(tc.method, tc.url, nil)
		if e != nil {
			t.Fatal(e)
		}
		resp, e := (historyGitHubReadTransport{root: t.TempDir()}).RoundTrip(req)
		if e == nil || resp != nil || !strings.Contains(e.Error(), "read-only") {
			t.Fatalf("forbidden request was not rejected before provider access: %v", e)
		}
	}
}
func TestMAN038HistoryTransportPreservesPaginationAndRejectsBadResponse(t *testing.T) {
	req, _ := http.NewRequest("GET", "https://api.github.com/repos/Kinirin/PTSIP/releases", nil)
	for _, nl := range []string{"\n", "\r\n"} {
		raw := []byte("HTTP/2.0 200 OK" + nl + "Content-Type: application/json" + nl + "Link: <https://api.github.com/repositories/1/releases?page=2>; rel=\"next\"" + nl + nl + "[]")
		resp, e := decodeHistoryGitHubReadResponse(req, raw)
		if e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		if e != nil || string(b) != "[]" || !strings.Contains(resp.Header.Get("Link"), "rel=\"next\"") {
			t.Fatalf("read identity lost: %s %v", b, e)
		}
	}
	for _, raw := range []string{"malformed", "HTTP/2.0 403 Forbidden\n\n{}", "HTTP/2.0 200 OK\ninvalid header\n\n[]"} {
		if resp, e := decodeHistoryGitHubReadResponse(req, []byte(raw)); resp != nil || e == nil {
			t.Fatalf("invalid provider response accepted: %s", raw)
		}
	}
}
