package verification

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	github "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	pypi "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/versionsource"
)

// GitHubInstalled verifies a package, extracts the checked archive into a
// fresh directory, and runs the selected installed-product checks.
func GitHubInstalled(ctx context.Context, artifact string, request github.VerificationInput, source *build.Source, composition build.Composition) (github.VerifiedReleasePackage, error) {
	result, err := GitHub(artifact, request, source, composition)
	if err != nil {
		return result, err
	}
	target := result.Package.Target
	if target.OS != runtime.GOOS || target.Architecture != runtime.GOARCH {
		return result, errors.New("installed checks require a matching native host")
	}
	dir, err := os.MkdirTemp("", "ptsip-github-installed-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	_, err = inspectZIP(artifact, result.Package.FileName, result.Package.SHA256, func(members files) error {
		for name, member := range members {
			file := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				return err
			}
			contents, err := members.read(name)
			if err != nil {
				return err
			}
			if err := os.WriteFile(file, contents, member.Mode().Perm()); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	location := filepath.Join(dir, strings.TrimSuffix(result.Package.FileName, ".zip"))
	result.InstallSmoke, err = checkInstalled(ctx, request.InstallSmokeKeys,
		filepath.Join(location, "ptsip"), filepath.Join(location, "bin"),
		filepath.Join(location, "ptsip-"+result.Package.Version+".dist-info"), source)
	return result, err
}

// PyPIInstalled verifies the Wheel before installing an exact copy in a new
// venv. This verifies the local wheel and installed native entrypoints without
// contacting a package index or changing the caller's Python environment.
func PyPIInstalled(ctx context.Context, artifact, python string, request pypi.WheelVerificationInput, source *build.Source, composition build.Composition) (pypi.IndependentlyCheckedWheel, error) {
	result, err := PyPI(ctx, artifact, request, source, composition)
	if err != nil {
		return result, err
	}
	target := result.Wheel.Compatibility.NativeTarget
	if target.OS != runtime.GOOS || target.Architecture != runtime.GOARCH {
		return result, errors.New("Wheel install checks require a matching native host")
	}
	if python == "" {
		return result, errors.New("an explicit Python interpreter is required")
	}
	dir, err := os.MkdirTemp("", "ptsip-wheel-installed-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(dir)
	copyPath := filepath.Join(dir, result.Wheel.Filename)
	if err := copyFile(artifact, copyPath); err != nil {
		return result, err
	}
	if _, err = inspectZIP(copyPath, result.Wheel.Filename, result.Wheel.BytesSHA256, func(files) error { return nil }); err != nil {
		return result, err
	}
	venv := filepath.Join(dir, "venv")
	if _, err := output(ctx, nil, python, "-I", "-m", "venv", venv); err != nil {
		return result, err
	}
	scripts := filepath.Join(venv, "bin")
	interpreter := filepath.Join(scripts, "python")
	if runtime.GOOS == "windows" {
		scripts = filepath.Join(venv, "Scripts")
		interpreter = filepath.Join(scripts, "python.exe")
	}
	if _, err := output(ctx, nil, interpreter, "-I", "-m", "pip", "--isolated", "--disable-pip-version-check", "--no-cache-dir",
		"install", "--no-index", "--no-deps", copyPath); err != nil {
		return result, err
	}
	raw, err := output(ctx, nil, interpreter, "-I", "-c", "import sysconfig; print(sysconfig.get_path('platlib'))")
	if err != nil {
		return result, err
	}
	location := strings.TrimSpace(string(raw))
	subdir, err := filepath.Rel(venv, location)
	if err != nil || !filepath.IsLocal(subdir) {
		return result, errors.New("Python installation path is outside the verification environment")
	}
	result.InstallResults, err = checkInstalled(ctx, request.InstallChecks, filepath.Join(location, "ptsip"), scripts,
		filepath.Join(location, "ptsip-"+result.Wheel.Version+".dist-info"), source)
	return result, err
}

func copyFile(from, to string) error {
	input, err := os.Open(from)
	if err != nil {
		return err
	}
	defer input.Close()
	copy, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(copy, input)
	return errors.Join(copyErr, copy.Close())
}

func output(ctx context.Context, stdin []byte, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Env = append(os.Environ(), "PIP_CONFIG_FILE="+os.DevNull)
	cmd.Stdin = bytes.NewReader(stdin)
	var standardErr bytes.Buffer
	cmd.Stderr = &standardErr
	raw, err := cmd.Output()
	if err != nil {
		return raw, fmt.Errorf("%s failed: %w: %s %s", filepath.Base(program), err, standardErr.String(), raw)
	}
	return raw, nil
}

func checkInstalled(ctx context.Context, keys []string, product, scripts, distribution string, source *build.Source) (map[string]bool, error) {
	results := map[string]bool{}
	if len(keys) == 0 {
		return results, errors.New("no installed checks requested")
	}
	suffix := ""
	if runtime.GOOS == "windows" {
		suffix = ".exe"
	}
	cli := filepath.Join(scripts, "ptsip"+suffix)
	for _, key := range keys {
		var err error
		switch key {
		case "installed-version":
			var raw []byte
			raw, err = output(ctx, nil, cli, "--version", product)
			if err == nil && strings.TrimSpace(string(raw)) != "PTSIP Tool "+source.Versions.ToolVersion {
				err = errors.New("installed Tool version differs from exact source")
			}
		case "official-engine-installation":
			err = checkEngines(ctx, cli, product, scripts, distribution, source)
		case "common-contract-lookup":
			err = checkCommonContract(ctx, filepath.Join(product, "common_contract", "ptsip-common-contract"+suffix), source)
		case "registered-profile-verification":
			err = checkRegisteredProfile(ctx, cli, product, scripts, source)
		default:
			err = fmt.Errorf("installed check %q has no implementation", key)
		}
		results[key] = err == nil
		if err != nil {
			return results, err
		}
	}
	return results, nil
}

func checkCommonContract(ctx context.Context, helper string, source *build.Source) error {
	input, err := json.Marshal(map[string]string{"format": "ptsip-common-contract/v1", "operation": "lookup", "urn": versionsource.PlanKey})
	if err != nil {
		return err
	}
	raw, err := output(ctx, input, helper)
	if err != nil {
		return err
	}
	var result struct {
		Status     string `json:"status"`
		Provenance struct {
			Revision string `json:"source_revision"`
			Registry string `json:"registry_sha256"`
		} `json:"provenance"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return err
	}
	committed, err := source.Read("src/ptsip/common_contract/registry/manifest.json")
	if err != nil {
		return err
	}
	if result.Status != "RESOLVED" || result.Provenance.Revision != source.Revision || result.Provenance.Registry != hash(committed) {
		return errors.New("installed Common Contract did not resolve the exact committed registration")
	}
	return nil
}

func checkEngines(ctx context.Context, cli, packageRoot, scriptsRoot, distributionRoot string, source *build.Source) error {
	var engine struct {
		EngineID string `json:"engine_id"`
		ID       string `json:"contract_id"`
		Version  string `json:"version"`
	}
	content, err := source.Read("src/ptsip/engines/discovery/contract.json")
	if err != nil {
		return err
	}
	if err := json.Unmarshal(content, &engine); err != nil {
		return err
	}
	const operation = "discovery.check-environment"
	raw, err := json.Marshal(map[string]any{"engine_id": engine.EngineID, "engine_version": source.Versions.Engines["discovery"],
		"contract_id": engine.ID, "contract_version": engine.Version, "operation_id": operation,
		"input": map[string]string{"package_root": packageRoot, "distribution_root": distributionRoot, "scripts_root": scriptsRoot}})
	if err != nil {
		return err
	}
	reply, err := output(ctx, raw, cli, "engine", packageRoot, scriptsRoot, operation)
	if err != nil {
		return err
	}
	var result struct {
		Status     string `json:"status"`
		Authorized *bool  `json:"execution_authorized"`
		Output     struct {
			Status         string `json:"status"`
			Installation   string `json:"installation_integrity"`
			PackageVersion string `json:"package_version"`
			EngineCount    int    `json:"engine_count"`
		} `json:"output"`
	}
	if err := json.Unmarshal(reply, &result); err != nil {
		return err
	}
	if result.Status != "PASS" || result.Authorized == nil || *result.Authorized || result.Output.Status == "INCOMPATIBLE" ||
		result.Output.Installation != "VERIFIED" || result.Output.PackageVersion != source.Versions.DistributionVersion() ||
		result.Output.EngineCount != len(source.Versions.Engines) {
		return fmt.Errorf("installed official engine integrity check failed: %s", reply)
	}
	return nil
}
