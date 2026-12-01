package rootfamily

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// These independent vectors were captured from the Python implementation before
// retirement. They are protocol regression data and never policy authority.
func frozenAutomationVectors(t *testing.T, key string) map[string]any {
	t.Helper()
	path := filepath.Join(repository(t), "developer/tests/rootfamily/testdata/go_automation_protocol_vectors.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var fixture map[string]any
	if err := json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	if fixture["projection_authority"] != false || fixture["fixture_role"] != "FROZEN_PRE_RETIREMENT_PROTOCOL_EQUIVALENCE" {
		t.Fatal("equivalence vectors must remain non-authoritative")
	}
	result := mapping(t, fixture[key])
	if key == "entry" {
		encoded, err := json.Marshal(result)
		if err != nil {
			t.Fatal(err)
		}
		encoded = []byte(strings.ReplaceAll(string(encoded), "developer/profiles/ptsip-repository.yaml", ".ptsip/profiles/main.ptsip.yaml"))
		if err := json.Unmarshal(encoded, &result); err != nil {
			t.Fatal(err)
		}
	}
	if key == "resolver" {
		families := mapping(t, result["families"])
		for _, raw := range families {
			row := mapping(t, raw)
			policies, ok := row["registered_policies"].([]any)
			if !ok {
				continue
			}
			for _, item := range policies {
				policy := mapping(t, item)
				if policy["policy_id"] == "MPD-INFO-0003" || policy["policy_id"] == "MPD-CHANGE-0003" {
					policy["status"] = "APPROVED"
				}
			}
		}
	}
	return result
}

func buildAutomation(t *testing.T) string {
	t.Helper()
	name := filepath.Join(t.TempDir(), "ptsip-dev")
	if os.PathSeparator == '\\' {
		name += ".exe"
	}
	command := exec.Command("go", "-C", filepath.Join(repository(t), "developer/automation"), "build", "-o", name, "./cmd/ptsip-dev")
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("Go automation build: %v\n%s", err, output)
	}
	return name
}

func automation(t *testing.T, binary, root string, args ...string) (map[string]any, error, string) {
	t.Helper()
	command := exec.Command(binary, append([]string{"--repository", root}, args...)...)
	// The compiled runtime must execute without Python or any executable search path.
	for _, value := range os.Environ() {
		key := strings.ToUpper(strings.SplitN(value, "=", 2)[0])
		if key != "PATH" && key != "PYTHONPATH" && key != "PYTHONHOME" {
			command.Env = append(command.Env, value)
		}
	}
	command.Env = append(command.Env, "PATH=", "PYTHONPATH=", "PYTHONHOME=")
	output, err := command.CombinedOutput()
	if err != nil {
		return nil, err, string(output)
	}
	var value map[string]any
	if err := json.Unmarshal(output, &value); err != nil {
		t.Fatalf("Go automation JSON: %v\n%s", err, output)
	}
	return value, nil, string(output)
}

