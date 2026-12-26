package releasecontroller_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
)

func TestRefreshStagedWheelsAtPublicationBoundary(t *testing.T) {
	cases := []struct {
		name        string
		observed    int
		conflict    bool
		duplicate   bool
		unavailable bool
		missing     bool
		want        int
		fail        bool
	}{
		{name: "first publication", want: 2},
		{name: "partial retry", observed: 1, want: 1},
		{name: "sequential identical retry", observed: 2, want: 0},
		{name: "conflict after identical first", observed: 2, conflict: true, fail: true},
		{name: "duplicate public identity", observed: 1, duplicate: true, fail: true},
		{name: "query unavailable", unavailable: true, fail: true},
		{name: "missing unobserved wheel", missing: true, fail: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			stage := filepath.Join(root, "shipping", "pypi", "package")
			if err := os.MkdirAll(stage, 0700); err != nil {
				t.Fatal(err)
			}
			sha := strings.Repeat("a", 40)
			m := ShippingManifest{Schema: "ptsip-shipping-manifest/v1", VerificationRun: 1,
				Selection:           Selection{Type: "PTSIP_PACKAGE", SourceSHA: sha, PackageBase: "0.3.8", Platforms: []string{"linux-x64", "windows-x64"}},
				PackageDistribution: &PublishedComponent{ID: "package", Kind: "package", Version: "0.3.8", SourceSHA: sha}}
			var observed []PyPIFile
			for i, host := range m.Selection.Platforms {
				name, err := BundledPackageWheelName("0.3.8", host)
				if err != nil {
					t.Fatal(err)
				}
				contents := []byte("fixture " + host)
				f := File{Name: name, Platform: host, SHA256: Digest(contents)}
				if err := os.WriteFile(filepath.Join(root, "shipping", name), contents, 0600); err != nil {
					t.Fatal(err)
				}
				if !(tc.missing && i == 1) {
					if err := os.WriteFile(filepath.Join(stage, name), contents, 0600); err != nil {
						t.Fatal(err)
					}
				}
				m.Assets = append(m.Assets, f)
				m.PackageDistribution.Files = append(m.PackageDistribution.Files, f)
				if i < tc.observed {
					row := PyPIFile{Name: name}
					row.Digests.SHA256 = f.SHA256
					if tc.conflict && i == 1 {
						row.Digests.SHA256 = strings.Repeat("0", 64)
					}
					observed = append(observed, row)
					if tc.duplicate {
						observed = append(observed, row)
					}
				}
			}
			calls := 0
			lookup := func(project, version string) ([]PyPIFile, error) {
				calls++
				if project != "PTSIP" || version != "0.3.8" {
					t.Fatal(project, version)
				}
				if tc.unavailable {
					return nil, errors.New("fixture unavailable")
				}
				return observed, nil
			}
			count, err := RefreshStagedWheelsWithLookup(root, "shipping", m, lookup)
			if (err != nil) != tc.fail || (!tc.fail && count != tc.want) {
				t.Fatalf("count=%d err=%v", count, err)
			}
			if calls != 1 {
				t.Fatalf("lookup calls=%d", calls)
			}
			files, err := os.ReadDir(stage)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.want
			if tc.fail {
				want = 2
				if tc.missing {
					want = 1
				}
			}
			if len(files) != want {
				t.Fatalf("stage files=%d want=%d", len(files), want)
			}
			for _, f := range m.Assets {
				raw, err := os.ReadFile(filepath.Join(root, "shipping", f.Name))
				if err != nil || Digest(raw) != f.SHA256 {
					t.Fatalf("original shipping asset not preserved: %s", f.Name)
				}
			}
		})
	}
}
