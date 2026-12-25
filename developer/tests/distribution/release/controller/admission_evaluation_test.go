package releasecontroller_test

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	release "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

const (
	controllerPlanPath   = "developer/planning/0.3.8/build-release-platform-reconstruction.yaml"
	controllerPolicyPath = "developer/policy/ARCH/MPD-ARCH-5000.yaml"
	previewSHA           = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
)

func TestEvaluateAdmissionOfficialRootIsBlockedAndNonPublishing(t *testing.T) {
	root := testrepo.Root(t)
	decision := release.EvaluateAdmission(root, nil)
	if decision.Status != boundary.AdmissionStatusBlocked || decision.PublicationAuthorized {
		t.Fatalf("official root admission = %+v", decision)
	}
	if len(decision.Conditions) != 5 {
		t.Fatalf("expected five required conditions, got %d", len(decision.Conditions))
	}
	if decision.EffectivePlanState != "HOLD" || decision.AutomaticPublication != "SUSPENDED" {
		t.Fatalf("hold/suspension not reported: %+v", decision)
	}
	if decision.NormativeIdentityBinding != "UNRESOLVED_NO_NORMATIVE_IDENTITY_MAPPING" {
		t.Fatalf("identity binding should be unresolved: %s", decision.NormativeIdentityBinding)
	}
	if err := release.AdmitCTRLPublicationPolicy(root); err == nil || !strings.Contains(err.Error(), "RELEASE_PUBLICATION_BLOCKED") {
		t.Fatalf("official admission gate: %v", err)
	}
}