func copyDeveloperWithoutLegacy(t *testing.T) string {
	t.Helper()
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "pyproject.toml"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, plane := range []string{"developer/policy", ".ptsip/contracts", "src/policy", "registry"} {
		origin := filepath.Join(repository(t), plane)
		err := filepath.WalkDir(origin, func(name string, entry fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if entry.IsDir() && entry.Name() == "legacy" {
				return filepath.SkipDir
			}
			relative, err := filepath.Rel(repository(t), name)
			if err != nil {
				return err
			}
			destination := filepath.Join(target, relative)
			if entry.IsDir() {
				return os.MkdirAll(destination, 0700)
			}
			data, err := os.ReadFile(name)
			if err != nil {
				return err
			}
			return os.WriteFile(destination, data, 0600)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return target
}

// Family identity vectors describe a historical catalog input. New current
// policies must be verified against the current catalog, not added to that oracle.
func frozenFamilyCatalog(t *testing.T, families map[string]any) string {
	t.Helper()
	root := copyDeveloperWithoutLegacy(t)
	wanted := map[string]map[string]any{}
	capturedNamespaces := map[string]bool{}
	for _, raw := range families {
		vector := mapping(t, raw)
		parts := strings.Split(vector["allocated_policy_id"].(string), "-")
		capturedNamespaces[parts[0]+"|"+parts[1]] = true
		for _, item := range sequence(t, vector["registered_policies"]) {
			policy := mapping(t, item)
			wanted[policy["policy_id"].(string)] = policy
		}
	}
	removed := map[string]bool{}
	for _, plane := range []string{"developer/policy", "src/policy"} {
		indexPath := filepath.Join(root, plane, "index.yaml")
		index := read(t, indexPath)
		entries := []any{}
		for _, raw := range sequence(t, index["policies"]) {
			entry := mapping(t, raw)
			id := entry["id"].(string)
			parts := strings.Split(id, "-")
			if entry["authority_role"] == "MIGRATION_SOURCE" || len(parts) != 3 {
				entries = append(entries, entry)
				continue
			}
			// Ordinals are shared across classes in one ID namespace. Remove all
			// current additions absent from this snapshot, including sibling classes.
			if !capturedNamespaces[parts[0]+"|"+parts[1]] {
				entries = append(entries, entry)
				continue
			}
			expected, exists := wanted[id]
			ref := entry["path"].(string)
			if plane == "src/policy" {
				ref = filepath.Join(plane, ref)
			}
			path := filepath.Join(root, ref)
			relative, err := filepath.Rel(root, path)
			if err != nil || relative == ".." || strings.HasPrefix(relative, ".."+string(os.PathSeparator)) {
				t.Fatalf("historical catalog path leaves the temporary repository: %s", ref)
			}
			if !exists {
				removed[id] = true
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				continue
			}
			entry["status"] = expected["status"]
			policy := read(t, path)
			identity := mapping(t, policy["policy"])
			identity["status"] = expected["status"]
			if _, exists := identity["version"]; exists {
				identity["version"] = map[string]string{"DRAFT": "0.0", "APPROVED": "1.0", "ACTIVE": "2.0", "RETIRED": "2.0", "SUPERSEDED": "2.0"}[expected["status"].(string)]
			}
			if transition, ok := policy["transition"].(map[string]any); ok {
				if expected["status"] == "APPROVED" {
					transition["state"] = "PENDING"
				} else if expected["status"] == "ACTIVE" {
					transition["state"] = "COMPLETE"
				}
			}
			write(t, path, policy)
			entries = append(entries, entry)
		}
		index["policies"] = entries
		write(t, indexPath, index)
	}
	subjectPath := filepath.Join(root, "developer/policy/registries/authority-subject-registry.yaml")
	subject := read(t, subjectPath)
	scheme := mapping(t, mapping(t, subject["subject_identity_schemes"])["MANAGEMENT_POLICY_ID"])
	values := []any{}
	for _, raw := range sequence(t, scheme["registered_values"]) {
		if !removed[raw.(string)] {
			values = append(values, raw)
		}
	}
	scheme["registered_values"] = values
	write(t, subjectPath, subject)
	return root
}

func TestGoDirectRootResolverParityAndNoPythonDependency(t *testing.T) {
	binary := buildAutomation(t)
	root := repository(t)
	expected := frozenAutomationVectors(t, "resolver")
	for key, want := range mapping(t, expected["cases"]) {
		t.Run(key, func(t *testing.T) {
			parts := strings.Split(key, "|")

			got, err, output := automation(t, binary, root, "policy-resolver", "resolve", "--scope", parts[0], "--operation", parts[1])
			if err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Go/Python contract parity mismatch\nGo: %#v\nPython: %#v", got, want)
			}
		})
	}
	families := mapping(t, expected["families"])
	familyRoot := frozenFamilyCatalog(t, families)
	for key, want := range families {
		t.Run(key, func(t *testing.T) {
			parts := strings.Split(key, "|")
			got, err, output := automation(t, binary, familyRoot, "root-family-entry", "resolve", "--policy-class", parts[0], "--family", parts[1])
			if err != nil {
				t.Fatalf("%v\n%s", err, output)
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("Root Family identity parity mismatch: %s\nGo: %#v\nPython: %#v", key, got, want)
			}
		})
	}
	for _, test := range []struct {
		Name string
		Args []string
	}{
		{"get", []string{"policy-resolver", "get", "MPD-REAL-0005", "--section", "go_automation_implementation"}},
		{"rule", []string{"policy-resolver", "rule", "PTSIP-CLS-001"}},
	} {
		got, err, output := automation(t, binary, root, test.Args...)
		if err != nil {
			t.Fatalf("%v\n%s", err, output)
		}
		if !reflect.DeepEqual(got, expected[test.Name]) {
			t.Fatalf("%s protocol parity mismatch", test.Name)
		}
	}
}

func TestGoFamilyAllocationUsesCurrentCatalog(t *testing.T) {
	root := repository(t)
	binary := buildAutomation(t)
	index := read(t, filepath.Join(root, "developer/policy/index.yaml"))
	policies := []any{}
	max := 0
	for _, raw := range sequence(t, index["policies"]) {
		entry := mapping(t, raw)
		id := entry["id"].(string)
		if entry["policy_class"] != "PTSIP_DEVELOPER_POLICY" || entry["authority_role"] == "MIGRATION_SOURCE" || !strings.HasPrefix(id, "MPD-REAL-") {
			continue
		}
		ordinal, err := strconv.Atoi(strings.TrimPrefix(id, "MPD-REAL-"))
		if err != nil {
			t.Fatal(err)
		}
		if ordinal > max {
			max = ordinal
		}
		policies = append(policies, map[string]any{"policy_id": id, "canonical_path": entry["path"], "status": entry["status"]})
	}
	sort.Slice(policies, func(i, j int) bool {
		return mapping(t, policies[i])["policy_id"].(string) < mapping(t, policies[j])["policy_id"].(string)
	})
	got, err, output := automation(t, binary, root, "root-family-entry", "resolve", "--policy-class", "PTSIP_DEVELOPER_POLICY", "--family", "REAL")
	if err != nil {
		t.Fatalf("current Family allocation: %v\n%s", err, output)
	}
	if !reflect.DeepEqual(got["registered_policies"], policies) || got["allocated_policy_id"] != fmt.Sprintf("MPD-REAL-%04d", max+1) {
		t.Fatalf("current catalog membership/allocation mismatch: %#v", got)
	}
}

func TestGoResolverNeedsNoLegacyFilesAndRejectsLegacyIdentity(t *testing.T) {
	binary := buildAutomation(t)
	root := copyDeveloperWithoutLegacy(t)
	for _, args := range [][]string{
		{"policy-resolver", "validate"},
		{"policy-resolver", "get", "MPD-CNTR-0004", "--section", "direct_root_automation_contract"},
		{"policy-resolver", "resolve", "--scope", "developer/automation", "--operation", "MODIFY"},
		{"root-family-entry", "resolve", "--policy-class", "PTSIP_DEVELOPER_POLICY", "--family", "CNTR"},
	} {
		if _, err, output := automation(t, binary, root, args...); err != nil {
			t.Fatalf("legacy-free Go resolver: %v\n%s", err, output)
		}
	}
	for _, id := range []string{"MPD-0010", "MPD-0015", "MPD-SPEC-0021"} {
		if _, err, output := automation(t, binary, root, "policy-resolver", "get", id); err == nil || !strings.Contains(output, "audit-only") {
			t.Fatalf("legacy identity accepted: %s\n%s", id, output)
		}
	}
}

func TestGoResolverRejectsTamperedAuthorityAndRouting(t *testing.T) {
	binary := buildAutomation(t)
	tests := []struct {
		Name, Path string
		Mutate     func(map[string]any)
	}{
		{"owner_inactive", "developer/policy/CNTR/MPD-CNTR-0004.yaml", func(v map[string]any) { mapping(t, v["policy"])["status"] = "DRAFT" }},
		{"owner_wrong_contract", "developer/policy/CNTR/MPD-CNTR-0004.yaml", func(v map[string]any) {
			mapping(t, mapping(t, v["rules"])["direct_root_automation_contract"])["resolver_contract_ref"] = "src/policy/index.yaml"
		}},
		{"foreign_policy_class", "developer/policy/REAL/MPD-REAL-0005.yaml", func(v map[string]any) { v["policy_class"] = "PTSIP_SUPPORT_FEATURE" }},
		{"changed_family", "developer/policy/REAL/MPD-REAL-0005.yaml", func(v map[string]any) { v["responsibility_family"] = "NORM" }},
		{"invented_operation", "developer/policy/policy-resolver-bindings/registry.yaml", func(v map[string]any) {
			v["operation_vocabulary"] = append(sequence(t, v["operation_vocabulary"]), "MIGRATE")
		}},
		{"unregistered_context", "developer/policy/contracts/go-policy-resolver.v1.yaml", func(v map[string]any) { mapping(t, v["resolver"])["task_context_ref"] = "AGENTS.md" }},
		{"narrative_fallback", "developer/policy/contracts/go-policy-resolver.v1.yaml", func(v map[string]any) { mapping(t, v["lookup"])["natural_language_fallback"] = "ALLOWED" }},
		{"escaped_binding_path", "developer/policy/policy-resolver-bindings/registry.yaml", func(v map[string]any) { v["binding_records_ref"] = "../outside.jsonl" }},
	}
	for _, test := range tests {
		t.Run(test.Name, func(t *testing.T) {
			root := copyDeveloperWithoutLegacy(t)
			target := filepath.Join(root, test.Path)
			value := read(t, target)
			test.Mutate(value)
			write(t, target, value)
			if _, err, output := automation(t, binary, root, "policy-resolver", "validate"); err == nil {
				t.Fatalf("tampered authority accepted\n%s", output)
			}
		})
	}
	root := repository(t)
	for _, args := range [][]string{
		{"policy-resolver", "resolve", "--scope", "../outside", "--operation", "MODIFY"},
		{"policy-resolver", "resolve", "--scope", "developer", "--operation", "MIGRATE"},
		{"root-family-entry", "resolve", "--policy-class", "PTSIP_DEVELOPER_POLICY", "--family", "SPEC"},
		{"root-family-entry", "resolve", "--policy-class", "UNKNOWN", "--family", "NORM"},
		{"policy-resolver", "get", "MPD-REAL-0005", "--section", "guessed_section"},
	} {
		if _, err, output := automation(t, binary, root, args...); err == nil {
			t.Fatalf("unregistered request accepted\n%s", output)
		}
	}
}

func TestGoCutoverReportsRemainingWorkWithoutClaimingCompletion(t *testing.T) {
	binary := buildAutomation(t)
	got, err, output := automation(t, binary, repository(t), "automation-migration", "inspect")
	if err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
	if got["implementation_complete"] != false || got["legacy_removal_ready"] != false {
		t.Fatal("partial implementation claimed complete")
	}
	root := repository(t)
	raw, readErr := os.ReadFile(filepath.Join(root, "developer/policy/registries/go-automation-migration.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	var inventory map[string]any
	if err := json.Unmarshal(raw, &inventory); err != nil {
		t.Fatal(err)
	}
	expected := map[string]bool{}
	for _, rawModule := range sequence(t, inventory["modules"]) {
		module := rawModule.(map[string]any)
		path := module["python_path"].(string)
		if info, err := os.Stat(filepath.Join(root, filepath.FromSlash(path))); err == nil && info.Mode().IsRegular() {
			expected[path] = true
		} else if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	remaining := sequence(t, got["remaining_python_files"])
	expectedStatus := "IN_PROGRESS"
	if len(expected) == 0 && len(sequence(t, got["pending_modules"])) == 0 {
		expectedStatus = "GO_SOURCE_CUTOVER_READY_FOR_FINAL_VERIFICATION"
	}
	if got["status"] != expectedStatus {
		t.Fatal("source readiness does not reflect the registered remaining work", got)
	}
	if len(remaining) != len(expected) || len(sequence(t, got["go_implemented_modules"])) == 0 {
		t.Fatal("cutover projection differs from registered physical sources")
	}
	for _, rawPath := range remaining {
		if !expected[rawPath.(string)] {
			t.Fatalf("unregistered or retired Python source reported: %s", rawPath)
		}
	}
}

func TestGoStateAndPlanningExactEntryParity(t *testing.T) {
	binary := buildAutomation(t)
	expected := frozenAutomationVectors(t, "entry")
	for category, values := range expected {
		for identity, raw := range mapping(t, values) {
			t.Run(category+"/"+identity, func(t *testing.T) {
				want := mapping(t, raw)
				if category == "states" && identity == "context_migration" {
					// Frozen pre-retirement evidence is retained; this domain is no longer an active lookup.
					frozen := mapping(t, want["record"])
					if want["accepted"] != true || frozen["role"] != "AGENT_CONTEXT_MIGRATION_STATE" || frozen["authority"] != false {
						t.Fatal("historical context migration vector changed")
					}
					return
				}
				if category == "planning" && identity == "dev/0.3.8" {
					// The frozen Python-era vector is historical protocol evidence, not
					// current release routing authority. Do not rewrite that fixture.
					frozen := mapping(t, want["record"])
					if frozen["plan_version"] != "0.3.8a3" {
						t.Fatal("historical pre-retirement planning vector changed")
					}
					root := read(t, filepath.Join(repository(t), "developer/planning/index.yaml"))
					matched := []map[string]any{}
					for _, rawPlan := range sequence(t, root["plans"]) {
						plan := mapping(t, rawPlan)
						if plan["integration_branch"] == identity {
							matched = append(matched, plan)
						}
					}
					if len(matched) != 1 || matched[0]["status"] != "ACTIVE" {
						t.Fatal("expected one active exact release branch registration")
					}
					current := matched[0]
					routing := mapping(t, current["entry_routing"])
					if routing["model"] != "RELEASE_SINGLE_CONTROL_PLANE" {
						t.Fatal("current release routing model changed")
					}
					entrypoints := []map[string]any{}
					for _, rawEntry := range sequence(t, routing["branch_entrypoints"]) {
						entry := mapping(t, rawEntry)
						if entry["branch"] == identity {
							entrypoints = append(entrypoints, entry)
						}
					}
					if len(entrypoints) != 1 || entrypoints[0]["role"] != "INTEGRATION_CONTROL_PLANE" || entrypoints[0]["entry_document"] != current["path"] {
						t.Fatal("registered current release entrypoint is not unique and canonical")
					}
					want = map[string]any{"accepted": true, "record": map[string]any{
						"status": "RESOLVED", "branch": identity,
						"plan_version": current["plan_version"], "entry_document": entrypoints[0]["entry_document"],
						"role": entrypoints[0]["role"], "work_unit": nil,
					}}
				}
				args := []string{"repository-state", "resolve", "--domain", identity}
				if category == "planning" {
					args = []string{"planning-entry", "resolve", "--branch", identity}
				}
				got, err, output := automation(t, binary, repository(t), args...)
				if (err == nil) != (want["accepted"] == true) {
					t.Fatalf("entry acceptance differs: %v\n%s", err, output)
				}
				if err == nil && !reflect.DeepEqual(got, want["record"]) {
					t.Fatalf("state/planning contract differs: %#v versus %#v", got, want["record"])
				}
			})
		}
	}
}

func TestGoRootIdentityInspectionAndUnregisteredAllocationGuard(t *testing.T) {
	binary := buildAutomation(t)
	expected := frozenAutomationVectors(t, "inspection")
	for id, want := range expected {
		got, err, output := automation(t, binary, repository(t), "root-family-entry", "inspect", id)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("Root identity inspection mismatch: %s, %v\n%s", id, err, output)
		}
	}
	root := copyDeveloperWithoutLegacy(t)
	source := read(t, filepath.Join(root, "developer/policy/CNTR/MPD-CNTR-0004.yaml"))
	mapping(t, source["policy"])["id"] = "MPD-CNTR-9999"
	write(t, filepath.Join(root, "developer/policy/CNTR/MPD-CNTR-9999.yaml"), source)
	if _, err, output := automation(t, binary, root, "root-family-entry", "resolve", "--policy-class", "PTSIP_DEVELOPER_POLICY", "--family", "CNTR"); err == nil || !strings.Contains(output, "unregistered Root") {
		t.Fatalf("allocation ignored unregistered Root policy: %v\n%s", err, output)
	}
	for _, id := range []string{"MPD-0010", "MPD-SPEC-0021", "MPD-CNTR-1", "SFP-FAKE-0001"} {
		if _, err, _ := automation(t, binary, repository(t), "root-family-entry", "inspect", id); err == nil {
			t.Fatalf("invalid Root identity accepted: %s", id)
		}
	}
}
