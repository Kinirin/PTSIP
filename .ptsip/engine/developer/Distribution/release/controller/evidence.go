package releasecontroller

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

type WorkflowRun struct {
	ID                       int64
	Attempt                  int64  `json:"run_attempt"`
	Head                     string `json:"head_sha"`
	Path, Status, Conclusion string
}

// FindVerification chooses the newest successful run whose exact selection was
// emitted by the registered verification workflow. It never promotes a nearby SHA.
func FindVerification(s Selection, api ReleaseAPI, selectionFor func(WorkflowRun) (Selection, error)) (int64, error) {
	for page := 1; page <= 3; page++ {
		var result struct {
			Runs []WorkflowRun `json:"workflow_runs"`
		}
		endpoint := fmt.Sprintf("repos/Kinirin/PTSIP/actions/workflows/tooling-test.yml/runs?head_sha=%s&status=success&per_page=100&page=%d", s.SourceSHA, page)
		if err := api("GET", endpoint, nil, &result); err != nil {
			return 0, err
		}
		for _, run := range result.Runs {
			if run.Head != s.SourceSHA || run.Path != ".github/workflows/tooling-test.yml" || run.Status != "completed" || run.Conclusion != "success" {
				continue
			}
			candidate, err := selectionFor(run)
			if err != nil {
				continue
			}
			a, _ := json.Marshal(s)
			b, _ := json.Marshal(candidate)
			if bytes.Equal(a, b) {
				return run.ID, nil
			}
		}
		if len(result.Runs) < 100 {
			break
		}
	}
	return 0, fmt.Errorf("no successful exact-source tooling-test run for this selection; dispatch tooling-test with the same targets and optional platforms")
}

type ActionArtifact struct {
	ID           int64
	Name, Digest string
	Expired      bool
}

func RunArtifacts(run int64) ([]ActionArtifact, error) {
	all := []ActionArtifact{}
	for page := 1; ; page++ {
		var result struct{ Artifacts []ActionArtifact }
		if err := GitHub(fmt.Sprintf("repos/Kinirin/PTSIP/actions/runs/%d/artifacts?per_page=100&page=%d", run, page), &result); err != nil {
			return nil, err
		}
		all = append(all, result.Artifacts...)
		if len(result.Artifacts) < 100 {
			return all, nil
		}
	}
}

// The API archive digest authenticates the entire download before extracting it.
func DownloadActionArtifact(root, destination string, a ActionArtifact) error {
	if a.Expired || a.ID <= 0 || !strings.HasPrefix(a.Digest, "sha256:") {
		return fmt.Errorf("original Actions artifact unavailable")
	}
	b, err := Run(root, "gh", "api", fmt.Sprintf("repos/Kinirin/PTSIP/actions/artifacts/%d/zip", a.ID))
	if err != nil {
		return err
	}
	if Digest(b) != strings.TrimPrefix(a.Digest, "sha256:") {
		return fmt.Errorf("Actions archive digest differs: %s", a.Name)
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return err
	}
	dir, err := SafePath(root, destination)
	if err != nil {
		return err
	}
	var total uint64
	for _, f := range z.File {
		ref := strings.TrimSuffix(f.Name, "/")
		if ref == "" {
			continue
		}
		p, err := SafePath(dir, ref)
		if err != nil || f.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("unsafe Actions artifact entry")
		}
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(p, 0755); err != nil {
				return err
			}
			continue
		}
		total += f.UncompressedSize64
		if f.UncompressedSize64 > 128*1024*1024 || total > 512*1024*1024 {
			return fmt.Errorf("Actions artifact exceeds extraction limit")
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(r, 128*1024*1024+1))
		r.Close()
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return err
		}
		if err := os.WriteFile(p, data, 0644); err != nil {
			return err
		}
	}
	return nil
}

func PreparePublication(root, targets, optional, output string) (ShippingManifest, error) {
	return PrepareServicePublication(root, targets, optional, output, "github-pypi")
}

