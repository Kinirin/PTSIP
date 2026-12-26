package releasecontroller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/dispatch"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pypihistory "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/history"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

// IndependentSelection selects existing verification records; it makes no
// assertions about the candidate, producer result, or execution authority.
type IndependentSelection struct {
	Service        string
	Platform       string
	RunID, Attempt int64
}

type IndependentMaterialization struct {
	Preview               PreviewSpec                `json:"preview"`
	Evidence              boundary.AdmissionEvidence `json:"evidence"`
	Producers             []ProducingArtifact        `json:"producers"`
	Status                string                     `json:"status"`
	PublicationAuthorized bool                       `json:"publication_authorized"`
}

var requiredNativeChecks = []string{"installed-version", "official-engine-installation", "common-contract-lookup", "registered-profile-verification"}

func verifyNativeChecks(checks map[string]bool) error {
	for _, name := range requiredNativeChecks {
		if !checks[name] {
			return fmt.Errorf("native verification measurement missing or failed: %s", name)
		}
	}
	for _, passed := range checks {
		if !passed {
			return fmt.Errorf("native verification measurement includes a failure")
		}
	}
	return nil
}

// ObserveIndependentCandidate uses injected read-only readers for testability.
// It verifies authenticated archive identity and exact typed producer/Build
// measurement consistency. Its output is only diagnostic until the actual
// production readers and current runtime request are independently checked.
func ObserveIndependentCandidate(root, source, version string, sel IndependentSelection, api ReleaseAPI, jobLog, archive func(int64) ([]byte, error)) (IndependentMaterialization, []byte, error) {
	out := IndependentMaterialization{Status: "BLOCKED"}
	fail := func(reason string) (IndependentMaterialization, []byte, error) {
		return out, nil, fmt.Errorf("INDEPENDENT_CANDIDATE_UNVERIFIED: %s", reason)
	}
	if api == nil || jobLog == nil || archive == nil || sel.RunID <= 0 || sel.Attempt <= 0 || !artifactSourcePattern.MatchString(source) || version != "0.3.8" {
		return fail("invalid expected source or verification coordinates")
	}
	var osName, arch, tag string
	switch sel.Platform {
	case "windows-amd64":
		osName, arch, tag = "windows", "amd64", "win_amd64"
	case "linux-amd64":
		osName, arch, tag = "linux", "amd64", "manylinux_2_34_x86_64"
	case "linux-arm64":
		osName, arch, tag = "linux", "arm64", "manylinux_2_34_aarch64"
	default:
		return fail("unregistered target")
	}
	a := &boundary.ArtifactIdentity{Service: sel.Service, SourceSHA: source, Version: version, Platform: sel.Platform, Architecture: arch, Stage: "VERIFIED"}
	ev := boundary.AdmissionEvidence{SchemaVersion: "ptsip-release-admission-evidence/v1", SourceSHA: source, Version: version, Service: sel.Service, Artifact: a}
	provenance := boundary.VerificationEvidence{Service: sel.Service, Platform: sel.Platform, SourceSHA: source, WorkflowRunID: sel.RunID, WorkflowRunAttempt: sel.Attempt, Origin: boundary.EvidenceOriginProducingJob, Result: "PASS"}
	job, step, name, err := candidateProducer(&ev, provenance)
	if err != nil {
		return fail(err.Error())
	}
	requiredStep := "Build the committed source and verify the isolated installation"
	if sel.Service == boundary.ServiceGitHub && sel.Platform == "linux-arm64" {
		requiredStep = "Build exact committed GitHub ZIP and verify native installation"
	}
	if sel.Service == boundary.ServicePyPI {
		requiredStep = "Bind exact native Wheel bytes to the successful verification"
	}
	proofOf := func(artifactName, uploadStep string) (ProducingArtifact, ActionArtifact, error) {
		artifact, err := runtimeArtifact(api, sel.RunID, artifactName)
		if err != nil {
			return ProducingArtifact{}, artifact, err
		}
		// Only the registered native ZIP path permits a successful isolated job in a failed run.
		scope := producingWholeRun
		if sel.Service == boundary.ServiceGitHub {
			scope = producingNativeZIP
		}
		proof, err := observeProducingArtifact(source, sel.RunID, sel.Attempt, job, uploadStep, artifact, api, jobLog, scope, requiredStep)
		return proof, artifact, err
	}
	proof, artifact, err := proofOf(name, step)
	if err != nil {
		return fail(err.Error())
	}
	out.Producers = append(out.Producers, proof)
	spec := PreviewSpec{SchemaVersion: "ptsip-publisher-preview-spec/v1", Service: sel.Service}
	if sel.Service == boundary.ServiceGitHub {
		a.FileName = "ptsip-" + version + "-" + sel.Platform + ".zip"
	} else if sel.Service == boundary.ServicePyPI {
		a.FileName = "ptsip-" + version + "-py3-none-" + tag + ".whl"
	} else {
		return fail("unregistered service")
	}
	members, err := runtimeArchiveMembers(artifact, archive, a.FileName, "native-install-test.log")
	if err != nil {
		return fail(err.Error())
	}
	raw := members[a.FileName]
	a.SHA256, a.SizeBytes = Digest(raw), int64(len(raw))
	if a.SizeBytes <= 0 {
		return fail("empty artifact")
	}
	log := string(members["native-install-test.log"])
	testName := "TestGitHubNativeBuildAndInstall"
	if sel.Service == boundary.ServicePyPI {
		testName = "TestPyPINativeBuildAndInstall"
	}
	if !strings.Contains(log, "--- PASS: "+testName+" (") || strings.Contains(log, "--- FAIL: "+testName) || strings.Contains(log, "--- SKIP: "+testName) || !strings.Contains(log, a.FileName+" sha256="+a.SHA256+" source="+source) {
		return fail("native log lacks exact successful artifact/install binding")
	}
	switch sel.Service {
	case boundary.ServiceGitHub:
		target := github.NativeTarget{OS: osName, Architecture: arch}
		candidate := github.NativePackage{FileName: a.FileName, Target: target, ArchiveFormat: "zip", SourceRevision: source, Version: version, SHA256: a.SHA256}
		request := github.NativePackageRequest{Target: target, ArchiveFormat: "zip", SourceRevision: source, Version: version}
		handoff, err := github.ValidateNativePackageOutput(request, candidate, bytes.NewReader(raw))
		if err != nil {
			return fail(err.Error())
		}
		var measurement []byte
		for _, line := range strings.Split(log, "\n") {
			if _, value, ok := strings.Cut(line, "publisher-github-measurement="); ok {
				if measurement != nil {
					return fail("ambiguous ZIP verification measurement")
				}
				measurement = []byte(strings.TrimSpace(value))
			}
		}
		if len(measurement) == 0 {
			return fail("authenticated ZIP independent measurement absent")
		}
		if _, err := jsondoc.Decode(measurement); err != nil {
			return fail("invalid ZIP measurement JSON")
		}
		var checked github.VerifiedReleasePackage
		decoder := json.NewDecoder(bytes.NewReader(measurement))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&checked); err != nil || checked.Package != candidate || checked.ByteCount != a.SizeBytes || !checked.CompositionPassed {
			return fail("ZIP measurement differs from exact candidate")
		}
		if err := verifyNativeChecks(checked.InstallSmoke); err != nil {
			return fail(err.Error())
		}
		if _, err := dispatch.PrepareGitHub(root, handoff, checked); err != nil {
			return fail(err.Error())
		}
		spec.GitHub = &GitHubPreviewSpec{Target: target, ArchiveFormat: "zip", SourceRevision: source, Version: version, Candidate: candidate, Evidence: GitHubPreviewEvidence{ByteCount: checked.ByteCount, CompositionPassed: checked.CompositionPassed, InstallSmoke: checked.InstallSmoke}}
	case boundary.ServicePyPI:
		config, err := pypi.LoadConfig(root, pypi.ConfigPath)
		if err != nil {
			return fail(err.Error())
		}
		target := pypi.WheelTarget{PythonTag: "py3", ABITag: "none", PlatformTag: tag, NativeTarget: pypi.NativeTarget{OS: osName, Architecture: arch}}
		if !slices.Contains(config.BuildInput().Targets, target) {
			return fail("target absent from operational configuration")
		}
		measurementName := "wheel-verification-" + sel.Platform + "-attempt-" + strconv.FormatInt(sel.Attempt, 10)
		measurementProof, measurement, err := proofOf(measurementName, "Preserve producer and independent Wheel measurements")
		if err != nil || measurementProof.JobID != proof.JobID {
			return fail("Wheel measurement and distribution archive do not bind same successful job")
		}
		measurementRaw, err := archive(measurement.ID)
		if err != nil || int64(len(measurementRaw)) > runtimeArchiveLimit || Digest(measurementRaw) != strings.TrimPrefix(measurement.Digest, "sha256:") {
			return fail("Wheel measurement archive bytes mismatch")
		}
		handoff, checked, err := pypihistory.CheckReports(config, "PTSIP", version, source, a.FileName, a.SHA256, target, measurementRaw, raw)
		if err != nil {
			return fail(err.Error())
		}
		if err := verifyNativeChecks(checked.InstallResults); err != nil {
			return fail(err.Error())
		}
		if _, err := dispatch.PreparePyPI(root, handoff, checked); err != nil {
			return fail(err.Error())
		}
		out.Producers = append(out.Producers, measurementProof)
		spec.PyPI = &PyPIPreviewSpec{Project: "PTSIP", Release: version, GitCommit: source, RequestedTag: target, Candidate: handoff.Wheel(), Evidence: PyPIPreviewEvidence{MeasuredSize: checked.MeasuredSize, ContentsPassed: checked.ContentsPassed, InstallResults: checked.InstallResults}}
	}
	provenance.ArtifactSHA256 = a.SHA256
	provenance.ProducingJob = job
	// All target coverage, including applicable independent source proof,
	// remains unresolved until the normative owner verifies the full service.
	// Never synthesize G02 target coverage from one verified candidate.
	for _, obligation := range []string{boundary.ObligationBuild, boundary.ObligationInstall, boundary.ObligationG06} {
		item := provenance
		item.Obligation = obligation
		ev.Verification = append(ev.Verification, item)
	}
	out.Preview, out.Evidence = spec, ev
	out.Status = "PARTIAL_EXACT_TARGET_VERIFIED"
	return out, raw, nil
}

