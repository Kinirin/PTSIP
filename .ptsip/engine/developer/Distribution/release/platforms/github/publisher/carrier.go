package publisher

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

// CarrierSpec is the exact source-bound release note and asset set supplied by
// the admitted service controller. It is not a publication grant. The caller
// must hold the complete service admission and concurrency boundary before
// supplying a credential-bearing transport to either lifecycle method.
type CarrierSpec struct {
	Source, Version, Body string
	Assets                []CarrierAsset
}
type CarrierAsset struct {
	Name, SHA256 string
	Size         int64
}

var stableSource = regexp.MustCompile("^[0-9a-f]{40}$")
var stableVersion = regexp.MustCompile("^[0-9]+\\.[0-9]+\\.[0-9]+$")
var stableDigest = regexp.MustCompile("^[0-9a-f]{64}$")
var stableAsset = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]*\\.zip$")

func (s CarrierSpec) validate() error {
	if !stableSource.MatchString(s.Source) || !stableVersion.MatchString(s.Version) || strings.TrimSpace(s.Body) == "" || len(s.Body) > 1<<20 || len(s.Assets) == 0 {
		return fmt.Errorf("invalid stable GitHub carrier scope")
	}
	seen := map[string]bool{}
	for _, a := range s.Assets {
		if !stableAsset.MatchString(a.Name) || !strings.HasPrefix(a.Name, "ptsip-"+s.Version+"-") || !stableDigest.MatchString(a.SHA256) || a.Size <= 0 || seen[a.Name] {
			return fmt.Errorf("invalid or duplicate exact GitHub carrier asset")
		}
		seen[a.Name] = true
	}
	return nil
}
func (s CarrierSpec) tag() string   { return "ptsip-release-" + s.Source }
func (s CarrierSpec) title() string { return "PTSIP_Package " + s.Version }

func carrierClients(ctx context.Context, config github.QueryInput, spec CarrierSpec, transport http.RoundTripper) (*query.Client, *http.Client, error) {
	if ctx == nil || transport == nil || config.Repository != (github.Repository{Owner: "Kinirin", Repo: "PTSIP"}) {
		return nil, nil, fmt.Errorf("invalid GitHub carrier transport")
	}
	if err := spec.validate(); err != nil {
		return nil, nil, err
	}
	reader, err := query.New(config, transport)
	if err != nil {
		return nil, nil, err
	}
	writer := &http.Client{Transport: transport, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return reader, writer, nil
}

// carrierMutation performs exactly one request; ambiguous outcomes are never
// replayed automatically. Each later authorized retry begins with observations.
func carrierMutation(ctx context.Context, client *http.Client, apiVersion, method, path string, payload, out any, expected int) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.github.com/repos/Kinirin/PTSIP"+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-GitHub-Api-Version", apiVersion)
	response, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("GitHub carrier mutation outcome unavailable; re-observe before retry")
	}
	defer response.Body.Close()
	body, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || response.StatusCode != expected {
		return fmt.Errorf("GitHub carrier mutation result unresolved: HTTP %d; re-observe before retry", response.StatusCode)
	}
	if _, err = jsondoc.Decode(body); err != nil {
		return fmt.Errorf("invalid GitHub carrier mutation response")
	}
	if err = json.Unmarshal(body, out); err != nil {
		return fmt.Errorf("invalid GitHub carrier mutation identity")
	}
	return nil
}

// inventory resolves the stable source carrier and verifies the version has
// no competing source carrier, including renamed releases with native assets.
func inventory(ctx context.Context, client *query.Client, spec CarrierSpec) (int64, error) {
	var items []github.CarrierIdentity
	seen := map[int64]bool{}
	var found int64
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
			item := github.CarrierIdentity{ID: row.ID, Tag: row.Tag, Title: row.Name}
			if row.Tag == spec.tag() {
				if found != 0 {
					return 0, fmt.Errorf("duplicate source carrier")
				}
				found = row.ID
			} else if strings.HasPrefix(row.Tag, "ptsip-release-") {
				for ap := 1; ap <= 100; ap++ {
					assets, err := client.ReleaseAssets(ctx, row.ID, ap)
					if err != nil {
						return 0, err
					}
					for _, a := range assets.Assets {
						item.AssetNames = append(item.AssetNames, a.Name)
					}
					if !assets.HasNext {
						break
					}
					if ap == 100 {
						return 0, fmt.Errorf("GitHub release asset pagination exceeded bound")
					}
				}
			}
			items = append(items, item)
		}
		if !more {
			if err := github.CheckPackageCarrierIdentity(items, spec.tag(), spec.Version, spec.title()); err != nil {
				return 0, err
			}
			return found, nil
		}
	}
	return 0, fmt.Errorf("GitHub release pagination exceeded bound")
}

