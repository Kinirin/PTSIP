package contracts_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/versionsource"
	"github.com/Kinirin/PTSIP/src/ptsip/inspection"
	"github.com/Kinirin/PTSIP/src/ptsip/pilot"
)

func TestNativeProfileObservationVerification(t *testing.T) {
	packageRoot := installedProfileRuntime(t, "discovery").packageRoot
	for _, version := range []string{"pp.1.01", "pp.1.02", "pp.2.00", "pp.3.00"} {
		t.Run(version, func(t *testing.T) {
			root := repositoryFixture(t)
			profile := historicalProfileInstance(version)
			if version == "pp.3.00" {
				profile = officialPP300Instance()
			}
			raw, err := json.Marshal(profile)
			if err != nil {
				t.Fatal(err)
			}
			writeRepositoryFixture(t, root, "ptsip.yaml", string(raw))
			observed := repositoryOperation(t, "discovery", "discovery.profile.candidates", object{"root": root, "candidate_paths": array{}})
			selected := repositoryOperation(t, "discovery", "discovery.profile.contract", object{"root": packageRoot, "contract_version": version})
			contract := object{"contract_id": selected["contract_id"], "version": selected["version"], "schema_resource": selected["schema_resource"], "source_sha256": selected["source_sha256"]}
			input := object{"root": root, "package_root": packageRoot, "observation": observed["source"], "contract": contract}
			verified := repositoryOperation(t, "validation", "validation.profile.verify-observation", input)
			evidence, ok := verified["evidence"].(object)
			if verified["valid"] != true || !ok || evidence["owner_root"] != root || evidence["package_root"] != packageRoot ||
				evidence["scope"] != "REGISTERED_PROFILE_CONFORMANCE" || !reflect.DeepEqual(evidence["observation"], observed["source"]) ||
				!reflect.DeepEqual(evidence["contract"], contract) || !reflect.DeepEqual(evidence["profile"], profile) {
				t.Fatalf("Validation did not bind the decoded Profile to its exact evidence: %v", verified)
			}
			if version != "pp.3.00" {
				return
			}
			assertRejected := func(reason string) {
				t.Helper()
				checked := repositoryOperation(t, "validation", "validation.profile.verify-observation", input)
				if checked["valid"] != false || checked["evidence"] != nil || len(checked["diagnostics"].(array)) == 0 {
					t.Fatalf("%s was accepted: %v", reason, checked)
				}
			}
			contract["source_sha256"] = strings.Repeat("0", 64)
			assertRejected("mismatched registered contract digest")
			contract["source_sha256"] = selected["source_sha256"]
			observation := observed["source"].(object)
			oldRevision := observation["specification_revision"]
			observation["specification_revision"] = strings.Repeat("b", 40)
			assertRejected("mismatched observed specification revision")
			observation["specification_revision"] = oldRevision
			writeRepositoryFixture(t, root, "ptsip.yaml", "# edited after Discovery\n"+string(raw))
			assertRejected("stale observed content digest")
			fresh := repositoryOperation(t, "discovery", "discovery.profile.candidates", object{"root": root, "candidate_paths": array{}})
			input["observation"] = fresh["source"]
			if checked := repositoryOperation(t, "validation", "validation.profile.verify-observation", input); checked["valid"] != true {
				t.Fatalf("newly observed matching content could not be revalidated: %v", checked)
			}
			unregistered := repositoryFixture(t)
			support, err := os.ReadFile(filepath.Join(packageRoot, "engines", "discovery", "profile-support.json"))
			if err != nil {
				t.Fatal(err)
			}
			writeRepositoryFixture(t, unregistered, "engines/discovery/profile-support.json", string(support))
			writeRepositoryFixture(t, unregistered, "schemas/config.json", `{"storage":{"profile":{}}}`)
			input["package_root"] = unregistered
			assertRejected("missing Profile schema registration")
			input["package_root"] = packageRoot
			observation = fresh["source"].(object)
			observation["path"] = "../outside.yaml"
			assertRejected("owner-root escape")
			observation["path"] = "ptsip.yaml"
			writeRepositoryFixture(t, root, "ptsip.yaml", "ptsip: [unclosed\n")
			observation["content_sha256"] = fileHash(t, filepath.Join(root, "ptsip.yaml"))
			assertRejected("malformed Profile with a matching hash")
			profile["unsupported_field"] = true
			raw, err = json.Marshal(profile)
			if err != nil {
				t.Fatal(err)
			}
			writeRepositoryFixture(t, root, "ptsip.yaml", string(raw))
			observation["content_sha256"] = fileHash(t, filepath.Join(root, "ptsip.yaml"))
			assertRejected("registered Profile schema violation with a matching hash")
		})
	}
}