func PrepareServicePublication(root, targets, optional, output, service string) (ShippingManifest, error) {
	if service != "github" && service != "pypi" && service != "github-pypi" {
		return ShippingManifest{}, fmt.Errorf("unknown publication service")
	}
	if err := AdmitCTRLPublicationPolicy(root); err != nil {
		return ShippingManifest{}, err
	}
	s, err := Select(root, targets, optional)
	if err != nil {
		return ShippingManifest{}, err
	}
	// A deleted carrier with already published component files is restored from
	// its original admission. Rebuilding those files would violate PyPI immutability.
	if service == "github-pypi" {
		if m, found, err := RecoverDeletedPublication(root, s, output); err != nil || found {
			return m, err
		}
	}
	// Each acquisition is isolated from previous attempts to prevent stale
	// extracted receipts from filling a missing current archive.
	var evidenceDir string
	var selectionProof ProducingArtifact
	run, err := FindVerification(s, GitHubReleaseAPI, func(run WorkflowRun) (Selection, error) {
		artifacts, err := RunArtifacts(run.ID)
		if err != nil {
			return Selection{}, err
		}
		a, err := uniqueArtifact(artifacts, "verification-selection-"+s.SourceSHA)
		if err != nil {
			return Selection{}, err
		}
		proof, err := readProducingArtifact(root, s.SourceSHA, run.ID, run.Attempt, "mode-selection", "Run actions/upload-artifact@v7", a)
		if err != nil {
			return Selection{}, err
		}
		parent, err := SafePath(root, ".artifacts/release/evidence")
		if err != nil {
			return Selection{}, err
		}
		if err := os.MkdirAll(parent, 0755); err != nil {
			return Selection{}, err
		}
		dir, err := os.MkdirTemp(parent, fmt.Sprintf("run-%d-attempt-%d-", run.ID, run.Attempt))
		if err != nil {
			return Selection{}, err
		}
		absRoot, err := filepath.Abs(root)
		if err != nil {
			return Selection{}, err
		}
		rel, err := filepath.Rel(absRoot, dir)
		if err != nil {
			return Selection{}, err
		}
		evidenceDir = filepath.ToSlash(rel)
		if err := DownloadActionArtifact(root, evidenceDir+"/selection", a); err != nil {
			return Selection{}, err
		}
		var candidate Selection
		if err := ReadJSON(root, evidenceDir+"/selection/selection.json", &candidate); err != nil {
			return Selection{}, err
		}
		selectionProof = proof
		return candidate, nil
	})
	if err != nil {
		return ShippingManifest{}, err
	}
	if err := AdmitVerification(root, s, run); err != nil {
		return ShippingManifest{}, err
	}
	artifacts, err := RunArtifacts(run)
	if err != nil {
		return ShippingManifest{}, err
	}
	proofs := []ProducingArtifact{selectionProof}
	expected := expectedProducingJobs(s)
	for _, item := range expected {
		a, err := uniqueArtifact(artifacts, item.artifact)
		if err != nil {
			return ShippingManifest{}, err
		}
		proof, err := readProducingArtifact(root, s.SourceSHA, run, selectionProof.Attempt, item.job, "Run actions/upload-artifact@v7", a)
		if err != nil {
			return ShippingManifest{}, err
		}
		if err := DownloadActionArtifact(root, evidenceDir+"/verified/"+a.Name, a); err != nil {
			return ShippingManifest{}, err
		}
		proofs = append(proofs, proof)
	}
	// Retain authenticated archive origin outside tracked source. Receipt and
	// file hashes are verified by Gather/ConsumePackageReceipt below. This is
	// not a publication record or independent final acceptance.
	proofPath, err := SafePath(root, evidenceDir+"/producing-artifacts.json")
	if err != nil {
		return ShippingManifest{}, err
	}
	if err := WriteJSON(proofPath, proofs); err != nil {
		return ShippingManifest{}, err
	}
	if _, err := prepareShipping(root, s, run, evidenceDir+"/verified", output, service); err != nil {
		return ShippingManifest{}, err
	}
	if err := WriteJSON(filepath.Join(root, ".artifacts/release/selection.json"), s); err != nil {
		return ShippingManifest{}, err
	}
	return Shipping(root, s, output)
}

type producingJobExpectation struct{ artifact, job string }

// Only registered selected producers are admitted; artifact listings cannot
// expand the platform/component target set.
func expectedProducingJobs(s Selection) []producingJobExpectation {
	var result []producingJobExpectation
	for _, c := range s.Components {
		for _, platform := range s.Platforms {
			result = append(result, producingJobExpectation{
				"verification-" + c.ID + "-" + platform + "-" + s.SourceSHA,
				"Registered verification / " + c.ID + " / " + platform,
			})
		}
	}
	if s.Type == "PTSIP_PACKAGE" {
		for _, platform := range s.Platforms {
			result = append(result, producingJobExpectation{
				"verification-package-" + platform + "-" + s.SourceSHA,
				"Registered join / package / " + platform,
			})
		}
	}
	return result
}
func uniqueArtifact(all []ActionArtifact, name string) (ActionArtifact, error) {
	var result ActionArtifact
	count := 0
	for _, a := range all {
		if a.Name == name {
			result = a
			count++
		}
	}
	if count != 1 {
		return ActionArtifact{}, fmt.Errorf("G06_PRODUCING_JOB_UNVERIFIED: required artifact missing or ambiguous: %s", name)
	}
	return result, nil
}
