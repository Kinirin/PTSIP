package router_test

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	githubpublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pypipublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

const publisherPlan = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
const publisherPolicy = "developer/policy/ARCH/MPD-ARCH-5000.yaml"

func publisherFixture(t *testing.T) (string, string) {
	t.Helper()
	root, route := routerFixture(t)
	testrepo.CopyFiles(t, testrepo.Open(root), boundary.AdmissionPath, boundary.Path, publisherPlan, publisherPolicy)
	alignPublisherPlan(t, root)
	return root, route
}

// alignPublisherPlan applies the Option B plan projection to an isolated test
// fixture copy only. The official plan is retained by Agent 3.
func alignPublisherPlan(t *testing.T, root string) {
	t.Helper()
	replacePublisherFile(t, root, publisherPlan, `executor: "AGENT_1"`, `executor: "PROJECT_OWNER_OR_AGENT_1"`)
	replacePublisherFile(t, root, publisherPlan, `policy_revision: "d88453daf5f686d9e6e80cc5303b526ab4394224"`, `policy_revision: "284463559e294c12407d22620b9693f5480c335c"`)
}

func publisherScope(sha string) boundary.ManualScope {
	return boundary.ManualScope{Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch", Executor: "AGENT_1", ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8", Head: sha, Main: sha, Source: sha}
}

func replacePublisherFile(t *testing.T, root, path, old, replacement string) {
	t.Helper()
	name := filepath.Join(root, path)
	raw, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(string(raw), old, replacement)
	if changed == string(raw) {
		t.Fatalf("fixture mutation absent: %s", path)
	}
	if err := os.WriteFile(name, []byte(changed), 0600); err != nil {
		t.Fatal(err)
	}
}

func assertGitHubPreview(t *testing.T, out github.ReleasePreparation, err error) {
	t.Helper()
	if err != nil || !out.BuildVerified || out.PublicationAction != "not_executed" || out.Admission.Code != "GITHUB_PUBLICATION_ADMISSION_PENDING" {
		t.Fatalf("GitHub preview mismatch: %+v %v", out, err)
	}
}
func assertPyPIPreview(t *testing.T, out pypi.UploadPreview, err error) {
	t.Helper()
	if err != nil || out.Verification != "own-build-verified" || out.UploadPerformed || out.UnresolvedGateway.Kind != "upload-admission-unresolved" {
		t.Fatalf("PyPI preview mismatch: %+v %v", out, err)
	}
}
func assertGitHubRejected(t *testing.T, out github.ReleasePreparation, err error, checked bool) {
	t.Helper()
	if err == nil || out.BuildVerified != checked || (out.PublicationAction != "" && out.PublicationAction != "not_executed") {
		t.Fatalf("GitHub did not fail closed: %+v %v", out, err)
	}
}
func assertPyPIRejected(t *testing.T, out pypi.UploadPreview, err error, checked bool) {
	t.Helper()
	if err == nil || (out.Verification == "own-build-verified") != checked || out.UploadPerformed {
		t.Fatalf("PyPI did not fail closed: %+v %v", out, err)
	}
}

