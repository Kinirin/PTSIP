package releasecontroller

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	ghpublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pypipublisher "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

type IndependentOperationResult struct {
	Service   string                     `json:"service"`
	Status    string                     `json:"status"`
	Admission boundary.AdmissionDecision `json:"admission"`
	Result    any                        `json:"result,omitempty"`
}

type publisherTransportFactory func(string) (http.RoundTripper, http.RoundTripper, error)

// ExecuteIndependentPublication is an operating entrypoint, not a release
// decision. It first binds caller coordinates to actual provider observations,
// then requires the separate normative gate. The fixture/preview path cannot
// create credential-bearing transports. Actual release finalization and
// History remain separate from individual distribution asset transfer.
func ExecuteIndependentPublication(root string, spec PreviewSpec, evidence *boundary.AdmissionEvidence) (IndependentOperationResult, error) {
	return executeIndependentPublication(root, spec, evidence, operationalTransports)
}

func executeIndependentPublication(root string, spec PreviewSpec, evidence *boundary.AdmissionEvidence, transports publisherTransportFactory) (IndependentOperationResult, error) {
	out := IndependentOperationResult{Service: spec.Service, Status: "BLOCKED", Admission: EvaluateAdmission(root, nil)}
	if spec.SchemaVersion != "ptsip-publisher-preview-spec/v1" || evidence == nil || evidence.Artifact == nil || evidence.Executor == nil {
		return out, fmt.Errorf("INDEPENDENT_PUBLICATION_EVIDENCE_REQUIRED")
	}
	scope := spec.Scope
	if err := scope.Check(); err != nil {
		return out, err
	}
	if evidence.Service != spec.Service || evidence.SourceSHA != scope.Source || evidence.HeadSHA != scope.Head || evidence.MainSHA != scope.Main ||
		evidence.Repository != scope.Repository || evidence.Ref != scope.Ref || evidence.Event != scope.Event ||
		evidence.ReleaseType != scope.ReleaseType || evidence.Version != scope.Version || evidence.Executor.Role != scope.Executor {
		return out, fmt.Errorf("INDEPENDENT_PUBLICATION_SCOPE_MISMATCH")
	}
	artifact := evidence.Artifact
	var candidatePath string
	switch spec.Service {
	case boundary.ServiceGitHub:
		if spec.GitHub == nil || spec.PyPI != nil {
			return out, fmt.Errorf("GITHUB_CANDIDATE_REQUIRED")
		}
		g := spec.GitHub
		if g.Candidate.FileName != artifact.FileName || g.Candidate.SHA256 != artifact.SHA256 || g.Evidence.ByteCount != artifact.SizeBytes ||
			g.Candidate.SourceRevision != artifact.SourceSHA || g.Candidate.Version != artifact.Version ||
			g.Candidate.Target.OS != strings.SplitN(artifact.Platform, "-", 2)[0] || g.Candidate.Target.Architecture != artifact.Architecture {
			return out, fmt.Errorf("GITHUB_CANDIDATE_EVIDENCE_MISMATCH")
		}
		candidatePath = g.ContentsPath
	case boundary.ServicePyPI:
		if spec.PyPI == nil || spec.GitHub != nil {
			return out, fmt.Errorf("PYPI_CANDIDATE_REQUIRED")
		}
		p := spec.PyPI
		if p.Candidate.Filename != artifact.FileName || p.Candidate.BytesSHA256 != artifact.SHA256 || p.Evidence.MeasuredSize != artifact.SizeBytes ||
			p.Candidate.Revision != artifact.SourceSHA || p.Candidate.Version != artifact.Version ||
			p.Candidate.Compatibility.NativeTarget.OS != strings.SplitN(artifact.Platform, "-", 2)[0] || p.Candidate.Compatibility.NativeTarget.Architecture != artifact.Architecture {
			return out, fmt.Errorf("PYPI_CANDIDATE_EVIDENCE_MISMATCH")
		}
		candidatePath = p.ContentsPath
	default:
		return out, fmt.Errorf("UNREGISTERED_INDEPENDENT_PUBLICATION_SERVICE")
	}
	if candidatePath == "" {
		return out, fmt.Errorf("INDEPENDENT_CANDIDATE_PATH_ABSENT")
	}
	if !filepath.IsAbs(candidatePath) {
		candidatePath = filepath.Join(root, candidatePath)
	}
	out.Admission = EvaluateRuntimeAdmission(root, evidence, candidatePath)
	if len(out.Admission.Unsatisfied) != 0 || out.Admission.Status != boundary.AdmissionStatusSatisfied {
		return out, fmt.Errorf("INDEPENDENT_PUBLICATION_RUNTIME_ADMISSION_UNRESOLVED")
	}
	// The runtime evaluator remains non-authorizing even when conditions are
	// all satisfied. Only the existing normative gate may grant execution.
	if err := boundary.RequirePublication(root); err != nil {
		return out, err
	}
	contents, err := os.Open(candidatePath)
	if err != nil {
		return out, err
	}
	defer contents.Close()
	if transports == nil {
		return out, fmt.Errorf("INDEPENDENT_PUBLICATION_TRANSPORT_ABSENT")
	}
	ctx := context.Background()
	switch spec.Service {
	case boundary.ServiceGitHub:
		g := spec.GitHub
		config, err := github.LoadConfig(root, github.ConfigPath)
		if err != nil {
			return out, err
		}
		pub := config.PublicationInput()
		// The existing source-bound tag and native build filename are checked,
		// never inferred from the release's editable presentation title.
		if pub.CredentialRef != "github.token" || pub.TagTemplate != "ptsip-release-{source_sha}" ||
			pub.AssetNameTemplate != "ptsip-{version}-{os}-{architecture}.zip" ||
			g.Candidate.FileName != fmt.Sprintf("ptsip-%s-%s-%s.zip", g.Candidate.Version, g.Candidate.Target.OS, g.Candidate.Target.Architecture) {
			return out, fmt.Errorf("GITHUB_OPERATIONAL_CONFIG_BINDING_UNRESOLVED")
		}
		queryTransport, uploadTransport, err := transports(spec.Service)
		if err != nil {
			return out, err
		}
		binding, err := ghpublisher.NewOperationalBinding(ctx, config.QueryInput(), "ptsip-release-"+scope.Source, queryTransport, uploadTransport, g.Evidence.ByteCount)
		if err != nil {
			return out, err
		}
		request := github.NativePackageRequest{Target: g.Target, ArchiveFormat: g.ArchiveFormat, SourceRevision: g.SourceRevision, Version: g.Version}
		checked := github.VerifiedReleasePackage{Package: g.Candidate, ByteCount: g.Evidence.ByteCount, CompositionPassed: g.Evidence.CompositionPassed, InstallSmoke: g.Evidence.InstallSmoke}
		result, err := ghpublisher.RunWithBinding(root, "publish", scope, request, g.Candidate, contents, checked, binding)
		out.Result = result
		if err != nil {
			return out, err
		}
	case boundary.ServicePyPI:
		p := spec.PyPI
		config, err := pypi.LoadConfig(root, pypi.ConfigPath)
		if err != nil {
			return out, err
		}
		pub := config.UploadInput()
		if pub.Repository != "pypi" || pub.Authentication.Method != "api_token" || pub.Authentication.SecretRef != "secrets.PYPI_API_TOKEN" {
			return out, fmt.Errorf("PYPI_OPERATIONAL_CONFIG_BINDING_UNRESOLVED")
		}
		queryTransport, uploadTransport, err := transports(spec.Service)
		if err != nil {
			return out, err
		}
		binding, err := pypipublisher.NewOperationalBinding(ctx, config.QueryInput(), queryTransport, uploadTransport, p.Evidence.MeasuredSize)
		if err != nil {
			return out, err
		}
		request := pypi.WheelProduction{Project: p.Project, Release: p.Release, GitCommit: p.GitCommit, RequestedTag: p.RequestedTag}
		checked := pypi.IndependentlyCheckedWheel{Wheel: p.Candidate, MeasuredSize: p.Evidence.MeasuredSize, ContentsPassed: p.Evidence.ContentsPassed, InstallResults: p.Evidence.InstallResults}
		result, err := pypipublisher.RunWithBinding(root, "publish", scope, request, p.Candidate, contents, checked, binding)
		out.Result = result
		if err != nil {
			return out, err
		}
	}
	out.Status = "ASSET_OPERATION_OBSERVED"
	return out, nil
}

