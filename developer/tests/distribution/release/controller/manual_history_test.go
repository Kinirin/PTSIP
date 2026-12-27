package releasecontroller_test

import (
	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	spec "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
	"strings"
	"testing"
	"time"
)

func manualFixture(service string) release.ManualHistoryHandoff {
	sha := strings.Repeat("a", 40)
	prior := strings.Repeat("b", 40)
	h := release.ManualHistoryHandoff{Service: service, Source: sha, Version: "0.3.8", ObservedAt: time.Now().UTC(), Producers: map[string][]release.ProducingArtifact{}}
	platform, ref, priorRef := "github", "ptsip-release-"+sha, "ptsip-release-"+prior
	if service == boundary.ServicePyPI {
		platform, ref, priorRef = "pypi", "ptsip/0.3.8", "ptsip/0.3.8b5"
	}
	for i, target := range []string{"linux-amd64", "linux-arm64", "windows-amd64"} {
		name := "ptsip-0.3.8-" + target + ".zip"
		if service == boundary.ServicePyPI {
			name = "ptsip-0.3.8-py3-none-" + map[string]string{"linux-amd64": "manylinux_2_34_x86_64", "linux-arm64": "manylinux_2_34_aarch64", "windows-amd64": "win_amd64"}[target] + ".whl"
		}
		arch := strings.TrimPrefix(strings.TrimPrefix(target, "linux-"), "windows-")
		a := boundary.ArtifactIdentity{Service: service, FileName: name, SizeBytes: 10, SHA256: strings.Repeat("c", 64), SourceSHA: sha, Version: h.Version, Platform: target, Architecture: arch, Stage: "VERIFIED"}
		h.Artifacts = append(h.Artifacts, a)
		h.Coordinates = append(h.Coordinates, boundary.TargetVerificationCoordinate{Platform: target, WorkflowRunID: int64(i + 1), WorkflowRunAttempt: 1})
		h.Producers[target] = []release.ProducingArtifact{{SourceSHA: sha, RunID: int64(i + 1), Attempt: 1, ArtifactID: int64(i + 100)}}
		if target == "linux-amd64" {
			h.Previous.Candidate = spec.Publication{Platform: platform, Reference: ref, Version: h.Version, SourceSHA: sha, ArtifactName: name, ArtifactSHA256: a.SHA256}
		}
	}
	h.Previous.Previous = spec.Publication{Platform: platform, Reference: priorRef, Version: "0.3.8b5", SourceSHA: prior, ArtifactName: "ptsip-0.3.8b5-py3-none-manylinux_2_34_x86_64.whl", ArtifactSHA256: strings.Repeat("d", 64)}
	h.Previous.ComparisonReady = true
	h.Previous.HistoryReady = true
	return h
}
func TestMAN038PreservedHistorySelectorsAndServiceSet(t *testing.T) {
	for _, service := range []string{boundary.ServiceGitHub, boundary.ServicePyPI} {
		t.Run(service, func(t *testing.T) {
			h := manualFixture(service)
			if err := release.ValidateManualHistoryHandoff(h); err != nil {
				t.Fatal(err)
			}
			if err := release.CompareManualAssetSet(h.Artifacts, h.Artifacts, true); err != nil {
				t.Fatal(err)
			}
			if err := release.CompareManualAssetSet(h.Artifacts, h.Artifacts[:2], false); err != nil {
				t.Fatal(err)
			}
			if err := release.CompareManualAssetSet(h.Artifacts, h.Artifacts[:2], true); err == nil {
				t.Fatal("partial set admitted complete")
			}
			for _, mutate := range []func(*release.ManualHistoryHandoff){
				func(h *release.ManualHistoryHandoff) { h.Previous.Previous = h.Previous.Candidate },
				func(h *release.ManualHistoryHandoff) { h.Previous.Candidate.ArtifactSHA256 = strings.Repeat("f", 64) },
				func(h *release.ManualHistoryHandoff) { h.Artifacts[1] = h.Artifacts[0] },
				func(h *release.ManualHistoryHandoff) { h.Coordinates[1] = h.Coordinates[0] },
				func(h *release.ManualHistoryHandoff) { delete(h.Producers, "linux-arm64") },
				func(h *release.ManualHistoryHandoff) { h.PublicationAuthorized = true },
				func(h *release.ManualHistoryHandoff) { h.Previous.HistoryReady = false },
				func(h *release.ManualHistoryHandoff) {
					h.ObservedAssets = []boundary.ArtifactIdentity{{FileName: "conflict", SizeBytes: 2}}
				},
			} {
				bad := manualFixture(service)
				mutate(&bad)
				if err := release.ValidateManualHistoryHandoff(bad); err == nil {
					t.Fatal("invalid handoff accepted")
				}
				// An invalid input fails before any provider call or History write.
				out, err := release.ObserveManualHistory(t.TempDir(), bad)
				if err == nil || out.PublicationAuthorized || out.HistoryPersisted {
					t.Fatalf("invalid handoff executed: %+v %v", out, err)
				}
			}
			wrong := append([]boundary.ArtifactIdentity(nil), h.Artifacts...)
			wrong[1].SHA256 = strings.Repeat("e", 64)
			if release.CompareManualAssetSet(h.Artifacts, wrong, true) == nil {
				t.Fatal("digest conflict admitted")
			}
			wrong[1] = wrong[0]
			if release.CompareManualAssetSet(h.Artifacts, wrong, true) == nil {
				t.Fatal("duplicate observed asset admitted")
			}
			wrong = append(h.Artifacts, boundary.ArtifactIdentity{FileName: "extra", SizeBytes: 1})
			if release.CompareManualAssetSet(h.Artifacts, wrong, true) == nil {
				t.Fatal("unexpected asset admitted")
			}
		})
	}
}