// No other platform configuration or evidence is needed. These fixtures are
// synthetic candidate checks only, not authenticated native-build evidence.
func TestIndependentPublisherGitHub(t *testing.T) {
	root, route := publisherFixture(t)
	_, ev := githubPreparationFixture(t, root)
	p := ev.Package
	s := publisherScope(p.SourceRevision)
	req := github.NativePackageRequest{Target: p.Target, ArchiveFormat: p.ArchiveFormat, SourceRevision: p.SourceRevision, Version: p.Version}
	invoke := func(mode string, scope boundary.ManualScope, contents io.Reader, evidence github.VerifiedReleasePackage) (github.ReleasePreparation, error) {
		return githubpublisher.Run(root, mode, scope, req, p, contents, evidence)
	}
	preview := func(t *testing.T) {
		t.Helper()
		out, err := invoke("dry-run", s, strings.NewReader("fixture-native-package"), ev)
		assertGitHubPreview(t, out, err)
		if out.Package != p {
			t.Fatal("GitHub result lost exact candidate identity")
		}
	}
	t.Run("other_platform_absent", preview)
	t.Run("other_platform_invalid", func(t *testing.T) {
		writeInvalidPreparationConfig(t, root, pypi.ConfigPath)
		if _, err := dispatch.PreparePyPI(root, pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}); err == nil {
			t.Fatal("invalid PyPI control accepted")
		}
		preview(t)
	})
	t.Run("other_verification_failed", func(t *testing.T) {
		_, other := pypiPreparationFixture(t, root)
		replacePublisherFile(t, root, pypi.ConfigPath, "testpypi", "pypi")
		replacePublisherFile(t, root, pypi.ConfigPath, "test.pypi.org", "pypi.org")
		w := other.Wheel
		req := pypi.WheelProduction{Project: "PTSIP", Release: w.Version, GitCommit: w.Revision, RequestedTag: w.Compatibility}
		out, err := pypipublisher.Run(root, "dry-run", publisherScope(w.Revision), req, w, strings.NewReader("fixture-wheel-bytes"), other)
		assertPyPIPreview(t, out, err)
		other.ContentsPassed = false
		out, err = pypipublisher.Run(root, "dry-run", publisherScope(w.Revision), req, w, strings.NewReader("fixture-wheel-bytes"), other)
		assertPyPIRejected(t, out, err, false)
		preview(t)
	})
	t.Run("other_route_invalid", func(t *testing.T) {
		replacePublisherFile(t, root, dispatch.RoutingPath, "pypi.InspectDistribution", "github.CheckConfiguration")
		preview(t)
	})
	t.Run("own_route_invalid", func(t *testing.T) {
		replacePublisherFile(t, root, dispatch.RoutingPath, github.ConfigPath, pypi.ConfigPath)
		out, err := invoke("dry-run", s, strings.NewReader("fixture-native-package"), ev)
		assertGitHubRejected(t, out, err, false)
		if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(route), 0600); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("non_zip", func(t *testing.T) {
		bad, r, proof := p, req, ev
		bad.FileName, bad.ArchiveFormat, r.ArchiveFormat = "fixture.tar.gz", "tar.gz", "tar.gz"
		proof.Package = bad
		out, err := githubpublisher.Run(root, "dry-run", s, r, bad, strings.NewReader("fixture-native-package"), proof)
		assertGitHubRejected(t, out, err, false)
	})
	t.Run("wrong_bytes", func(t *testing.T) {
		out, err := invoke("dry-run", s, strings.NewReader("tampered"), ev)
		assertGitHubRejected(t, out, err, false)
	})
	t.Run("missing_bytes", func(t *testing.T) {
		out, err := invoke("dry-run", s, nil, ev)
		assertGitHubRejected(t, out, err, false)
	})
	t.Run("wrong_independent_digest", func(t *testing.T) {
		bad := ev
		bad.Package.SHA256 = strings.Repeat("0", 64)
		out, err := invoke("dry-run", s, strings.NewReader("fixture-native-package"), bad)
		assertGitHubRejected(t, out, err, false)
	})
	t.Run("missing_independent_evidence", func(t *testing.T) {
		out, err := invoke("dry-run", s, strings.NewReader("fixture-native-package"), github.VerifiedReleasePackage{})
		assertGitHubRejected(t, out, err, false)
	})
	t.Run("missing_install", func(t *testing.T) {
		bad := ev
		bad.InstallSmoke = nil
		out, err := invoke("dry-run", s, strings.NewReader("fixture-native-package"), bad)
		assertGitHubRejected(t, out, err, false)
	})
	t.Run("publish_hold", func(t *testing.T) {
		out, err := invoke("publish", s, strings.NewReader("fixture-native-package"), ev)
		assertGitHubRejected(t, out, err, true)
		if !strings.Contains(err.Error(), "G04 plan=HOLD") {
			t.Fatal(out)
		}
	})
	publisherNegativeScope(t, root, s, func(t *testing.T, mode string, scope boundary.ManualScope) {
		out, err := invoke(mode, scope, strings.NewReader("fixture-native-package"), ev)
		assertGitHubRejected(t, out, err, false)
	})
}

