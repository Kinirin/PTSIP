package releasecontroller_test

import (
	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"strings"
	"testing"
)

func TestIndependentPresentationExactSource(t *testing.T) {
	root := testrepo.Root(t)
	head, e := release.Run(root, "git", "rev-parse", "HEAD")
	if e != nil {
		t.Fatal(e)
	}
	s, e := release.ReleaseRequest(root, "PTSIP_PACKAGE", "", "")
	if e != nil {
		t.Fatal(e)
	}
	source := strings.TrimSpace(string(head))
	result, e := release.PrepareIndependentPresentation(root, source, s.PackageBase)
	if e != nil || result.PublicationAuthorized || result.Source != source || result.Title != "PTSIP_Package "+s.PackageBase || !strings.Contains(result.Body, "# PTSIP Release") {
		t.Fatalf("presentation: %v", e)
	}
	for _, part := range s.Components {
		if !strings.Contains(result.Body, part.Version) {
			t.Fatalf("missing %s", part.ID)
		}
	}
	if strings.Contains(result.Body, "](../") {
		t.Fatal("release-relative documentation link remains")
	}
	for _, wrong := range []struct{ source, version string }{{strings.Repeat("0", 40), s.PackageBase}, {source, "0.0.0"}} {
		if r, e := release.PrepareIndependentPresentation(root, wrong.source, wrong.version); e == nil || r.PublicationAuthorized {
			t.Fatal("wrong source/version accepted")
		}
	}
}
