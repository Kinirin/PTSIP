package verification

import (
	"encoding/json"
	"fmt"
	"strings"

	platform "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/developer/build"
)

// GitHub independently measures a native ZIP and its exact-source contents.
// Installed smoke results are filled only by the separate execution step.
func GitHub(artifact string, requested platform.VerificationInput, source *build.Source, selection build.Composition) (platform.VerifiedReleasePackage, error) {
	candidate := requested.Package
	if candidate.SourceRevision != source.Revision || candidate.Version != source.Versions.DistributionVersion() || candidate.ArchiveFormat != "zip" {
		return platform.VerifiedReleasePackage{}, fmt.Errorf("GitHub archive coordinates differ from the selected source or ZIP scope")
	}
	target := build.Target{OS: candidate.Target.OS, Architecture: candidate.Target.Architecture}
	root := "ptsip-" + candidate.Version + "-" + target.OS + "-" + target.Architecture
	if candidate.FileName != root+".zip" {
		return platform.VerifiedReleasePackage{}, fmt.Errorf("GitHub archive filename differs from its source and target")
	}
	size, err := inspectZIP(artifact, candidate.FileName, candidate.SHA256, func(contents files) error {
		dir := root + "/"
		dist := dir + "ptsip-" + candidate.Version + ".dist-info/"
		product, err := verifyProduct(contents, packageInputs{source, selection, target, dir, dir + "bin/", dist + "ptsip-engines.json", dir})
		if err != nil {
			return err
		}
		metadata := dist + "METADATA"
		if err := contents.match(metadata, []byte("Metadata-Version: 2.4\nName: PTSIP\nVersion: "+candidate.Version+"\n\n")); err != nil {
			return err
		}
		product[metadata] = true
		file := dir + "package-inventory.json"
		raw, err := contents.read(file)
		if err != nil {
			return err
		}
		var inventory struct {
			Revision string                `json:"source_revision"`
			Version  string                `json:"version"`
			Target   platform.NativeTarget `json:"target"`
			Files    []struct {
				Path       string `json:"path"`
				SHA256     string `json:"sha256"`
				Size       int64  `json:"size"`
				Executable bool   `json:"executable"`
			} `json:"files"`
		}
		if err := json.Unmarshal(raw, &inventory); err != nil {
			return err
		}
		if inventory.Revision != candidate.SourceRevision || inventory.Version != candidate.Version || inventory.Target != candidate.Target ||
			len(inventory.Files) != len(product) {
			return fmt.Errorf("GitHub archive inventory origin or coverage differs")
		}
		seen := map[string]bool{}
		for _, row := range inventory.Files {
			name := dir + row.Path
			content := contents[name]
			if !product[name] || seen[name] || content == nil || content.Mode().Perm()&0o111 != 0 != row.Executable {
				return fmt.Errorf("invalid GitHub inventory entry %s", row.Path)
			}
			body, err := contents.read(name)
			if err != nil {
				return err
			}
			if int64(len(body)) != row.Size || !strings.EqualFold(row.SHA256, hash(body)) {
				return fmt.Errorf("GitHub inventory digest or length differs for %s", row.Path)
			}
			seen[name] = true
		}
		product[file] = true
		return verifyMembers(contents, product)
	})
	if err != nil {
		return platform.VerifiedReleasePackage{}, err
	}
	return platform.VerifiedReleasePackage{Package: candidate, ByteCount: size, CompositionPassed: true}, nil
}