func TestIndependentPublisherPyPI(t *testing.T) {
	root, route := publisherFixture(t)
	_, ev := pypiPreparationFixture(t, root)
	// The existing test fixture targets TestPyPI. Temporary SRC-0009 covers
	// PyPI only; test the rejected index before selecting the fixture's real
	// index coordinates. No requests or credentials are used.
	w := ev.Wheel
	s := publisherScope(w.Revision)
	req := pypi.WheelProduction{Project: "PTSIP", Release: w.Version, GitCommit: w.Revision, RequestedTag: w.Compatibility}
	invoke := func(mode string, scope boundary.ManualScope, contents io.Reader, evidence pypi.IndependentlyCheckedWheel) (pypi.UploadPreview, error) {
		return pypipublisher.Run(root, mode, scope, req, w, contents, evidence)
	}
	out, err := invoke("dry-run", s, strings.NewReader("fixture-wheel-bytes"), ev)
	assertPyPIRejected(t, out, err, false)
	replacePublisherFile(t, root, pypi.ConfigPath, "testpypi", "pypi")
	replacePublisherFile(t, root, pypi.ConfigPath, "test.pypi.org", "pypi.org")
	preview := func(t *testing.T) {
		t.Helper()
		out, err := invoke("dry-run", s, strings.NewReader("fixture-wheel-bytes"), ev)
		assertPyPIPreview(t, out, err)
		if out.Candidate != w {
			t.Fatal("PyPI result lost exact candidate identity")
		}
	}
	t.Run("other_platform_absent", preview)
	t.Run("other_platform_invalid", func(t *testing.T) {
		writeInvalidPreparationConfig(t, root, github.ConfigPath)
		if _, err := dispatch.PrepareGitHub(root, github.NativePackageHandoff{}, github.VerifiedReleasePackage{}); err == nil {
			t.Fatal("invalid GitHub control accepted")
		}
		preview(t)
	})
	t.Run("other_verification_failed", func(t *testing.T) {
		_, other := githubPreparationFixture(t, root)
		p := other.Package
		req := github.NativePackageRequest{Target: p.Target, ArchiveFormat: p.ArchiveFormat, SourceRevision: p.SourceRevision, Version: p.Version}
		out, err := githubpublisher.Run(root, "dry-run", publisherScope(p.SourceRevision), req, p, strings.NewReader("fixture-native-package"), other)
		assertGitHubPreview(t, out, err)
		other.CompositionPassed = false
		out, err = githubpublisher.Run(root, "dry-run", publisherScope(p.SourceRevision), req, p, strings.NewReader("fixture-native-package"), other)
		assertGitHubRejected(t, out, err, false)
		preview(t)
	})
	t.Run("other_route_invalid", func(t *testing.T) {
		replacePublisherFile(t, root, dispatch.RoutingPath, "github.CheckConfiguration", "pypi.InspectDistribution")
		preview(t)
	})
	t.Run("own_route_invalid", func(t *testing.T) {
		replacePublisherFile(t, root, dispatch.RoutingPath, pypi.ConfigPath, github.ConfigPath)
		out, err := invoke("dry-run", s, strings.NewReader("fixture-wheel-bytes"), ev)
		assertPyPIRejected(t, out, err, false)
		if err := os.WriteFile(filepath.Join(root, dispatch.RoutingPath), []byte(route), 0600); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("source_distribution", func(t *testing.T) {
		bad, proof := w, ev
		bad.Filename = "ptsip-0.3.8.tar.gz"
		proof.Wheel = bad
		out, err := pypipublisher.Run(root, "dry-run", s, req, bad, strings.NewReader("fixture-wheel-bytes"), proof)
		assertPyPIRejected(t, out, err, false)
	})
	t.Run("wrong_bytes", func(t *testing.T) {
		out, err := invoke("dry-run", s, strings.NewReader("tampered"), ev)
		assertPyPIRejected(t, out, err, false)
	})
	t.Run("missing_bytes", func(t *testing.T) {
		out, err := invoke("dry-run", s, nil, ev)
		assertPyPIRejected(t, out, err, false)
	})
	t.Run("wrong_independent_digest", func(t *testing.T) {
		bad := ev
		bad.Wheel.BytesSHA256 = strings.Repeat("0", 64)
		out, err := invoke("dry-run", s, strings.NewReader("fixture-wheel-bytes"), bad)
		assertPyPIRejected(t, out, err, false)
	})
	t.Run("missing_independent_evidence", func(t *testing.T) {
		out, err := invoke("dry-run", s, strings.NewReader("fixture-wheel-bytes"), pypi.IndependentlyCheckedWheel{})
		assertPyPIRejected(t, out, err, false)
	})
	t.Run("missing_install", func(t *testing.T) {
		bad := ev
		bad.InstallResults = nil
		out, err := invoke("dry-run", s, strings.NewReader("fixture-wheel-bytes"), bad)
		assertPyPIRejected(t, out, err, false)
	})
	t.Run("publish_hold", func(t *testing.T) {
		out, err := invoke("publish", s, strings.NewReader("fixture-wheel-bytes"), ev)
		assertPyPIRejected(t, out, err, true)
		if !strings.Contains(err.Error(), "G04 plan=HOLD") {
			t.Fatal(out)
		}
	})
	publisherNegativeScope(t, root, s, func(t *testing.T, mode string, scope boundary.ManualScope) {
		out, err := invoke(mode, scope, strings.NewReader("fixture-wheel-bytes"), ev)
		assertPyPIRejected(t, out, err, false)
	})
}

func publisherNegativeScope(t *testing.T, root string, scope boundary.ManualScope, reject func(*testing.T, string, boundary.ManualScope)) {
	t.Helper()
	for _, c := range []struct {
		name   string
		change func(*boundary.ManualScope)
	}{
		{"wrong_executor", func(s *boundary.ManualScope) { s.Executor = "AGENT_2" }},
		{"wrong_scope", func(s *boundary.ManualScope) { s.Ref = "refs/heads/work" }},
		{"wrong_release_type", func(s *boundary.ManualScope) { s.ReleaseType = "ENGINE_ONLY" }},
		{"wrong_version", func(s *boundary.ManualScope) { s.Version = "0.3.9" }},
		{"automatic_trigger", func(s *boundary.ManualScope) { s.Event = "push" }},
		{"revoked", func(s *boundary.ManualScope) { s.Revoked = true }},
		{"completed", func(s *boundary.ManualScope) { s.Completed = true }},
		{"redelegated", func(s *boundary.ManualScope) { s.Redelegated = true }},
		{"different_source", func(s *boundary.ManualScope) {
			s.Source = strings.Repeat("c", 40)
			s.Head = s.Source
			s.Main = s.Source
		}},
		{"missing_main", func(s *boundary.ManualScope) { s.Main = "" }},
	} {
		t.Run(c.name, func(t *testing.T) {
			bad := scope
			c.change(&bad)
			reject(t, "dry-run", bad)
			reject(t, "publish", bad)
		})
	}
	t.Run("unknown_mode", func(t *testing.T) { reject(t, "upload", scope) })
	for _, c := range []struct{ name, path, old, replacement string }{
		{"unapproved_implementation", publisherPlan, "OWNER_APPROVED_BR16_A01_A06_20261220", "PENDING"},
		{"invalid_implementation_scope", publisherPlan, "APPROVED_BR16_A01_A06_IMPLEMENTATION_ONLY", "PUBLICATION"},
		{"hold_removed", publisherPlan, `current_dispatch_and_publication: "HOLD"`, `current_dispatch_and_publication: "ALLOW"`},
		{"agent1_only_plan", publisherPlan, `executor: "PROJECT_OWNER_OR_AGENT_1"`, `executor: "AGENT_1"`},
		{"old_policy_revision", publisherPlan, `policy_revision: "284463559e294c12407d22620b9693f5480c335c"`, `policy_revision: "d88453daf5f686d9e6e80cc5303b526ab4394224"`},
		{"changed_owner_policy", publisherPolicy, "VALID_EXPLICIT_OWNER_RELEASE_APPROVAL", "WAIVED"},
		{"forged_contract", boundary.AdmissionPath, `"publication_authorized": false`, `"publication_authorized": true`},
	} {
		t.Run(c.name, func(t *testing.T) {
			name := filepath.Join(root, c.path)
			raw, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.WriteFile(name, raw, 0600); err != nil {
					t.Error(err)
				}
			})
			replacePublisherFile(t, root, c.path, c.old, c.replacement)
			reject(t, "dry-run", scope)
			reject(t, "publish", scope)
		})
	}
	t.Run("missing_contract", func(t *testing.T) {
		name := filepath.Join(root, boundary.AdmissionPath)
		if err := os.Remove(name); err != nil {
			t.Fatal(err)
		}
		reject(t, "dry-run", scope)
		reject(t, "publish", scope)
	})
}