func checkedCarrier(ctx context.Context, client *query.Client, spec CarrierSpec, id int64) (query.Release, error) {
	if err := observeSourceTag(ctx, client, spec.tag(), spec.Source); err != nil {
		return query.Release{}, err
	}
	release, err := client.ReleaseByID(ctx, id)
	if err != nil {
		return release, err
	}
	if release.Tag != spec.tag() || release.Name != spec.title() || release.Body != spec.Body || release.Prerelease == nil || *release.Prerelease || release.Draft == nil {
		return query.Release{}, fmt.Errorf("stable GitHub carrier source or presentation identity differs")
	}
	if !*release.Draft && release.PublishedAt == nil {
		return query.Release{}, fmt.Errorf("GitHub public release publication not observed")
	}
	return release, nil
}

// checkCarrierAssets permits a draft subset for partial retry and requires an
// exact complete immutable set before finalization or a published no-op.
func checkCarrierAssets(ctx context.Context, client *query.Client, id int64, spec CarrierSpec, complete bool) error {
	expected := map[string]CarrierAsset{}
	seen := map[string]bool{}
	for _, a := range spec.Assets {
		expected[a.Name] = a
	}
	for page := 1; page <= 100; page++ {
		rows, err := client.ReleaseAssets(ctx, id, page)
		if err != nil {
			return err
		}
		for _, a := range rows.Assets {
			want, ok := expected[a.Name]
			if !ok || seen[a.Name] || a.Digest == nil || *a.Digest != "sha256:"+want.SHA256 || a.Size != want.Size || a.State != "uploaded" {
				return fmt.Errorf("unexpected, ambiguous or conflicting GitHub carrier asset")
			}
			seen[a.Name] = true
		}
		if !rows.HasNext {
			if complete && len(seen) != len(expected) {
				return fmt.Errorf("complete expected GitHub asset set not observed")
			}
			return nil
		}
	}
	return fmt.Errorf("GitHub release asset pagination exceeded bound")
}

