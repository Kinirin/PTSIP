// Package pypi owns PyPI distribution configuration and invocation contracts.
package pypi

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/contractfile"
)

const ConfigPath = ".github/release-config/pypi.json"
const schemaPath = ".github/release-config/pypi.schema.json"

type NativeTarget struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
}

type WheelTarget struct {
	PythonTag    string       `json:"python_tag"`
	ABITag       string       `json:"abi_tag"`
	PlatformTag  string       `json:"platform_tag"`
	NativeTarget NativeTarget `json:"native_target"`
}

type ResourceRef struct {
	Path    string `json:"path"`
	Pointer string `json:"pointer,omitempty"`
}

type Composition struct {
	ResourceRefs []ResourceRef `json:"resource_refs"`
	ExcludePaths []string      `json:"exclude_paths,omitempty"`
}

type BuildInput struct {
	ProjectNameRef    string
	RequiresPythonRef string
	VersionSource     string
	Targets           []WheelTarget
	Composition       Composition
}

type Authentication struct {
	Method      string `json:"method"`
	Environment string `json:"environment,omitempty"`
	SecretRef   string `json:"secret_ref,omitempty"`
}

type UploadInput struct {
	ProjectNameRef string
	VersionSource  string
	Repository     string
	Authentication Authentication
}

type QueryInput struct {
	ProjectNameRef string
	VersionSource  string
	APIBaseURL     string
}

type configuration struct {
	Project struct {
		NameRef           string `json:"name_ref"`
		RequiresPythonRef string `json:"requires_python_ref"`
		VersionSource     string `json:"version_source"`
	} `json:"project"`
	Targets      []WheelTarget `json:"wheel_targets"`
	Composition  Composition   `json:"composition"`
	Verification struct {
		InstallChecks []string `json:"install_smoke_checks"`
	} `json:"verification"`
	Upload struct {
		Repository     string         `json:"repository"`
		Authentication Authentication `json:"authentication"`
	} `json:"upload"`
	Query struct {
		BaseURL string `json:"api_base_url"`
	} `json:"query"`
}

// Config is loaded and validated by the selected PyPI platform owner.
type Config struct{ document configuration }

func LoadConfig(root, selectedFile string) (Config, error) {
	if selectedFile != ConfigPath {
		return Config{}, Issue{Kind: "wrong-distribution-settings", Message: "PyPI requires its registered configuration file"}
	}
	var doc configuration
	if err := contractfile.Decode(root, selectedFile, schemaPath, &doc); err != nil {
		return Config{}, Issue{Kind: "invalid-index-settings", Message: "PyPI configuration could not be loaded and validated"}
	}
	for i, target := range doc.Targets {
		if !validWheelTarget(target) {
			return Config{}, Issue{Kind: "incompatible-wheel-target", Message: fmt.Sprintf("wheel_targets[%d] has invalid or mismatched compatibility tags", i)}
		}
	}
	for _, ref := range doc.Composition.ResourceRefs {
		if !contractfile.RelativePath(ref.Path) {
			return Config{}, Issue{Kind: "invalid-wheel-resource", Message: "wheel composition resource must be repository-relative"}
		}
	}
	for _, excluded := range doc.Composition.ExcludePaths {
		if !contractfile.RelativePath(excluded) {
			return Config{}, Issue{Kind: "invalid-wheel-exclusion", Message: "wheel composition exclusion must be repository-relative"}
		}
	}
	return Config{document: doc}, nil
}

var tagComponent = regexp.MustCompile(`^[a-z0-9][a-z0-9_]*(\.[a-z0-9][a-z0-9_]*)*$`)
var linuxPlatform = regexp.MustCompile(`^(linux|manylinux(1|2010|2014|_[0-9]+_[0-9]+)|musllinux_[0-9]+_[0-9]+)_(.+)$`)

func validWheelTarget(target WheelTarget) bool {
	if !tagComponent.MatchString(target.PythonTag) || !tagComponent.MatchString(target.ABITag) ||
		!tagComponent.MatchString(target.PlatformTag) {
		return false
	}
	arch := target.NativeTarget.Architecture
	for _, tag := range strings.Split(target.PlatformTag, ".") {
		switch target.NativeTarget.OS {
		case "windows":
			name := "win_" + arch
			if arch == "386" {
				name = "win32"
			}
			if tag != name {
				return false
			}
		case "linux":
			parsed := linuxPlatform.FindStringSubmatch(tag)
			if len(parsed) != 4 || !linuxArchitectureMatches(arch, parsed[3]) {
				return false
			}
		default:
			return false
		}
	}
	return true
}

func linuxArchitectureMatches(arch, wheelArch string) bool {
	switch arch {
	case "amd64":
		return wheelArch == "x86_64"
	case "arm64":
		return wheelArch == "aarch64"
	case "386":
		return wheelArch == "i386" || wheelArch == "i686"
	case "arm":
		return wheelArch == "armv6l" || wheelArch == "armv7l"
	case "loong64":
		return wheelArch == "loongarch64"
	default:
		return wheelArch == arch
	}
}

func (c Config) BuildInput() BuildInput {
	doc := c.document
	composition := Composition{slices.Clone(doc.Composition.ResourceRefs), slices.Clone(doc.Composition.ExcludePaths)}
	return BuildInput{doc.Project.NameRef, doc.Project.RequiresPythonRef, doc.Project.VersionSource, slices.Clone(doc.Targets), composition}
}

func (c Config) QueryInput() QueryInput {
	doc := c.document
	return QueryInput{doc.Project.NameRef, doc.Project.VersionSource, doc.Query.BaseURL}
}

func (c Config) UploadInput() UploadInput {
	doc := c.document
	return UploadInput{doc.Project.NameRef, doc.Project.VersionSource, doc.Upload.Repository, doc.Upload.Authentication}
}
