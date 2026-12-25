package releasecontroller_test

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
)

func TestStagedWheelIdentityBeforeCredentials(t *testing.T) {
	for _, tc := range []struct {
		name        string
		change      func(t *testing.T, stage string, m *ShippingManifest, observed *[]PyPIFile)
		lookupError bool
		wantError   bool
	}{
		{name: "all staged"},
		{name: "already published exact wheel", change: func(t *testing.T, stage string, m *ShippingManifest, observed *[]PyPIFile) {
			f := m.PackageDistribution.Files[0]
			if err := os.Remove(filepath.Join(stage, f.Name)); err != nil {
				t.Fatal(err)
			}
			row := PyPIFile{Name: f.Name}
			row.Digests.SHA256 = f.SHA256
			*observed = append(*observed, row)
		}},
		{name: "missing without public proof", wantError: true, change: func(t *testing.T, stage string, m *ShippingManifest, _ *[]PyPIFile) {
			if err := os.Remove(filepath.Join(stage, m.PackageDistribution.Files[0].Name)); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "tampered bytes", wantError: true, change: func(t *testing.T, stage string, m *ShippingManifest, _ *[]PyPIFile) {
			if err := os.WriteFile(filepath.Join(stage, m.PackageDistribution.Files[0].Name), []byte("tampered"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "extra wheel", wantError: true, change: func(t *testing.T, stage string, _ *ShippingManifest, _ *[]PyPIFile) {
			if err := os.WriteFile(filepath.Join(stage, "unadmitted.whl"), []byte("extra"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "source distribution in upload directory", wantError: true, change: func(t *testing.T, stage string, _ *ShippingManifest, _ *[]PyPIFile) {
			if err := os.WriteFile(filepath.Join(stage, "ptsip-0.3.8.tar.gz"), []byte("source"), 0600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "unexpected directory", wantError: true, change: func(t *testing.T, stage string, _ *ShippingManifest, _ *[]PyPIFile) {
			if err := os.Mkdir(filepath.Join(stage, "extra"), 0700); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "missing host in manifest", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.PackageDistribution.Files = m.PackageDistribution.Files[1:]
		}},
		{name: "wrong source", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.PackageDistribution.SourceSHA = strings.Repeat("b", 40)
		}},
		{name: "wrong version", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.PackageDistribution.Version = "0.3.9"
		}},
		{name: "missing package", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.PackageDistribution = nil
		}},
		{name: "different shipping asset digest", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.Assets[0].SHA256 = strings.Repeat("0", 64)
		}},
		{name: "duplicate manifest wheel", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.PackageDistribution.Files = append(m.PackageDistribution.Files, m.PackageDistribution.Files[0])
		}},
		{name: "duplicate selected host", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.Selection.Platforms = append(m.Selection.Platforms, m.Selection.Platforms[0])
		}},
		{name: "wrong public digest even when staged", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, observed *[]PyPIFile) {
			row := PyPIFile{Name: m.PackageDistribution.Files[0].Name}
			row.Digests.SHA256 = strings.Repeat("0", 64)
			*observed = append(*observed, row)
		}},
		{name: "already observed exact wheel still staged", wantError: true, change: func(_ *testing.T, _ string, m *ShippingManifest, observed *[]PyPIFile) {
			f := m.PackageDistribution.Files[0]
			row := PyPIFile{Name: f.Name}
			row.Digests.SHA256 = f.SHA256
			*observed = append(*observed, row)
		}},
		{name: "symlinked wheel", wantError: true, change: func(t *testing.T, stage string, m *ShippingManifest, _ *[]PyPIFile) {
			name := filepath.Join(stage, m.PackageDistribution.Files[0].Name)
			target := filepath.Join(t.TempDir(), "wheel")
			if err := os.Rename(name, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, name); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
		}},
		{name: "redirected staging directory", wantError: true, change: func(t *testing.T, stage string, _ *ShippingManifest, _ *[]PyPIFile) {
			target := filepath.Join(t.TempDir(), "package")
			if err := os.Rename(stage, target); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, stage); err != nil {
				t.Skipf("symlink unavailable: %v", err)
			}
		}},
		{name: "ambiguous public identity", wantError: true, change: func(t *testing.T, stage string, m *ShippingManifest, observed *[]PyPIFile) {
			f := m.PackageDistribution.Files[0]
			row := PyPIFile{Name: f.Name}
			row.Digests.SHA256 = f.SHA256
			// Remove the staged copy so rejection specifically exercises duplicate observations.
			if err := os.Remove(filepath.Join(stage, f.Name)); err != nil {
				t.Fatal(err)
			}
			*observed = append(*observed, row, row)
		}},
		{name: "observation unavailable", lookupError: true, wantError: true},
		{name: "nothing staged", wantError: true, change: func(t *testing.T, stage string, m *ShippingManifest, _ *[]PyPIFile) {
			for _, f := range m.PackageDistribution.Files {
				if err := os.Remove(filepath.Join(stage, f.Name)); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{name: "internal sdist is not a required upload", change: func(_ *testing.T, _ string, m *ShippingManifest, _ *[]PyPIFile) {
			m.PackageDistribution.Files = append(m.PackageDistribution.Files, File{Name: "ptsip-0.3.8.tar.gz", Platform: "any"})
		}},
		{name: "missing staging observation provider", wantError: true, change: nil, lookupError: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			stage := filepath.Join(root, "shipping", "pypi", "package")
			if err := os.MkdirAll(stage, 0700); err != nil {
				t.Fatal(err)
			}
			sha := strings.Repeat("a", 40)
			m := ShippingManifest{Schema: "ptsip-shipping-manifest/v1", VerificationRun: 1,
				Selection:           Selection{Type: "PTSIP_PACKAGE", SourceSHA: sha, PackageBase: "0.3.8", Platforms: []string{"linux-x64", "windows-x64", "macos-arm64"}},
				PackageDistribution: &PublishedComponent{ID: "package", Kind: "package", Version: "0.3.8", SourceSHA: sha}}
			for _, host := range m.Selection.Platforms {
				name, err := BundledPackageWheelName(m.PackageDistribution.Version, host)
				if err != nil {
					t.Fatal(err)
				}
				data := []byte("fixture " + host)
				f := File{Name: name, Platform: host, SHA256: Digest(data)}
				if err := os.WriteFile(filepath.Join(stage, name), data, 0600); err != nil {
					t.Fatal(err)
				}
				m.PackageDistribution.Files = append(m.PackageDistribution.Files, f)
				m.Assets = append(m.Assets, f)
			}
			var observed []PyPIFile
			if tc.change != nil {
				tc.change(t, stage, &m, &observed)
			}
			lookup := func(project, version string) ([]PyPIFile, error) {
				if project != "PTSIP" || version != "0.3.8" {
					t.Fatalf("unexpected observation target %s %s", project, version)
				}
				if tc.lookupError {
					return nil, fmt.Errorf("fixture observation unavailable")
				}
				return observed, nil
			}
			if tc.name == "missing staging observation provider" {
				lookup = nil
			}
			err := CheckStagedWheelsWithLookup(root, "shipping", m, lookup)
			if (err != nil) != tc.wantError {
				t.Fatalf("want error %v; got %v", tc.wantError, err)
			}
		})
	}
}