func TestGoPilotReportsObservedStateBeforeAnExplicitWrite(t *testing.T) {
	packageRoot := installedProfileRuntime(t, "discovery").packageRoot
	scripts := repositoryFixture(t)
	var cli string
	for _, kind := range []string{"context", "discovery", "validation"} {
		runtime := installedProfileRuntime(t, kind)
		cli = filepath.Join(scripts, filepath.Base(runtime.cli))
		entries, err := os.ReadDir(runtime.scripts)
		if err != nil {
			t.Fatal(err)
		}
		for _, entry := range entries {
			if !strings.HasPrefix(entry.Name(), "ptsip-engine-") {
				continue
			}
			data, err := os.ReadFile(filepath.Join(runtime.scripts, entry.Name()))
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(scripts, entry.Name()), data, 0755); err != nil {
				t.Fatal(err)
			}
		}
	}
	versions, err := versionsource.Read(filepath.Join(productRoot(t), "..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	buildCommand(t, "go", "-C", productRoot(t), "build", "-ldflags", "-X main.toolVersion="+versions.ToolVersion, "-o", cli, ".")
	root := repositoryFixture(t)
	state := repositoryFixture(t)
	t.Setenv("PTSIP_HOME", state)
	historical, err := json.Marshal(historicalProfileInstance("pp.2.00"))
	if err != nil {
		t.Fatal(err)
	}
	writeRepositoryFixture(t, root, "ptsip.yaml", string(historical))
	writeRepositoryFixture(t, root, "src/go.mod", "module example/project\n")
	writeRepositoryFixture(t, root, "src/main.go", "package main\nimport \"fmt\"\n")
	writeRepositoryFixture(t, root, "src/script.py", "match value:\n    case None:\n        import sys\n")
	writeRepositoryFixture(t, root, "tools/test.txt", "fixture")
	runner := pilot.OpenInstalled(cli, packageRoot, scripts)
	result, err := runner.Run(context.Background(), root)
	if err != nil || result.Format != "ptsip-pilot-report/v2" || result.Tool["version"] != versions.ToolVersion || !result.Snapshot.Comparison.Stable || result.NonIntrusion.Status != "VERIFIED_NO_OBSERVED_CHANGE" {
		t.Fatalf("read-only Pilot failed: %+v, %v", result, err)
	}
	if result.Profile == nil || !result.Profile.Valid || result.Profile.Version != "pp.2.00" || len(result.Components.DeclaredPartition) != 0 || len(result.Components.Candidates) != 2 ||
		result.Components.Candidates[0].DecisionStatus != inspection.Unknown || result.Components.Candidates[0].Classification != nil {
		t.Fatalf("registered historical Profile assessment or unclassified evidence candidates failed: %+v", result)
	}
	boundary := result.Evaluation["declared_dependency_boundaries"]
	if !result.Dependencies.CoverageComplete || len(result.Dependencies.Edges) != 2 ||
		result.Dependencies.Edges[0].Target != "fmt" || result.Dependencies.Edges[1].Target != "sys" ||
		boundary.Reason != "DECLARED_BOUNDARY_EVALUATOR_UNAVAILABLE" ||
		boundary.Status != "BLOCKED" || result.Conformance.Status != "NOT_EVALUATED" {
		t.Fatalf("Pilot must report dependency observations without asserting a boundary verdict: %+v", result)
	}
	if entries, err := os.ReadDir(state); err != nil || len(entries) != 0 {
		t.Fatalf("Run created report state before an explicit write: %v %v", entries, err)
	}
	for _, version := range []string{"0.3.4-draft", "0.3.6-draft"} {
		t.Run("retired "+version, func(t *testing.T) {
			profile := officialPP300Instance()
			profile["ptsip"].(object)["version"] = version
			raw, err := json.Marshal(profile)
			if err != nil {
				t.Fatal(err)
			}
			writeRepositoryFixture(t, root, "ptsip.yaml", string(raw))
			rejected, err := runner.Run(context.Background(), root)
			if err != nil || rejected.Profile == nil || rejected.Profile.Valid || rejected.Profile.Version != version ||
				!strings.Contains(strings.Join(rejected.Profile.Diagnostics, " "), "unknown registered Profile version") ||
				rejected.Evaluation["declared_dependency_boundaries"].Reason != "PROFILE_INVALID" {
				t.Fatalf("retired Draft Profile accepted: %+v, %v", rejected.Profile, err)
			}
		})
	}
	path, err := pilot.WriteReport(&result, "")
	if err != nil || filepath.Dir(filepath.Dir(path)) != filepath.Join(state, "pilots") {
		t.Fatalf("Pilot report did not use the retained state location: %q %v", path, err)
	}
	inside := filepath.Join(root, "reports", "pilot.json")
	if _, err := pilot.WriteReport(&result, inside); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(inside)
	if err != nil || !result.NonIntrusion.OutputInsideRepository || !strings.Contains(string(data), `"output_inside_repository": true`) || strings.Contains(string(data), `"USER_AUTHORIZED_OUTPUT_WRITE"`) {
		t.Fatalf("explicit output did not record its actual boundary: %s %v", data, err)
	}
	current, err := json.Marshal(officialPP300Instance())
	if err != nil {
		t.Fatal(err)
	}
	writeRepositoryFixture(t, root, "ptsip.yaml", string(current))
	destination := filepath.Join(state, "cli-report.json")
	command := exec.Command(cli, "pilot", root, "--ptsip-root", packageRoot, "--scripts-dir", scripts, "--report", destination, "--json")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("installed Pilot CLI failed: %v %s", err, output)
	}
	var response struct {
		Format       string                    `json:"format"`
		Path         string                    `json:"report_path"`
		Conformance  struct{ Status string }   `json:"conformance"`
		Profile      *pilot.ProfileEvidence    `json:"profile"`
		Dependencies inspection.DependencyScan `json:"dependencies"`
	}
	if err := json.Unmarshal(output, &response); err != nil || response.Format != result.Format || response.Path != destination || response.Conformance.Status != "NOT_EVALUATED" {
		t.Fatalf("Pilot CLI did not expose the written evidence report: %s %v", output, err)
	}
	if response.Profile == nil || !response.Profile.Valid || response.Profile.Version != "pp.3.00" {
		t.Fatalf("Pilot CLI did not use the registered current Profile contract: %s", output)
	}
	if len(response.Dependencies.Edges) != 2 || response.Dependencies.Edges[0].Target != "fmt" || response.Dependencies.Edges[1].Target != "sys" {
		t.Fatalf("Pilot CLI did not report both dependency observations: %s", output)
	}
	if _, err := os.Stat(destination); err != nil {
		t.Fatal(err)
	}
}