// Runtime transports are constructed only after actual admission and config
// validation. Secrets are never persisted, logged, or read during a HOLD.
// Auth is confined to the registered HTTPS origin. No redirects are followed
// by the platform clients.
type restrictedPublisherTransport struct {
	base        http.RoundTripper
	host, token string
	basic       bool
}

func (t restrictedPublisherTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" || r.URL.Host != t.host || r.URL.User != nil {
		return nil, fmt.Errorf("publication transport origin rejected")
	}
	request := r.Clone(r.Context())
	if t.basic {
		request.SetBasicAuth("__token__", t.token)
	} else {
		request.Header.Set("Authorization", "Bearer "+t.token)
	}
	return t.base.RoundTrip(request)
}
func operationalTransports(service string) (http.RoundTripper, http.RoundTripper, error) {
	switch service {
	case boundary.ServiceGitHub:
		token, ok := os.LookupEnv("GH_TOKEN")
		if !ok || token == "" {
			return nil, nil, fmt.Errorf("registered GitHub runtime credential unavailable")
		}
		return restrictedPublisherTransport{base: http.DefaultTransport, host: "api.github.com", token: token},
			restrictedPublisherTransport{base: http.DefaultTransport, host: "uploads.github.com", token: token}, nil
	case boundary.ServicePyPI:
		token, ok := os.LookupEnv("PYPI_API_TOKEN")
		if !ok || token == "" {
			return nil, nil, fmt.Errorf("registered PyPI runtime credential unavailable")
		}
		return http.DefaultTransport, restrictedPublisherTransport{base: http.DefaultTransport, host: "upload.pypi.org", token: token, basic: true}, nil
	}
	return nil, nil, fmt.Errorf("unregistered publication transport")
}
