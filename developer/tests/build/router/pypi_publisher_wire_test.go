package router_test

// PyPI publisher wire tests, relocated from the Agent 2 Transport-01 candidate
// test file into developer/tests so that no Go test file lives under .ptsip
// (developer test location policy). Only the package is imported; the
// exercised behavior is unchanged.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"testing"

	pypiwire "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher/wire"
)

func pypiWheelFixture(t *testing.T, project string) []byte {
	t.Helper()
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	f, e := z.Create("ptsip-0.3.8.dist-info/METADATA")
	if e != nil {
		t.Fatal(e)
	}
	fmt.Fprintf(f, "Metadata-Version: 2.1\nName: %s\nVersion: 0.3.8\n\n", project)
	if e = z.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestPyPIPublisherWheelWire(t *testing.T) {
	b := pypiWheelFixture(t, "PTSIP")
	d := fmt.Sprintf("%x", sha256.Sum256(b))
	name := "ptsip-0.3.8-py3-none-win_amd64.whl"
	r, e := pypiwire.WheelRequest(context.Background(), "pypi", name, "0.3.8", d, int64(len(b)), bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	if r.URL.String() != "https://upload.pypi.org/legacy/" || r.Method != "POST" || r.Header.Get("Authorization") != "" {
		t.Fatal("wrong request")
	}
	_, params, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil {
		t.Fatal(e)
	}
	m := multipart.NewReader(r.Body, params["boundary"])
	fields := map[string]string{}
	for {
		p, e := m.NextPart()
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
		raw, e := io.ReadAll(p)
		if e != nil {
			t.Fatal(e)
		}
		if p.FormName() == "content" {
			if p.FileName() != name || !bytes.Equal(raw, b) {
				t.Fatal("changed wheel")
			}
		}
		fields[p.FormName()] = string(raw)
	}
	if fields["content"] != string(b) || fields["sha256_digest"] != d || fields["name"] != "PTSIP" || fields["version"] != "0.3.8" || fields["filetype"] != "bdist_wheel" {
		t.Fatal("missing fields")
	}
}

func TestPyPIPublisherWheelReject(t *testing.T) {
	b := pypiWheelFixture(t, "PTSIP")
	d := fmt.Sprintf("%x", sha256.Sum256(b))
	for _, v := range []struct {
		index, name, version, digest string
		raw                          []byte
	}{{"testpypi", "ptsip-0.3.8-py3-none-win_amd64.whl", "0.3.8", d, b}, {"pypi", "ptsip.tar.gz", "0.3.8", d, b}, {"pypi", "ptsip-0.3.8-py3-none-win_amd64.whl", "0.3.9", d, b}, {"pypi", "ptsip-0.3.8-py3-none-win_amd64.whl", "0.3.8", "bad", b}} {
		t.Run(v.index+v.name+v.version+v.digest, func(t *testing.T) {
			if _, e := pypiwire.WheelRequest(context.Background(), v.index, v.name, v.version, v.digest, int64(len(v.raw)), bytes.NewReader(v.raw)); e == nil {
				t.Fatal("accepted invalid input")
			}
		})
	}
	b = pypiWheelFixture(t, "other")
	d = fmt.Sprintf("%x", sha256.Sum256(b))
	if _, e := pypiwire.WheelRequest(context.Background(), "pypi", "ptsip-0.3.8-py3-none-win_amd64.whl", "0.3.8", d, int64(len(b)), bytes.NewReader(b)); e == nil {
		t.Fatal("wrong project")
	}
}

func TestPyPIPublisherUploadResponse(t *testing.T) {
	if pypiwire.CheckUploadResponse(200) != nil {
		t.Fatal("200")
	}
	for _, s := range []int{201, 302, 400, 403, 500} {
		if pypiwire.CheckUploadResponse(s) == nil {
			t.Fatal(s)
		}
	}
}
