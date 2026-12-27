package history

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"path"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

// Observer independently joins a published GitHub ZIP with exact Build and
// installation measurements. The trusted evidence/asset reader are supplied
// by the existing operational owner, not from untrusted publication JSON.
func Observer(root string, config github.Config, transport http.RoundTripper,
	evidence func(context.Context, Publication) (github.NativePackageHandoff, github.VerifiedReleasePackage, error),
	assetBytes func(context.Context, int64) ([]byte, error)) func(context.Context, Publication) ([]byte, error) {
	client, initErr := query.New(config.QueryInput(), transport)
	return func(ctx context.Context, p Publication) ([]byte, error) {
		if initErr != nil || evidence == nil || assetBytes == nil || p.Platform != "github" || p.Reference != "ptsip-release-"+p.SourceSHA || !strings.HasSuffix(p.ArtifactName, ".zip") {
			return nil, fmt.Errorf("GitHub ZIP History input unresolved")
		}
		handoff, checked, err := evidence(ctx, p)
		if err != nil {
			return nil, err
		}
		candidate := handoff.Package()
		if candidate.SourceRevision != p.SourceSHA || candidate.Version != p.Version || candidate.FileName != p.ArtifactName || candidate.SHA256 != p.ArtifactSHA256 || checked.Package != candidate || checked.ByteCount != handoff.Size() {
			return nil, fmt.Errorf("independent ZIP evidence differs")
		}
		preview, err := github.DryRunRelease(root, github.ConfigPath, handoff, checked)
		if err != nil || !preview.BuildVerified {
			return nil, fmt.Errorf("independent ZIP Build/install evidence missing")
		}
		rel, err := client.ReleaseByTag(ctx, p.Reference)
		if err != nil || rel.Draft == nil || *rel.Draft || rel.PublishedAt == nil {
			return nil, fmt.Errorf("actual GitHub release publication absent")
		}
		tag, err := client.TagReference(ctx, p.Reference)
		if err != nil || tag.Object.Type != "commit" || tag.Object.SHA != p.SourceSHA {
			return nil, fmt.Errorf("published native ZIP source tag differs")
		}
		var found query.Asset
		seen := map[int64]bool{}
		for page := 1; page <= 100; page++ {
			rows, err := client.ReleaseAssets(ctx, rel.ID, page)
			if err != nil {
				return nil, err
			}
			for _, a := range rows.Assets {
				if seen[a.ID] {
					return nil, fmt.Errorf("duplicate provider asset identity")
				}
				seen[a.ID] = true
				if a.Name != p.ArtifactName {
					continue
				}
				if found.ID != 0 {
					return nil, fmt.Errorf("ambiguous published ZIP")
				}
				found = a
			}
			if !rows.HasNext {
				break
			}
			if page == 100 {
				return nil, fmt.Errorf("incomplete provider asset enumeration")
			}
		}
		if found.ID == 0 || found.State != "uploaded" || found.Size != handoff.Size() || found.Digest == nil || *found.Digest != "sha256:"+p.ArtifactSHA256 {
			return nil, fmt.Errorf("published ZIP asset identity differs")
		}
		raw, err := assetBytes(ctx, found.ID)
		if err != nil || int64(len(raw)) != handoff.Size() || fmt.Sprintf("%x", sha256.Sum256(raw)) != p.ArtifactSHA256 {
			return nil, fmt.Errorf("published ZIP asset bytes differ")
		}
		return raw, nil
	}
}

// Publication is a selector only, never evidence that an event occurred.
type Publication struct {
	Platform, Reference, Version, SourceSHA, ArtifactName, ArtifactSHA256 string
}

// ReadResource is a pure ZIP-to-source path mapper for the registered product
// History verifier; it does not establish publication. The caller must supply
// already authenticated published ZIP bytes and the registered source path.
func ReadResource(p Publication, raw []byte, sourcePath string) ([]byte, error) {
	if p.Platform != "github" || path.Base(p.ArtifactName) != p.ArtifactName || !strings.HasSuffix(p.ArtifactName, ".zip") || len(raw) == 0 || len(raw) > 128<<20 || fmt.Sprintf("%x", sha256.Sum256(raw)) != p.ArtifactSHA256 || !source.Relative(sourcePath) || !strings.HasPrefix(sourcePath, "src/ptsip/") {
		return nil, fmt.Errorf("exact native ZIP source selector required")
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	prefix := strings.TrimSuffix(p.ArtifactName, ".zip") + "/"
	entries := map[string]*zip.File{}
	for _, f := range archive.File {
		if !strings.HasPrefix(f.Name, prefix) || strings.Contains(f.Name, "\\") || strings.TrimSuffix(f.Name, "/") != path.Clean(f.Name) || entries[f.Name] != nil {
			return nil, fmt.Errorf("native ZIP member mapping invalid")
		}
		entries[f.Name] = f
	}
	f := entries[prefix+strings.TrimPrefix(sourcePath, "src/")]
	if f == nil || !f.Mode().IsRegular() || f.UncompressedSize64 > source.MaxBytes {
		return nil, fmt.Errorf("registered ZIP resource missing: %s", sourcePath)
	}
	input, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer input.Close()
	member, err := io.ReadAll(io.LimitReader(input, source.MaxBytes+1))
	if err != nil || len(member) > source.MaxBytes {
		return nil, fmt.Errorf("invalid ZIP resource bytes")
	}
	return member, nil
}
