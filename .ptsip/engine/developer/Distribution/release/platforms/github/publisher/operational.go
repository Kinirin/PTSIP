package publisher

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher/wire"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

// NewOperationalBinding constructs the platform-local asset transfer binding.
// It installs no credentials, creates no tag/release and performs no requests
// until RunWithBinding invokes Publish after the common publication gate.
// The operating caller must have resolved the approved stable tag, supplied
// authenticated transports, and entered the per-release concurrency boundary.
// This is asset transfer only, not final release publication or History.
func NewOperationalBinding(ctx context.Context, config github.QueryInput, tag string, queryTransport, uploadTransport http.RoundTripper, size int64) (ExecutionBinding, error) {
	if ctx == nil || queryTransport == nil || uploadTransport == nil || size <= 0 ||
		config.Repository.Owner != "Kinirin" || config.Repository.Repo != "PTSIP" {
		return ExecutionBinding{}, fmt.Errorf("invalid GitHub operational binding")
	}
	// Validate the approved tag using the existing wire contract, without I/O.
	if _, err := wire.ReleaseLookup(ctx, config.APIVersion, tag); err != nil {
		return ExecutionBinding{}, err
	}
	client, err := query.New(config, queryTransport)
	if err != nil {
		return ExecutionBinding{}, err
	}
	upload := &http.Client{Transport: uploadTransport, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return ExecutionBinding{Publish: func(prepared github.ReleasePreparation, captured io.Reader) (github.ReleasePreparation, error) {
		reject := func(msg string) (github.ReleasePreparation, error) { return prepared, fmt.Errorf("%s", msg) }
		p := prepared.Package
		if prepared.Repository != config.Repository || !prepared.BuildVerified || p.ArchiveFormat != "zip" {
			return reject("GitHub operational candidate identity differs")
		}
		release, err := observeCarrier(ctx, client, tag, p.SourceRevision)
		if err != nil {
			return prepared, err
		}
		if err := checkOtherCarriers(ctx, client, tag, p.Version, release.ID); err != nil {
			return prepared, err
		}
		req, err := wire.AssetRequest(ctx, release.ID, config.APIVersion, p.FileName, p.SHA256, size, captured)
		if err != nil {
			return prepared, err
		}
		defer req.Body.Close()
		existing, err := observeAsset(ctx, client, release.ID, p.FileName, p.SHA256, size)
		if err != nil {
			return prepared, err
		}
		if existing {
			prepared.PublicationAction = "identical_asset_reused"
			return prepared, nil
		}
		if release.Draft == nil || !*release.Draft {
			return reject("cannot append an unreviewed asset to a published release")
		}
		// Reconfirm source binding immediately before the only mutation.
		current, err := observeCarrier(ctx, client, tag, p.SourceRevision)
		if err != nil {
			return prepared, err
		}
		if current.ID != release.ID || current.Draft == nil || !*current.Draft {
			return reject("GitHub draft changed before asset transfer")
		}
		if err := checkOtherCarriers(ctx, client, tag, p.Version, current.ID); err != nil {
			return prepared, err
		}
		// The asset list may have changed since the earlier observation.
		// Reuse an exact newly arrived asset; never replace it or upload over a conflict.
		existing, err = observeAsset(ctx, client, current.ID, p.FileName, p.SHA256, size)
		if err != nil {
			return prepared, err
		}
		if existing {
			prepared.PublicationAction = "identical_asset_reused"
			return prepared, nil
		}
		response, err := upload.Do(req)
		if err != nil {
			return reject("GitHub asset transfer result unavailable; re-observe before retry")
		}
		defer response.Body.Close()
		raw, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
		if err != nil || len(raw) > 1<<20 {
			return reject("GitHub asset response unavailable")
		}
		if _, err = jsondoc.Decode(raw); err != nil {
			return reject("invalid or duplicate-key GitHub asset response")
		}
		var observed struct {
			ID     int64  `json:"id"`
			Name   string `json:"name"`
			Digest string `json:"digest"`
			Size   int64  `json:"size"`
			State  string `json:"state"`
		}
		if json.Unmarshal(raw, &observed) != nil || observed.ID <= 0 {
			return reject("invalid GitHub asset response")
		}
		if err = wire.CheckAssetResponse(response.StatusCode, p.FileName, p.SHA256, size, observed.Name, observed.Digest, observed.Size, observed.State); err != nil {
			return prepared, err
		}
		current, err = observeCarrier(ctx, client, tag, p.SourceRevision)
		if err != nil {
			return prepared, err
		}
		if current.ID != release.ID {
			return reject("GitHub release changed after asset transfer")
		}
		stored, err := observeAsset(ctx, client, current.ID, p.FileName, p.SHA256, size)
		if err != nil {
			return prepared, err
		}
		if !stored {
			return reject("GitHub transferred asset was not independently observed")
		}
		prepared.PublicationAction = "asset_transferred_and_observed"
		return prepared, nil
	}}, nil
}

func observeCarrier(ctx context.Context, client *query.Client, tag, source string) (query.Release, error) {
	if err := observeSourceTag(ctx, client, tag, source); err != nil {
		return query.Release{}, err
	}
	release, err := client.ReleaseByTag(ctx, tag)
	if err != nil {
		var lookup query.HTTPError
		if !errors.As(err, &lookup) || lookup.Status != http.StatusNotFound {
			return query.Release{}, err
		}
		// A draft may not yet be addressable by the published tag endpoint.
		// Reuse only a unique matching ID independently obtained by listing.
		id, err := sourceCarrierID(ctx, client, tag)
		if err != nil || id <= 0 {
			return query.Release{}, fmt.Errorf("GitHub source carrier unavailable")
		}
		release, err = client.ReleaseByID(ctx, id)
		if err != nil {
			return query.Release{}, err
		}
		if release.Tag != tag || release.Draft == nil || !*release.Draft {
			return query.Release{}, fmt.Errorf("GitHub draft lookup differs from listing")
		}
	}
	if release.Prerelease == nil || *release.Prerelease {
		return query.Release{}, fmt.Errorf("GitHub package carrier is not a stable release")
	}
	return release, nil
}

func observeSourceTag(ctx context.Context, client *query.Client, tag, source string) error {
	ref, err := client.TagReference(ctx, tag)
	if err != nil {
		return err
	}
	object := ref.Object
	seen := map[string]bool{}
	for object.Type == "tag" {
		if len(seen) >= 8 || seen[object.SHA] {
			return fmt.Errorf("ambiguous GitHub annotated tag chain")
		}
		seen[object.SHA] = true
		next, err := client.AnnotatedTag(ctx, object.SHA)
		if err != nil {
			return err
		}
		if next.Tag != tag {
			return fmt.Errorf("GitHub annotated tag differs")
		}
		object = next.Object
	}
	if object.Type != "commit" || object.SHA != source {
		return fmt.Errorf("GitHub release source tag differs")
	}
	return nil
}

func sourceCarrierID(ctx context.Context, client *query.Client, tag string) (int64, error) {
	var id int64
	seen := map[int64]bool{}
	for page := 1; page <= 100; page++ {
		rows, more, err := client.Releases(ctx, page)
		if err != nil {
			return 0, err
		}
		for _, row := range rows {
			if seen[row.ID] {
				return 0, fmt.Errorf("duplicate GitHub release listing identity")
			}
			seen[row.ID] = true
			if row.Tag == tag {
				if id != 0 {
					return 0, fmt.Errorf("duplicate source release carrier")
				}
				id = row.ID
			}
		}
		if !more {
			return id, nil
		}
	}
	return 0, fmt.Errorf("GitHub release pagination exceeded bound")
}

// observeAsset accepts exactly one matching immutable file, and never
// silently replaces a conflict. When another service fails independently,
// the GitHub file decision and retry still use only these GitHub facts.
func observeAsset(ctx context.Context, client *query.Client, id int64, name, digest string, size int64) (bool, error) {
	found := false
	for page := 1; page <= 100; page++ {
		result, err := client.ReleaseAssets(ctx, id, page)
		if err != nil {
			return false, err
		}
		for _, item := range result.Assets {
			if item.Name != name {
				continue
			}
			if found || item.Digest == nil || *item.Digest != "sha256:"+digest || item.Size != size || item.State != "uploaded" {
				return false, fmt.Errorf("ambiguous or conflicting immutable GitHub asset")
			}
			found = true
		}
		if !result.HasNext {
			return found, nil
		}
	}
	return false, fmt.Errorf("GitHub release asset pagination exceeded bound")
}

// Reuse the shared carrier guard using actual provider asset names instead of
// depending only on mutable presentation metadata.
func checkOtherCarriers(ctx context.Context, client *query.Client, tag, version string, expectedID int64) error {
	var rows []github.CarrierIdentity
	seen := map[int64]bool{}
	currentSeen := false
	for page := 1; page <= 100; page++ {
		releases, more, err := client.Releases(ctx, page)
		if err != nil {
			return err
		}
		for _, release := range releases {
			if seen[release.ID] {
				return fmt.Errorf("duplicate GitHub release listing identity")
			}
			seen[release.ID] = true
			if release.Tag == tag {
				if currentSeen || release.ID != expectedID {
					return fmt.Errorf("GitHub carrier listing differs from source-tag observation")
				}
				currentSeen = true
			}

			item := github.CarrierIdentity{ID: release.ID, Tag: release.Tag, Title: release.Name}
			if release.Tag != tag && strings.HasPrefix(release.Tag, "ptsip-release-") {
				for ap := 1; ap <= 100; ap++ {
					assets, err := client.ReleaseAssets(ctx, release.ID, ap)
					if err != nil {
						return err
					}
					for _, a := range assets.Assets {
						item.AssetNames = append(item.AssetNames, a.Name)
					}
					if !assets.HasNext {
						break
					}
					if ap == 100 {
						return fmt.Errorf("GitHub release asset pagination exceeded bound")
					}
				}
			}
			rows = append(rows, item)
		}
		if !more {
			if !currentSeen {
				return fmt.Errorf("GitHub source carrier absent from release listing")
			}
			return github.CheckPackageCarrierIdentity(rows, tag, version, "PTSIP_Package "+version)
		}
	}
	return fmt.Errorf("GitHub release pagination exceeded bound")
}