func writeControllerPreviewFixture(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	repo := testrepo.Open(root)
	testrepo.CopyTree(t, repo, ".ptsip/contracts/release")
	testrepo.CopyFiles(t, repo, controllerPolicyPath, controllerPlanPath, ".github/config-release.json",
		".github/release-config/github.schema.json", ".github/release-config/pypi.schema.json")
	// Isolated fixture plan alignment only (Option B). Official plan untouched.
	planFile := filepath.Join(root, controllerPlanPath)
	raw, err := os.ReadFile(planFile)
	if err != nil {
		t.Fatal(err)
	}
	aligned := strings.Replace(string(raw), `executor: "AGENT_1"`, `executor: "PROJECT_OWNER_OR_AGENT_1"`, 1)
	aligned = strings.Replace(aligned, `policy_revision: "d88453daf5f686d9e6e80cc5303b526ab4394224"`, `policy_revision: "284463559e294c12407d22620b9693f5480c335c"`, 1)
	if aligned == string(raw) {
		t.Fatal("fixture plan alignment replacement absent")
	}
	if err := os.WriteFile(planFile, []byte(aligned), 0644); err != nil {
		t.Fatal(err)
	}
	for _, platform := range []string{"github", "pypi"} {
		source := filepath.Join(testrepo.Root(t), "developer/tests/build", platform, "testdata", platform+".json")
		config, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		if platform == "pypi" {
			config = []byte(strings.NewReplacer("testpypi", "pypi", "test.pypi.org", "pypi.org").Replace(string(config)))
		}
		target := filepath.Join(root, ".github/release-config", platform+".json")
		if err := os.WriteFile(target, config, 0644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestPreviewPublicationOfficialRootFailsClosed(t *testing.T) {
	root := testrepo.Root(t)
	contents := "fixture-native-package"
	contentsFile := filepath.Join(t.TempDir(), "fixture.zip")
	if err := os.WriteFile(contentsFile, []byte(contents), 0644); err != nil {
		t.Fatal(err)
	}
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
	candidate := github.NativePackage{
		FileName: "fixture.zip", Target: github.NativeTarget{OS: "windows", Architecture: "amd64"},
		ArchiveFormat: "zip", SourceRevision: previewSHA, Version: "0.3.8", SHA256: digest,
	}
	spec := release.PreviewSpec{
		SchemaVersion: "ptsip-publisher-preview-spec/v1", Service: boundary.ServiceGitHub,
		Scope: boundary.ManualScope{
			Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch", Executor: "AGENT_1",
			ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8", Head: previewSHA, Main: previewSHA, Source: previewSHA,
		},
		GitHub: &release.GitHubPreviewSpec{
			Target: candidate.Target, ArchiveFormat: "zip", SourceRevision: previewSHA, Version: "0.3.8",
			Candidate: candidate, ContentsPath: contentsFile,
			Evidence: release.GitHubPreviewEvidence{ByteCount: int64(len(contents)), CompositionPassed: true, InstallSmoke: map[string]bool{"fixture-native-start": true}},
		},
	}
	result, err := release.PreviewPublication(root, spec)
	if err == nil {
		t.Fatal("official root preview unexpectedly succeeded")
	}
	if result.PreviewExecuted || result.PublishExecuted || result.PublicationAuthorized {
		t.Fatalf("official preview reached execution: %+v", result)
	}
}

func TestPreviewPublicationIsolatedFixtureIsNonPublishing(t *testing.T) {
	t.Run("github", func(t *testing.T) {
		root := writeControllerPreviewFixture(t)
		contents := "fixture-native-package"
		if err := os.MkdirAll(filepath.Join(root, ".artifacts/candidate"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".artifacts/candidate/fixture.zip"), []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
		candidate := github.NativePackage{
			FileName: "fixture.zip", Target: github.NativeTarget{OS: "windows", Architecture: "amd64"},
			ArchiveFormat: "zip", SourceRevision: previewSHA, Version: "0.3.8", SHA256: digest,
		}
		spec := release.PreviewSpec{
			SchemaVersion: "ptsip-publisher-preview-spec/v1", Service: boundary.ServiceGitHub,
			Scope: boundary.ManualScope{
				Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch", Executor: "AGENT_1",
				ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8", Head: previewSHA, Main: previewSHA, Source: previewSHA,
			},
			GitHub: &release.GitHubPreviewSpec{
				Target: candidate.Target, ArchiveFormat: "zip", SourceRevision: previewSHA, Version: "0.3.8",
				Candidate: candidate, ContentsPath: ".artifacts/candidate/fixture.zip",
				Evidence: release.GitHubPreviewEvidence{ByteCount: int64(len(contents)), CompositionPassed: true, InstallSmoke: map[string]bool{"fixture-native-start": true}},
			},
		}
		result, err := release.PreviewPublication(root, spec)
		if err != nil {
			t.Fatal(err)
		}
		if !result.PreviewExecuted || result.PublishExecuted || result.PublicationAuthorized || result.Mode != "dry-run" {
			t.Fatalf("GitHub preview result = %+v", result)
		}
		prepared, ok := result.Result.(github.ReleasePreparation)
		if !ok || !prepared.BuildVerified || prepared.PublicationAction != "not_executed" || prepared.Admission.Code != "GITHUB_PUBLICATION_ADMISSION_PENDING" {
			t.Fatalf("GitHub preparation = %+v", result.Result)
		}
		encoded, err := json.Marshal(result)
		if err != nil || !strings.Contains(string(encoded), `"publication_authorized":false`) {
			t.Fatalf("preview result JSON: %s %v", encoded, err)
		}
	})

	t.Run("pypi", func(t *testing.T) {
		root := writeControllerPreviewFixture(t)
		contents := "fixture-wheel-bytes"
		if err := os.MkdirAll(filepath.Join(root, ".artifacts/candidate"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, ".artifacts/candidate/fixture.whl"), []byte(contents), 0644); err != nil {
			t.Fatal(err)
		}
		digest := fmt.Sprintf("%x", sha256.Sum256([]byte(contents)))
		tag := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: "win_amd64", NativeTarget: pypi.NativeTarget{OS: "windows", Architecture: "amd64"}}
		candidate := pypi.WheelFile{Filename: "ptsip-0.3.8-py3-none-win_amd64.whl", Compatibility: tag, Revision: previewSHA, Version: "0.3.8", BytesSHA256: digest}
		spec := release.PreviewSpec{
			SchemaVersion: "ptsip-publisher-preview-spec/v1", Service: boundary.ServicePyPI,
			Scope: boundary.ManualScope{
				Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch", Executor: "AGENT_1",
				ReleaseType: "PTSIP_PACKAGE", Version: "0.3.8", Head: previewSHA, Main: previewSHA, Source: previewSHA,
			},
			PyPI: &release.PyPIPreviewSpec{
				Project: "PTSIP", Release: "0.3.8", GitCommit: previewSHA, RequestedTag: tag,
				Candidate: candidate, ContentsPath: ".artifacts/candidate/fixture.whl",
				Evidence: release.PyPIPreviewEvidence{MeasuredSize: int64(len(contents)), ContentsPassed: true, InstallResults: map[string]bool{"fixture-wheel-start": true}},
			},
		}
		result, err := release.PreviewPublication(root, spec)
		if err != nil {
			t.Fatal(err)
		}
		if !result.PreviewExecuted || result.PublishExecuted || result.PublicationAuthorized || result.Mode != "dry-run" {
			t.Fatalf("PyPI preview result = %+v", result)
		}
		prepared, ok := result.Result.(pypi.UploadPreview)
		if !ok || prepared.Verification != "own-build-verified" || prepared.UploadPerformed || prepared.UnresolvedGateway.Kind != "upload-admission-unresolved" {
			t.Fatalf("PyPI preview = %+v", result.Result)
		}
	})
}
