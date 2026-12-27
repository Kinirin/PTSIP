package router_test

// GitHub publisher wire tests, relocated from the Agent 2 Transport-01 and
// Transport-02 candidate test files into developer/tests so that no Go test
// file lives under .ptsip (developer test location policy). Only the package
// is imported; the exercised behavior is unchanged.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"

	githubwire "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher/wire"
)

func TestGitHubPublisherAssetWire(t *testing.T) {
	b := []byte("exact ZIP fixture")
	d := fmt.Sprintf("%x", sha256.Sum256(b))
	r, e := githubwire.AssetRequest(context.Background(), 42, "2022-11-28", "ptsip.zip", d, int64(len(b)), bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	got, _ := io.ReadAll(r.Body)
	if !bytes.Equal(got, b) || r.URL.String() != "https://uploads.github.com/repos/Kinirin/PTSIP/releases/42/assets?name=ptsip.zip" || r.Method != "POST" || r.Header.Get("Authorization") != "" || r.ContentLength != int64(len(b)) {
		t.Fatal("wire mismatch")
	}
	for _, v := range []struct {
		name    string
		id      int64
		digest  string
		size    int64
		version string
	}{{"../x.zip", 42, d, int64(len(b)), "2022-11-28"}, {"x.whl", 42, d, int64(len(b)), "2022-11-28"}, {"x.zip", 0, d, int64(len(b)), "2022-11-28"}, {"x.zip", 42, "bad", int64(len(b)), "2022-11-28"}, {"x.zip", 42, d, 1, "2022-11-28"}, {"x.zip", 42, d, int64(len(b)), "bad"}} {
		t.Run(fmt.Sprint(v), func(t *testing.T) {
			if _, e := githubwire.AssetRequest(context.Background(), v.id, v.version, v.name, v.digest, v.size, bytes.NewReader(b)); e == nil {
				t.Fatal("accepted invalid input")
			}
		})
	}
}

func TestGitHubPublisherAssetResponse(t *testing.T) {
	if e := githubwire.CheckAssetResponse(201, "a.zip", "abc", 3, "a.zip", "sha256:abc", 3, "uploaded"); e != nil {
		t.Fatal(e)
	}
	for _, status := range []int{200, 302, 401, 422, 500} {
		if githubwire.CheckAssetResponse(status, "a.zip", "abc", 3, "a.zip", "sha256:abc", 3, "uploaded") == nil {
			t.Fatal(status)
		}
	}
	if githubwire.CheckAssetResponse(201, "a.zip", "abc", 3, "a.zip", "sha256:bad", 3, "uploaded") == nil {
		t.Fatal("wrong digest")
	}
}

func TestGitHubPublisherReleaseLookup(t *testing.T) {
	r, e := githubwire.ReleaseLookup(context.Background(), "2022-11-28", "v0.3.8")
	if e != nil || r.Method != "GET" || r.URL.String() != "https://api.github.com/repos/Kinirin/PTSIP/releases/tags/v0.3.8" {
		t.Fatal(r, e)
	}
	if _, e = githubwire.ReleaseLookup(context.Background(), "2022-11-28", "../bad"); e == nil {
		t.Fatal("bad tag accepted")
	}
}

func TestGitHubPublisherResolveRelease(t *testing.T) {
	s := strings.Repeat("a", 40)
	raw := `{"id":42,"tag_name":"v0.3.8","draft":false,"upload_url":"https://uploads.github.com/repos/Kinirin/PTSIP/releases/42/assets{?name,label}"}`
	id, e := githubwire.ResolveRelease(200, strings.NewReader(raw), "v0.3.8", s, s)
	if e != nil || id != 42 {
		t.Fatal(id, e)
	}
	for _, c := range []struct {
		body, commit string
		status       int
	}{{raw, strings.Repeat("b", 40), 200}, {raw, s, 404}, {strings.Replace(raw, "false", "true", 1), s, 200}, {strings.Replace(raw, "uploads.github.com", "evil.example", 1), s, 200}, {strings.Repeat("x", 1<<20+1), s, 200}} {
		if _, e := githubwire.ResolveRelease(c.status, strings.NewReader(c.body), "v0.3.8", s, c.commit); e == nil {
			t.Fatal("invalid release accepted")
		}
	}
}
