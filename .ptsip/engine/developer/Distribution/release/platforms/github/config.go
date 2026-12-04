// Package github owns GitHub Release configuration and invocation contracts.
package github

import (
	"fmt"
	"slices"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/contractfile"
)

const ConfigPath = ".github/release-config/github.json"
const schemaPath = ".github/release-config/github.schema.json"

type Repository struct {
	Owner string `json:"owner"`
	Repo  string `json:"repo"`
}

type NativeTarget struct {
	OS           string `json:"os"`
	Architecture string `json:"architecture"`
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
	VersionSource   string         `json:"version_source"`
	Targets         []NativeTarget `json:"targets"`
	ArtifactFormats []string       `json:"artifact_formats"`
	Composition     Composition    `json:"composition"`
}

type PublicationInput struct {
	Repository        Repository
	TagTemplate       string
	AssetNameTemplate string
	CredentialRef     string
}

type QueryInput struct {
	Repository Repository
	BaseURL    string
	APIVersion string
}

type configuration struct {
	Repository    Repository `json:"repository"`
	VersionSource string     `json:"version_source"`
	Build         BuildInput `json:"build"`
	Verification  struct {
		SmokeChecks []string `json:"install_smoke_checks"`
	} `json:"verification"`
	Release struct {
		TagTemplate       string `json:"tag_template"`
		AssetNameTemplate string `json:"asset_name_template"`
		Credential        struct {
			Ref string `json:"credential_ref"`
		} `json:"credential"`
	} `json:"release"`
	API struct {
		BaseURL string `json:"base_url"`
		Version string `json:"api_version"`
	} `json:"api"`
}

// Config is loaded and validated by the selected GitHub platform owner.
type Config struct{ document configuration }

func LoadConfig(root, selectedFile string) (Config, error) {
	if selectedFile != ConfigPath {
		return Config{}, Failure{Code: "GITHUB_CONFIG_SELECTION", Detail: "GitHub requires its registered configuration file"}
	}
	var doc configuration
	if err := contractfile.Decode(root, selectedFile, schemaPath, &doc); err != nil {
		return Config{}, Failure{Code: "GITHUB_CONFIG_INVALID", Detail: "GitHub configuration could not be loaded and validated"}
	}
	if _, err := time.Parse(time.DateOnly, doc.API.Version); err != nil {
		return Config{}, Failure{Code: "GITHUB_API_VERSION_INVALID", Detail: "GitHub API version must be a calendar date"}
	}
	if err := validateComposition(doc.Build.Composition); err != nil {
		return Config{}, Failure{Code: "GITHUB_COMPOSITION_INVALID", Detail: err.Error()}
	}
	doc.Build.VersionSource = doc.VersionSource
	return Config{document: doc}, nil
}

func validateComposition(composition Composition) error {
	for _, ref := range composition.ResourceRefs {
		if !contractfile.RelativePath(ref.Path) {
			return fmt.Errorf("composition resource path is not repository-relative")
		}
	}
	for _, excluded := range composition.ExcludePaths {
		if !contractfile.RelativePath(excluded) {
			return fmt.Errorf("composition exclusion is not repository-relative")
		}
	}
	return nil
}

func (c Config) BuildInput() BuildInput {
	input := c.document.Build
	input.Targets = slices.Clone(input.Targets)
	input.ArtifactFormats = slices.Clone(input.ArtifactFormats)
	input.Composition.ResourceRefs = slices.Clone(input.Composition.ResourceRefs)
	input.Composition.ExcludePaths = slices.Clone(input.Composition.ExcludePaths)
	return input
}

func (c Config) QueryInput() QueryInput {
	return QueryInput{c.document.Repository, c.document.API.BaseURL, c.document.API.Version}
}

func (c Config) PublicationInput() PublicationInput {
	release := c.document.Release
	return PublicationInput{c.document.Repository, release.TagTemplate, release.AssetNameTemplate, release.Credential.Ref}
}
