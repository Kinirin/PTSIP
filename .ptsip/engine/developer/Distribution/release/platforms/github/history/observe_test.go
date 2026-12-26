package history

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"fmt"
	"testing"
)

func TestReadNativeHistoryResource(t *testing.T) {
	for _, tc := range []string{"exact", "wrong-source-path", "missing", "duplicate", "traversal", "wrong-digest", "wrong-service", "outside-prefix"} {
		t.Run(tc, func(t *testing.T) {
			p := Publication{Platform: "github", ArtifactName: "ptsip-0.3.8-linux-amd64.zip"}
			path := "src/ptsip/engines/context/contract.json"
			var b bytes.Buffer
			z := zip.NewWriter(&b)
			name := "ptsip-0.3.8-linux-amd64/ptsip/engines/context/contract.json"
			if tc == "missing" {
				name = "ptsip-0.3.8-linux-amd64/ptsip/other.json"
			}
			if tc == "outside-prefix" {
				name = "different/ptsip/engines/context/contract.json"
			}
			if tc == "traversal" {
				name = "ptsip-0.3.8-linux-amd64/../ptsip/engines/context/contract.json"
			}
			f, e := z.Create(name)
			if e != nil {
				t.Fatal(e)
			}
			f.Write([]byte("{\"valid\":true}"))
			if tc == "duplicate" {
				f, e = z.Create(name)
				if e != nil {
					t.Fatal(e)
				}
				f.Write([]byte("{}"))
			}
			if e = z.Close(); e != nil {
				t.Fatal(e)
			}
			p.ArtifactSHA256 = fmt.Sprintf("%x", sha256.Sum256(b.Bytes()))
			if tc == "wrong-digest" {
				p.ArtifactSHA256 = fmt.Sprintf("%064d", 0)
			}
			if tc == "wrong-source-path" {
				path = "../ptsip/engines/context/contract.json"
			}
			if tc == "wrong-service" {
				p.Platform = "pypi"
			}
			got, e := ReadResource(p, b.Bytes(), path)
			if tc == "exact" {
				if e != nil || string(got) != "{\"valid\":true}" {
					t.Fatalf("positive mapping %s %v", got, e)
				}
			} else if e == nil {
				t.Fatalf("accepted %s", tc)
			}
		})
	}
}
