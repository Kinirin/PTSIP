package releasecontroller

import (
	"bytes"
	"context"
	"fmt"
	"os"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/internal/operationalgrant"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	ghpub "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	pypipub "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/publisher"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/boundary"
)

type admittedServiceAsset struct {
	spec   PreviewSpec
	permit operationalgrant.Permit
	claim  operationalgrant.Binding
}

// executeServiceTransfers is the existing independent service transport join.
// It requires every exact target grant and complete authenticated presentation/
// History preparation upstream. No credential is obtained before all grants
// are rechecked. The current HOLD and unresolved History preflight make this
// path unreachable in the preparation candidate.
func executeServiceTransfers(root, service string, assets []admittedServiceAsset, presentation *IndependentPresentation, transports publisherTransportFactory) error {
	if len(assets) != len(approvedReleaseTargets) || transports == nil {
		return fmt.Errorf("complete service admission required")
	}
	seen := map[string]bool{}
	captured := map[string][]byte{}
	for _, a := range assets {
		if a.claim.Service != service || seen[a.claim.Platform] || a.spec.Service != service {
			return fmt.Errorf("inconsistent service asset grant")
		}
		seen[a.claim.Platform] = true
		if err := boundary.RequireOperationalPublication(root, a.permit, a.claim); err != nil {
			return err
		}
		var ref string
		if service == boundary.ServiceGitHub && a.spec.GitHub != nil {
			ref = a.spec.GitHub.ContentsPath
		}
		if service == boundary.ServicePyPI && a.spec.PyPI != nil {
			ref = a.spec.PyPI.ContentsPath
		}
		name, err := SafePath(root, ref)
		if err != nil {
			return err
		}
		info, err := os.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() != a.claim.SizeBytes || info.Size() > runtimeMemberLimit {
			return fmt.Errorf("service artifact is not the exact regular candidate")
		}
		raw, err := os.ReadFile(name)
		if err != nil || int64(len(raw)) != a.claim.SizeBytes || Digest(raw) != a.claim.SHA256 {
			return fmt.Errorf("service artifact bytes differ before transport")
		}
		captured[a.claim.Platform] = raw
	}
	for _, target := range approvedReleaseTargets {
		if !seen[target] {
			return fmt.Errorf("incomplete exact service target grant")
		}
	}
	ctx := context.Background()
	switch service {
	case boundary.ServiceGitHub:
		if presentation == nil || presentation.Source != assets[0].claim.SourceSHA || presentation.Version != assets[0].claim.Version || presentation.Title != "PTSIP_Package "+presentation.Version || presentation.Body == "" || presentation.PublicationAuthorized {
			return fmt.Errorf("source-bound GitHub release presentation required")
		}
		config, err := github.LoadConfig(root, github.ConfigPath)
		if err != nil {
			return err
		}
		carrier := ghpub.CarrierSpec{Source: presentation.Source, Version: presentation.Version, Body: presentation.Body}
		for _, a := range assets {
			if a.spec.GitHub == nil {
				return fmt.Errorf("missing exact GitHub candidate")
			}
			carrier.Assets = append(carrier.Assets, ghpub.CarrierAsset{Name: a.claim.FileName, SHA256: a.claim.SHA256, Size: a.claim.SizeBytes})
		}
		query, upload, err := transports(service)
		if err != nil {
			return err
		}
		if _, err = ghpub.EnsureDraftCarrier(ctx, config.QueryInput(), carrier, query); err != nil {
			return err
		}
		for _, a := range assets {
			g := a.spec.GitHub
			binding, err := ghpub.NewOperationalBinding(ctx, config.QueryInput(), "ptsip-release-"+carrier.Source, query, upload, g.Evidence.ByteCount)
			if err != nil {
				return err
			}
			req := github.NativePackageRequest{Target: g.Target, ArchiveFormat: g.ArchiveFormat, SourceRevision: g.SourceRevision, Version: g.Version}
			verified := github.VerifiedReleasePackage{Package: g.Candidate, ByteCount: g.Evidence.ByteCount, CompositionPassed: g.Evidence.CompositionPassed, InstallSmoke: g.Evidence.InstallSmoke}
			_, err = ghpub.RunWithOperationalBinding(root, a.spec.Scope, req, g.Candidate, bytes.NewReader(captured[a.claim.Platform]), verified, binding, a.permit, a.claim)
			if err != nil {
				return err
			}
		}
		_, err = ghpub.FinalizeCarrier(ctx, config.QueryInput(), carrier, query)
		return err
	case boundary.ServicePyPI:
		config, err := pypi.LoadConfig(root, pypi.ConfigPath)
		if err != nil {
			return err
		}
		expected := []pypipub.WheelAsset{}
		for _, a := range assets {
			if a.spec.PyPI == nil {
				return fmt.Errorf("missing exact PyPI candidate")
			}
			expected = append(expected, pypipub.WheelAsset{Candidate: a.spec.PyPI.Candidate, Size: a.claim.SizeBytes})
		}
		query, upload, err := transports(service)
		if err != nil {
			return err
		}
		if err = pypipub.CheckOperationalWheelSet(ctx, config.QueryInput(), expected, query); err != nil {
			return err
		}
		for _, a := range assets {
			p := a.spec.PyPI
			binding, err := pypipub.NewOperationalBinding(ctx, config.QueryInput(), query, upload, p.Evidence.MeasuredSize)
			if err != nil {
				return err
			}
			req := pypi.WheelProduction{Project: p.Project, Release: p.Release, GitCommit: p.GitCommit, RequestedTag: p.RequestedTag}
			verified := pypi.IndependentlyCheckedWheel{Wheel: p.Candidate, MeasuredSize: p.Evidence.MeasuredSize, ContentsPassed: p.Evidence.ContentsPassed, InstallResults: p.Evidence.InstallResults}
			_, err = pypipub.RunWithOperationalBinding(root, a.spec.Scope, req, p.Candidate, bytes.NewReader(captured[a.claim.Platform]), verified, binding, a.permit, a.claim)
			if err != nil {
				return err
			}
		}
		return pypipub.CheckCompleteOperationalWheelSet(ctx, config.QueryInput(), expected, query)
	}
	return fmt.Errorf("unregistered service transport")
}
