package releasecontroller

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// CheckStagedWheels rechecks the integrated Package's upload directory after
// Shipping and AdmitShipping have succeeded. It cannot grant publication
// authority or substitute for original independent verification receipts.
func CheckStagedWheels(root, output string, m ShippingManifest) error {
	return CheckStagedWheelsWithLookup(root, output, m, PyPIFiles)
}

// CheckStagedWheelsWithLookup separates fresh public-file observation from
// staging validation, allowing the same verifier to run against test fixtures.
// A missing staged wheel is acceptable only when its exact digest is observed
// on the destination. No source distribution or unlisted file may be uploaded.
func CheckStagedWheelsWithLookup(root, output string, m ShippingManifest, lookup func(string, string) ([]PyPIFile, error)) error {
	_, err := inspectStagedWheels(root, output, m, lookup, false)
	return err
}

// RefreshStagedWheels re-observes PyPI only after the publication concurrency
// boundary has been entered. Identical already-published wheels are excluded
// from the isolated upload directory, not from the immutable shipping assets.
func RefreshStagedWheels(root, output string, m ShippingManifest) (int, error) {
	return RefreshStagedWheelsWithLookup(root, output, m, PyPIFiles)
}

func RefreshStagedWheelsWithLookup(root, output string, m ShippingManifest, lookup func(string, string) ([]PyPIFile, error)) (int, error) {
	return inspectStagedWheels(root, output, m, lookup, true)
}

func inspectStagedWheels(root, output string, m ShippingManifest, lookup func(string, string) ([]PyPIFile, error), refresh bool) (int, error) {
	p := m.PackageDistribution
	s := m.Selection
	if m.Schema != "ptsip-shipping-manifest/v1" || m.VerificationRun <= 0 || s.Type != "PTSIP_PACKAGE" || p == nil ||
		p.ID != "package" || p.Kind != "package" || p.Version != s.PackageBase ||
		!regexp.MustCompile(`^[0-9a-f]{40}$`).MatchString(s.SourceSHA) || p.SourceSHA != s.SourceSHA || len(s.Platforms) == 0 {
		return 0, fmt.Errorf("staged Wheel requires the admitted integrated Package identity")
	}
	expected := make(map[string]string, len(s.Platforms))
	for _, platform := range s.Platforms {
		name, err := BundledPackageWheelName(p.Version, platform)
		if err != nil {
			return 0, err
		}
		if _, exists := expected[name]; exists {
			return 0, fmt.Errorf("duplicate selected Wheel host: %s", platform)
		}
		expected[name] = platform
	}
	admitted := make(map[string]string, len(expected))
	validDigest := regexp.MustCompile(`^[0-9a-f]{64}$`)
	for _, f := range p.Files {
		// Older manifests may carry an internal source distribution. It is
		// not a Wheel, cannot fill a host obligation, and is never admitted
		// to the upload directory by this check.
		if f.Name == "ptsip-"+p.Version+".tar.gz" && f.Platform == "any" {
			continue
		}
		platform, exists := expected[f.Name]
		if !exists || f.Platform != platform || !validDigest.MatchString(f.SHA256) || admitted[f.Name] != "" {
			return 0, fmt.Errorf("invalid or duplicate admitted Wheel: %s", f.Name)
		}
		matches := 0
		for _, a := range m.Assets {
			if a.Name == f.Name {
				if a.SHA256 != f.SHA256 {
					return 0, fmt.Errorf("Wheel differs from shipping asset: %s", f.Name)
				}
				matches++
			}
		}
		if matches != 1 {
			return 0, fmt.Errorf("Wheel lacks a unique shipping asset: %s", f.Name)
		}
		admitted[f.Name] = f.SHA256
	}
	if len(admitted) != len(expected) {
		return 0, fmt.Errorf("admitted Wheels do not cover every selected host")
	}
	stage, err := SafePath(root, output+"/pypi/package")
	if err != nil {
		return 0, err
	}
	// SafePath is lexical. Resolve the full directory as well, so a link in
	// any staging ancestor cannot redirect the publisher outside this path.
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return 0, err
	}
	rootResolved, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return 0, err
	}
	relative, err := filepath.Rel(rootAbs, stage)
	if err != nil {
		return 0, err
	}
	resolved, err := filepath.EvalSymlinks(stage)
	if err != nil {
		return 0, err
	}
	if resolved != filepath.Join(rootResolved, relative) {
		return 0, fmt.Errorf("redirected Wheel staging directory")
	}
	entries, err := os.ReadDir(stage)
	if err != nil {
		return 0, err
	}
	staged := make(map[string]bool, len(entries))
	for _, entry := range entries {
		name := entry.Name()
		want, exists := admitted[name]
		info, err := entry.Info()
		if err != nil {
			return 0, err
		}
		if !exists || !info.Mode().IsRegular() {
			return 0, fmt.Errorf("unexpected Wheel staging entry: %s", name)
		}
		data, err := os.ReadFile(filepath.Join(stage, name))
		if err != nil {
			return 0, err
		}
		if Digest(data) != want {
			return 0, fmt.Errorf("staged Wheel digest differs: %s", name)
		}
		staged[name] = true
	}
	// This command is the pre-credential upload guard, not the no-op path.
	// PublicationTargets skips the upload job when no upload is needed.
	if !refresh && len(staged) == 0 {
		return 0, fmt.Errorf("no admitted Wheels staged for upload")
	}
	if lookup == nil {
		return 0, fmt.Errorf("public Wheel observation provider required")
	}
	observed, err := lookup("PTSIP", p.Version)
	if err != nil {
		return 0, fmt.Errorf("observe immutable PyPI Wheels: %w", err)
	}
	public := make(map[string]bool, len(admitted))
	for _, f := range observed {
		want, exists := admitted[f.Name]
		if !exists {
			continue
		}
		if public[f.Name] || f.Digests.SHA256 != want {
			return 0, fmt.Errorf("ambiguous or differing immutable PyPI Wheel: %s", f.Name)
		}
		if !refresh && staged[f.Name] {
			return 0, fmt.Errorf("already observed Wheel remains staged for upload: %s", f.Name)
		}
		public[f.Name] = true
	}
	for name := range admitted {
		if !staged[name] && !public[name] {
			return 0, fmt.Errorf("admitted Wheel neither staged nor observed: %s", name)
		}
	}
	// Do not change staging until every selected host and every observed
	// immutable filename has passed validation.
	if refresh {
		for name := range staged {
			if public[name] {
				if err := os.Remove(filepath.Join(stage, name)); err != nil {
					return 0, err
				}
				delete(staged, name)
			}
		}
	}
	return len(staged), nil
}