// MaterializeIndependentCandidate is read-only with respect to provider state.
// It requires an actual current main release workflow request, then writes
// exact local bytes and candidate coordinates; it performs no publication.
func MaterializeIndependentCandidate(root, output string, selection IndependentSelection, role, destination string, dryRun bool, coverage ...boundary.TargetVerificationCoordinate) (IndependentMaterialization, error) {
	var result IndependentMaterialization
	source := os.Getenv("GITHUB_SHA")
	runID, err := strconv.ParseInt(os.Getenv("GITHUB_RUN_ID"), 10, 64)
	if err != nil {
		return result, fmt.Errorf("current release run absent")
	}
	attempt, err := strconv.ParseInt(os.Getenv("GITHUB_RUN_ATTEMPT"), 10, 64)
	if err != nil {
		return result, fmt.Errorf("current release attempt absent")
	}
	version, _, _, err := ReadSourcePackageVersion(root)
	if err != nil {
		return result, err
	}
	if len(coverage) > 0 || !dryRun {
		if err := validateCoverageCoordinates(coverage, selection.Platform, selection.RunID, selection.Attempt); err != nil {
			return result, err
		}
		if err := verifyReleaseTargetScope(root, selection.Service, version); err != nil {
			return result, err
		}
	}
	ev := boundary.AdmissionEvidence{TargetCoverage: coverage, Repository: "Kinirin/PTSIP", Ref: "refs/heads/main", Event: "workflow_dispatch", SourceSHA: source, HeadSHA: source, MainSHA: source, ReleaseType: "PTSIP_PACKAGE", Version: version, Destination: destination, Service: selection.Service,
		Executor: &boundary.ExecutorIdentityEvidence{Role: role, Repository: "Kinirin/PTSIP", WorkflowPath: ".github/workflows/tooling-release.yml", WorkflowRef: "refs/heads/main", Event: "workflow_dispatch", RunID: runID, RunAttempt: attempt, ProducingJob: "release-request-validation", ActorLogin: os.Getenv("GITHUB_ACTOR"), DelegationRef: "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220#execution_delegation"}}
	scope := boundary.ManualScope{Repository: ev.Repository, Ref: ev.Ref, Event: ev.Event, Executor: role, ReleaseType: ev.ReleaseType, Version: version, Source: source, Head: source, Main: source}
	if err := scope.Check(); err != nil || !currentRuntimeMatches(&ev) {
		return result, fmt.Errorf("current invocation is not a matching release workflow context")
	}
	if destination != "github-pypi" && !(destination == "github" && selection.Service == boundary.ServiceGitHub) && !(destination == "pypi" && selection.Service == boundary.ServicePyPI) {
		return result, fmt.Errorf("service differs from requested destination")
	}
	head, err := Run(root, "git", "rev-parse", "HEAD")
	if err != nil || strings.TrimSpace(string(head)) != source {
		return result, fmt.Errorf("checkout source differs")
	}
	status, err := Run(root, "git", "status", "--porcelain", "--untracked-files=no")
	if err != nil || len(bytes.TrimSpace(status)) != 0 {
		return result, fmt.Errorf("tracked checkout differs")
	}
	var main struct{ Object struct{ SHA string } }
	if err := GitHubReleaseAPI("GET", "repos/Kinirin/PTSIP/git/ref/heads/main", nil, &main); err != nil || main.Object.SHA != source {
		return result, fmt.Errorf("actual main revision unavailable or differs")
	}
	logReader := func(id int64) ([]byte, error) {
		return readRuntimeGH(root, 32*1024*1024, "--allow-escape-sequences", fmt.Sprintf("%s/jobs/%d/logs", provenanceRepo, id))
	}
	archiveReader := func(id int64) ([]byte, error) {
		return readRuntimeGH(root, runtimeArchiveLimit, fmt.Sprintf("%s/artifacts/%d/zip", provenanceRepo, id))
	}
	if err := observeReleaseRequestMode(&ev, GitHubReleaseAPI, logReader, archiveReader, dryRun); err != nil {
		return result, err
	}
	result, raw, err := ObserveIndependentCandidate(root, source, version, selection, GitHubReleaseAPI, logReader, archiveReader)
	if err != nil {
		return result, err
	}
	// Rebind independently observed coordinates to the exact authenticated
	// execution record. These records grant no authority.
	ev.SchemaVersion = result.Evidence.SchemaVersion
	ev.Artifact = result.Evidence.Artifact
	ev.Verification = result.Evidence.Verification
	result.Evidence = ev
	result.Preview.Scope = scope
	if output == "" {
		return result, fmt.Errorf("explicit output directory required")
	}
	dir, err := SafePath(root, output)
	if err != nil {
		return result, err
	}
	if err = os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
		return result, err
	}
	if err = os.Mkdir(dir, 0700); err != nil {
		return result, err
	}
	candidate := filepath.Join(dir, ev.Artifact.FileName)
	if err = os.WriteFile(candidate, raw, 0600); err != nil {
		return result, err
	}
	absoluteRoot, err := filepath.Abs(root)
	if err != nil {
		return result, err
	}
	absoluteCandidate, err := filepath.Abs(candidate)
	if err != nil {
		return result, err
	}
	relativeCandidate, err := filepath.Rel(absoluteRoot, absoluteCandidate)
	if err != nil || relativeCandidate == ".." || strings.HasPrefix(relativeCandidate, ".."+string(filepath.Separator)) {
		return result, fmt.Errorf("candidate outside repository-relative materialization path")
	}
	relativeCandidate = filepath.ToSlash(relativeCandidate)
	if result.Preview.GitHub != nil {
		result.Preview.GitHub.ContentsPath = relativeCandidate
	} else {
		result.Preview.PyPI.ContentsPath = relativeCandidate
	}
	preview, err := PreviewPublication(root, result.Preview)
	if err != nil || !preview.PreviewExecuted || preview.PublishExecuted || preview.PublicationAuthorized {
		return result, fmt.Errorf("independent exact candidate preview did not complete: %v", err)
	}
	for name, value := range map[string]any{"preview.json": result.Preview, "admission-evidence.json": result.Evidence, "materialization.json": result, "preview-result.json": preview} {
		if err := WriteJSON(filepath.Join(dir, name), value); err != nil {
			return result, err
		}
	}
	return result, nil
}
