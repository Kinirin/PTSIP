// Package history joins PyPI facts and existing Build evidence for the product
// Specification consumer without owning publication or History materialization.
package history

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"regexp"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
)

var historyRevision = regexp.MustCompile(`^[a-f0-9]{40}$`)
var historyDigest = regexp.MustCompile(`^[a-f0-9]{64}$`)

// Observer adapts the production PyPI observation to Specification's
// existing PublishedWheelVerifier callback. The evidence function is a trusted
// composition dependency of the existing release evidence owner, not a public
// request field. It must independently acquire the producer handoff and the
// Build verifier's results for the selected artifact. This function checks
// their consistency, but does not authenticate an arbitrary evidence supplier.
// No operational supplier is registered here; nil fails closed.
func Observer(config pypi.Config, project string, transport http.RoundTripper,
	evidence func(context.Context, string, string, string, string, string) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error),
) func(context.Context, string, string, string, string, string, string) ([]byte, error) {
	settings := config.QueryInput()
	client, initErr := query.New(settings, transport)
	return func(ctx context.Context, platform, reference, version, revision, filename, digest string) ([]byte, error) {
		if initErr != nil || settings.APIBaseURL != "https://pypi.org" ||
			platform != "pypi" || reference != project+"/"+version || !historyRevision.MatchString(revision) ||
			!historyDigest.MatchString(digest) {
			return nil, fmt.Errorf("invalid production PyPI history publication coordinates")
		}
		if evidence == nil {
			return nil, fmt.Errorf("independent wheel source evidence owner is not connected")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		handoff, independent, err := evidence(ctx, project, version, revision, filename, digest)
		if err != nil {
			return nil, fmt.Errorf("independent wheel source evidence unavailable: %w", err)
		}
		wheel := handoff.Wheel()
		if wheel.Revision != revision || wheel.Version != version || wheel.Filename != filename || wheel.BytesSHA256 != digest {
			return nil, fmt.Errorf("producer wheel differs from selected history publication")
		}
		if err := config.CheckIndependentWheel(handoff, independent); err != nil {
			return nil, err
		}
		body, err := client.ObserveWheel(ctx, project, version, filename)
		if err != nil {
			return nil, err
		}
		if int64(len(body)) != handoff.Size() || fmt.Sprintf("%x", sha256.Sum256(body)) != digest {
			return nil, fmt.Errorf("actual published wheel differs from independently verified wheel")
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		return body, nil
	}
}