// EnsureDraftCarrier is a platform protocol primitive for an already-admitted
// service. It never deletes/replaces a tag or release. A previously published
// exact carrier is returned as a retry no-op; a conflicting one is rejected.
func EnsureDraftCarrier(ctx context.Context, config github.QueryInput, spec CarrierSpec, transport http.RoundTripper) (query.Release, error) {
	reader, writer, err := carrierClients(ctx, config, spec, transport)
	if err != nil {
		return query.Release{}, err
	}
	id, err := inventory(ctx, reader, spec)
	if err != nil {
		return query.Release{}, err
	}
	if id != 0 {
		current, err := checkedCarrier(ctx, reader, spec, id)
		if err != nil {
			return current, err
		}
		if err := checkCarrierAssets(ctx, reader, id, spec, !*current.Draft); err != nil {
			return current, err
		}
		return current, nil
	}
	if err := observeSourceTag(ctx, reader, spec.tag(), spec.Source); err != nil {
		var absent query.HTTPError
		if !errors.As(err, &absent) || absent.Status != http.StatusNotFound {
			return query.Release{}, err
		}
		// Only a genuinely absent tag ref may be created. An unresolved
		// annotated-tag object is not evidence that the ref is absent.
		if _, lookupErr := reader.TagReference(ctx, spec.tag()); !errors.As(lookupErr, &absent) || absent.Status != http.StatusNotFound {
			return query.Release{}, fmt.Errorf("tag ref not independently absent")
		}
		var ref query.TagReference
		err = carrierMutation(ctx, writer, config.APIVersion, http.MethodPost, "/git/refs", map[string]string{"ref": "refs/tags/" + spec.tag(), "sha": spec.Source}, &ref, http.StatusCreated)
		if err != nil {
			return query.Release{}, err
		}
		if ref.Ref != "refs/tags/"+spec.tag() || ref.Object.Type != "commit" || ref.Object.SHA != spec.Source {
			return query.Release{}, fmt.Errorf("created GitHub tag identity differs")
		}
		if err = observeSourceTag(ctx, reader, spec.tag(), spec.Source); err != nil {
			return query.Release{}, err
		}
	}
	id, err = inventory(ctx, reader, spec)
	if err != nil {
		return query.Release{}, err
	}
	if id != 0 {
		current, err := checkedCarrier(ctx, reader, spec, id)
		if err != nil {
			return current, err
		}
		if err := checkCarrierAssets(ctx, reader, id, spec, !*current.Draft); err != nil {
			return current, err
		}
		return current, nil
	}
	var created query.Release
	err = carrierMutation(ctx, writer, config.APIVersion, http.MethodPost, "/releases", map[string]any{"tag_name": spec.tag(), "name": spec.title(), "body": spec.Body, "draft": true, "prerelease": false, "make_latest": "false"}, &created, http.StatusCreated)
	if err != nil {
		return query.Release{}, err
	}
	if created.ID <= 0 || created.Tag != spec.tag() || created.Draft == nil || !*created.Draft || created.Prerelease == nil || *created.Prerelease {
		return query.Release{}, fmt.Errorf("created GitHub draft identity differs")
	}
	actual, err := checkedCarrier(ctx, reader, spec, created.ID)
	if err != nil {
		return actual, err
	}
	if !*actual.Draft {
		return actual, fmt.Errorf("created carrier not observed as draft")
	}
	id, err = inventory(ctx, reader, spec)
	if err != nil || id != actual.ID {
		return actual, fmt.Errorf("created source draft listing inconclusive")
	}
	if err := checkCarrierAssets(ctx, reader, id, spec, false); err != nil {
		return actual, err
	}
	return actual, nil
}

// FinalizeCarrier publishes only the exact complete observed stable draft. The
// controller must recheck the actual operational permit before invoking it.
// A previously completed exact publication is reused without a second write.
func FinalizeCarrier(ctx context.Context, config github.QueryInput, spec CarrierSpec, transport http.RoundTripper) (query.Release, error) {
	reader, writer, err := carrierClients(ctx, config, spec, transport)
	if err != nil {
		return query.Release{}, err
	}
	id, err := inventory(ctx, reader, spec)
	if err != nil || id <= 0 {
		return query.Release{}, fmt.Errorf("exact source carrier unavailable")
	}
	current, err := checkedCarrier(ctx, reader, spec, id)
	if err != nil {
		return current, err
	}
	if err := checkCarrierAssets(ctx, reader, id, spec, true); err != nil {
		return current, err
	}
	if !*current.Draft {
		return current, nil
	}
	// Re-observe version uniqueness, source binding and asset completeness
	// immediately before the only finalization request.
	again, err := inventory(ctx, reader, spec)
	if err != nil || again != id {
		return current, fmt.Errorf("source carrier changed before finalization")
	}
	current, err = checkedCarrier(ctx, reader, spec, id)
	if err != nil {
		return current, err
	}
	if err := checkCarrierAssets(ctx, reader, id, spec, true); err != nil {
		return current, err
	}
	if !*current.Draft {
		return current, nil
	}
	var published query.Release
	err = carrierMutation(ctx, writer, config.APIVersion, http.MethodPatch, fmt.Sprintf("/releases/%d", id), map[string]any{"draft": false, "prerelease": false, "make_latest": "true"}, &published, http.StatusOK)
	if err != nil {
		return current, err
	}
	if published.ID != id || published.Tag != spec.tag() || published.Draft == nil || *published.Draft || published.Prerelease == nil || *published.Prerelease {
		return current, fmt.Errorf("GitHub finalization response identity differs")
	}
	actual, err := checkedCarrier(ctx, reader, spec, id)
	if err != nil {
		return actual, err
	}
	if *actual.Draft {
		return actual, fmt.Errorf("GitHub final publication not observed")
	}
	if err := checkCarrierAssets(ctx, reader, id, spec, true); err != nil {
		return actual, err
	}
	return actual, nil
}
