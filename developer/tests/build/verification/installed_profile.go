package verification

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Kinirin/PTSIP/developer/build"
)

type profileContractObservation struct {
	ID      string `json:"contract_id"`
	Version string `json:"version"`
	Schema  string `json:"schema_resource"`
	Digest  string `json:"source_sha256"`
}

type profileFileObservation struct {
	Path      string `json:"path"`
	Version   string `json:"declared_version"`
	Revision  string `json:"specification_revision"`
	Source    string `json:"specification_source"`
	Digest    string `json:"content_sha256"`
	Temporary bool   `json:"temporary"`
}

type profileVerification struct {
	Valid    bool `json:"valid"`
	Evidence *struct {
		OwnerRoot   string                     `json:"owner_root"`
		PackageRoot string                     `json:"package_root"`
		Scope       string                     `json:"scope"`
		Contract    profileContractObservation `json:"contract"`
		Observation profileFileObservation     `json:"observation"`
		Profile     json.RawMessage            `json:"profile"`
	} `json:"evidence"`
}

func checkRegisteredProfile(ctx context.Context, cli, packageRoot, scriptsRoot string, source *build.Source) error {
	const selectContract = "discovery.profile.contract"
	var current profileContractObservation
	for _, version := range []string{"pp.1.01", "pp.1.02", "pp.2.00", "pp.3.00"} {
		var selected profileContractObservation
		err := installedProfileOperation(ctx, cli, packageRoot, scriptsRoot, source, selectContract,
			map[string]any{"root": packageRoot, "contract_version": version}, &selected)
		if err != nil || selected.Version != version || selected.ID == "" || selected.Digest == "" {
			return fmt.Errorf("installed Profile registration %s could not be verified: %+v, %v", version, selected, err)
		}
		current = selected
	}
	for _, version := range []string{"0.3.4-draft", "0.3.6-draft"} {
		err := installedProfileOperation(ctx, cli, packageRoot, scriptsRoot, source, selectContract,
			map[string]any{"root": packageRoot, "contract_version": version}, nil)
		var rejected installedEngineRejection
		if !errors.As(err, &rejected) || !strings.Contains(rejected.reason, "unknown registered Profile version") {
			return fmt.Errorf("installed Discovery did not reject retired Profile version %s: %v", version, err)
		}
	}
	root, err := os.MkdirTemp("", "ptsip-installed-profile-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(root)
	const fixturePath = "ptsip.yaml"
	const specification = "https://github.com/Kinirin/PTSIP"
	profile := []byte(fmt.Sprintf(`{"ptsip":{"version":"pp.3.00","revision":"Rev.0001","profile_role":"PROJECT","specification":{"source":%q,"revision":%q}},"responsibility_map":{"mode":"DEFAULT"},"policies":{"product_to_nonproduct_runtime_dependency":"deny","nonproduct_in_product_package":"deny","independent_build_resolution":"required"},"components":[{"id":"example","classification":"PRODUCT","include":["README.md"],"purpose":"Installed Profile verification fixture","dependency":{"default":"deny"}}]}`, specification, source.Revision))
	file := filepath.Join(root, fixturePath)
	if err := os.WriteFile(file, profile, 0o644); err != nil {
		return err
	}
	var observations struct {
		Source      *profileFileObservation `json:"source"`
		Diagnostics []json.RawMessage       `json:"diagnostics"`
	}
	if err := installedProfileOperation(ctx, cli, packageRoot, scriptsRoot, source, "discovery.profile.candidates",
		map[string]any{"root": root, "candidate_paths": []string{}}, &observations); err != nil {
		return err
	}
	checkedObservation := profileFileObservation{Path: fixturePath, Version: current.Version, Revision: source.Revision, Source: specification, Digest: hash(profile)}
	if observations.Source == nil || len(observations.Diagnostics) != 0 || *observations.Source != checkedObservation {
		return errors.New("installed Discovery did not return the exact selected Profile observation")
	}
	request := map[string]any{"root": root, "package_root": packageRoot, "observation": observations.Source, "contract": current}
	const verify = "validation.profile.verify-observation"
	var verified profileVerification
	if err := installedProfileOperation(ctx, cli, packageRoot, scriptsRoot, source, verify, request, &verified); err != nil {
		return err
	}
	evidence := verified.Evidence
	if !verified.Valid || evidence == nil || evidence.OwnerRoot != root || evidence.PackageRoot != packageRoot ||
		evidence.Scope != "REGISTERED_PROFILE_CONFORMANCE" || evidence.Contract != current || evidence.Observation != checkedObservation ||
		len(evidence.Profile) == 0 || string(evidence.Profile) == "null" {
		return errors.New("installed Validation did not return conformance evidence bound to the Profile and registered contract")
	}
	if err := os.WriteFile(file, append(profile, '\n'), 0o644); err != nil {
		return err
	}
	var stale profileVerification
	if err := installedProfileOperation(ctx, cli, packageRoot, scriptsRoot, source, verify, request, &stale); err != nil {
		return err
	}
	if stale.Valid || stale.Evidence != nil {
		return errors.New("installed Validation reused evidence after the observed Profile bytes changed")
	}
	return nil
}

type installedEngineRejection struct{ reason string }

func (r installedEngineRejection) Error() string { return r.reason }

func installedProfileOperation(ctx context.Context, cli, packageRoot, scriptsRoot string, source *build.Source, operation string, input, result any) error {
	kind, _, _ := strings.Cut(operation, ".")
	var contract struct {
		Engine  string `json:"engine_id"`
		ID      string `json:"contract_id"`
		Version string `json:"version"`
	}
	content, err := source.Read("src/ptsip/engines/" + kind + "/contract.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, &contract); err != nil {
		return err
	}
	engineVersion := source.Versions.Engines[kind]
	request, err := json.Marshal(map[string]any{
		"engine_id": contract.Engine, "engine_version": engineVersion,
		"contract_id": contract.ID, "contract_version": contract.Version,
		"operation_id": operation, "input": input,
	})
	if err != nil {
		return err
	}
	raw, runErr := output(ctx, request, cli, "engine", packageRoot, scriptsRoot, operation)
	var response struct {
		Engine          string          `json:"engine_id"`
		EngineVersion   string          `json:"engine_version"`
		Contract        string          `json:"contract_id"`
		ContractVersion string          `json:"contract_version"`
		Status          string          `json:"status"`
		Error           string          `json:"error"`
		Authorized      *bool           `json:"execution_authorized"`
		Output          json.RawMessage `json:"output"`
	}
	if err := json.Unmarshal(raw, &response); err != nil {
		return fmt.Errorf("decode installed %s result: %w", operation, errors.Join(err, runErr))
	}
	if response.Engine != contract.Engine || response.EngineVersion != engineVersion || response.Contract != contract.ID ||
		response.ContractVersion != contract.Version || response.Authorized == nil || *response.Authorized {
		return fmt.Errorf("installed %s response did not bind to the expected read-only operation owner", operation)
	}
	if response.Status == "FAIL" && response.Error != "" && runErr != nil {
		return installedEngineRejection{response.Error}
	}
	if response.Status != "PASS" || runErr != nil {
		return fmt.Errorf("unexpected installed %s response: %q, %v", operation, response.Status, runErr)
	}
	if result == nil {
		return nil
	}
	return json.Unmarshal(response.Output, result)
}
