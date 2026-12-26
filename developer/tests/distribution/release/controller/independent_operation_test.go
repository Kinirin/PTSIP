package releasecontroller_test

import (
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

func TestIndependentOperationMissingEvidenceBlocks(t *testing.T) {
	for _, service := range []string{boundary.ServiceGitHub, boundary.ServicePyPI} {
		t.Run(service, func(t *testing.T) {
			out, err := release.ExecuteIndependentPublication(t.TempDir(), release.PreviewSpec{SchemaVersion: "ptsip-publisher-preview-spec/v1", Service: service}, nil)
			if err == nil || !strings.Contains(err.Error(), "INDEPENDENT_PUBLICATION_EVIDENCE_REQUIRED") || out.Status != "BLOCKED" || out.Result != nil {
				t.Fatalf("missing evidence permitted an action: %+v %v", out, err)
			}
		})
	}
}
