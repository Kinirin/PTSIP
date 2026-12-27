package publisher

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher/wire"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
)

// NewOperationalBinding connects the independent PyPI publisher to the production
// protocol. The caller supplies separate query and admitted upload transports;
// this adapter does not create credentials or determine publication authority.
// Use through RunWithBinding, which retains the common release admission gate.
func NewOperationalBinding(ctx context.Context, config pypi.QueryInput, queryTransport, uploadTransport http.RoundTripper, size int64) (ExecutionBinding, error) {
	if ctx == nil || config.APIBaseURL != "https://pypi.org" || queryTransport == nil || uploadTransport == nil || size <= 0 || size > 512<<20 {
		return ExecutionBinding{}, fmt.Errorf("invalid PyPI operational transport configuration")
	}
	observer, err := query.New(config, freshQueryTransport{queryTransport})
	if err != nil {
		return ExecutionBinding{}, err
	}
	upload := &http.Client{Transport: uploadTransport, Timeout: 2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return ExecutionBinding{Publish: func(preview pypi.UploadPreview, contents io.Reader) (pypi.UploadPreview, error) {
		candidate := preview.Candidate
		// Independently recheck bytes/metadata even for an already-present no-op.
		if preview.Verification != "own-build-verified" || preview.UploadPerformed {
			return preview, fmt.Errorf("invalid PyPI publication preview")
		}
		request, err := wire.WheelRequest(ctx, preview.Index, candidate.Filename, candidate.Version, candidate.BytesSHA256, size, contents)
		if err != nil {
			return preview, err
		}
		defer request.Body.Close()
		present, err := observeCandidate(ctx, observer, candidate, size)
		if err != nil {
			return preview, err
		}
		if present {
			preview.UnresolvedGateway = pypi.Issue{}
			return preview, nil
		}
		// Never replay a write on ambiguous network or provider failure. A
		// subsequent admitted attempt must independently observe the remote again.
		response, err := upload.Do(request)
		if err != nil {
			return preview, fmt.Errorf("PyPI upload transport failed; remote outcome unconfirmed")
		}
		defer response.Body.Close()
		if err := wire.CheckUploadResponse(response.StatusCode); err != nil {
			return preview, fmt.Errorf("PyPI upload returned HTTP %d; remote outcome unconfirmed", response.StatusCode)
		}
		present, err = observeCandidate(ctx, observer, candidate, size)
		if err != nil || !present {
			return preview, fmt.Errorf("PyPI upload returned success but exact remote bytes remain unconfirmed")
		}
		preview.UploadPerformed = true
		preview.UnresolvedGateway = pypi.Issue{}
		return preview, nil
	}}, nil
}

type freshQueryTransport struct{ transport http.RoundTripper }

func (t freshQueryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	request := r.Clone(r.Context())
	request.Header.Set("Cache-Control", "no-cache")
	request.Header.Set("Pragma", "no-cache")
	return t.transport.RoundTrip(request)
}

func observeCandidate(ctx context.Context, observer *query.Client, candidate pypi.WheelFile, size int64) (bool, error) {
	metadata, err := observer.Release(ctx, "ptsip", candidate.Version)
	if err != nil {
		var failure query.LookupFailure
		if errors.As(err, &failure) && failure.HTTPStatus == http.StatusNotFound {
			return false, nil
		}
		return false, fmt.Errorf("cannot establish PyPI release state: %w", err)
	}
	for _, file := range metadata.Files {
		if file.Name != candidate.Filename {
			continue
		}
		if file.PackageType != "bdist_wheel" || file.Size != size || file.Digests.SHA256 == nil || *file.Digests.SHA256 != candidate.BytesSHA256 || file.Yanked == nil || *file.Yanked {
			return false, fmt.Errorf("existing PyPI wheel conflicts with checked candidate; upload refused")
		}
		raw, err := observer.ObserveWheel(ctx, "ptsip", candidate.Version, candidate.Filename)
		if err != nil {
			return false, fmt.Errorf("cannot establish immutable published wheel bytes: %w", err)
		}
		if int64(len(raw)) != size || fmt.Sprintf("%x", sha256.Sum256(raw)) != candidate.BytesSHA256 {
			return false, fmt.Errorf("published PyPI wheel bytes conflict with checked candidate")
		}
		return true, nil
	}
	return false, nil
}

// WheelAsset is one admitted immutable native Wheel identity. Service-level
// preflight must check the complete selected target set before a partial retry
// can write any missing target. This function performs query operations only.
type WheelAsset struct {
	Candidate pypi.WheelFile
	Size      int64
}

var exactWheelDigest = regexp.MustCompile("^[0-9a-f]{64}$")
var exactWheelRevision = regexp.MustCompile("^[0-9a-f]{40}$")

func CheckOperationalWheelSet(ctx context.Context, config pypi.QueryInput, expected []WheelAsset, queryTransport http.RoundTripper) error {
	return checkOperationalWheelSet(ctx, config, expected, queryTransport, false)
}

// CheckCompleteOperationalWheelSet re-observes the full expected file set
// after individual admitted transfers; it cannot by itself authorize History.
func CheckCompleteOperationalWheelSet(ctx context.Context, config pypi.QueryInput, expected []WheelAsset, queryTransport http.RoundTripper) error {
	return checkOperationalWheelSet(ctx, config, expected, queryTransport, true)
}

func checkOperationalWheelSet(ctx context.Context, config pypi.QueryInput, expected []WheelAsset, queryTransport http.RoundTripper, complete bool) error {
	if ctx == nil || config.APIBaseURL != "https://pypi.org" || queryTransport == nil || len(expected) == 0 {
		return fmt.Errorf("invalid production Wheel service coordinates")
	}
	version, revision := expected[0].Candidate.Version, expected[0].Candidate.Revision
	if version == "" || !exactWheelRevision.MatchString(revision) {
		return fmt.Errorf("invalid exact Wheel release source")
	}
	byName := map[string]WheelAsset{}
	byTarget := map[pypi.NativeTarget]bool{}
	for _, asset := range expected {
		c := asset.Candidate
		if c.Version != version || c.Revision != revision || c.Filename == "" || !strings.HasPrefix(c.Filename, "ptsip-"+version+"-") || !strings.HasSuffix(c.Filename, ".whl") || strings.ContainsAny(c.Filename, "/\\:\r\n") ||
			!exactWheelDigest.MatchString(c.BytesSHA256) || asset.Size <= 0 || asset.Size > 512<<20 || byName[c.Filename].Size != 0 || byTarget[c.Compatibility.NativeTarget] {
			return fmt.Errorf("invalid or duplicate exact Wheel service asset")
		}
		byName[c.Filename] = asset
		byTarget[c.Compatibility.NativeTarget] = true
	}
	observer, err := query.New(config, freshQueryTransport{queryTransport})
	if err != nil {
		return err
	}
	release, err := observer.Release(ctx, "ptsip", version)
	if err != nil {
		var absent query.LookupFailure
		if !complete && errors.As(err, &absent) && absent.HTTPStatus == http.StatusNotFound {
			return nil
		}
		return fmt.Errorf("cannot establish PyPI complete release state: %w", err)
	}
	for _, file := range release.Files {
		want, ok := byName[file.Name]
		if !ok || file.PackageType != "bdist_wheel" || file.Size != want.Size || file.Digests.SHA256 == nil || *file.Digests.SHA256 != want.Candidate.BytesSHA256 || file.Yanked == nil || *file.Yanked {
			return fmt.Errorf("unexpected or conflicting same-version PyPI file: %s", file.Name)
		}
	}
	if complete && len(release.Files) != len(expected) {
		return fmt.Errorf("complete expected PyPI file set not observed")
	}
	// Exact public bytes are independently checked for every pre-existing
	// Wheel, including targets that would otherwise be skipped as no-ops.
	for _, file := range release.Files {
		want := byName[file.Name]
		if present, err := observeCandidate(ctx, observer, want.Candidate, want.Size); err != nil || !present {
			return fmt.Errorf("same-version PyPI Wheel bytes not independently confirmed")
		}
	}
	return nil
}
