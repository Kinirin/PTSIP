package workflows_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
)

func TestIndependentDeveloperPlanDiscovery(t *testing.T) {
	root := testrepo.Root(t)
	repo := testrepo.Open(root)
	indexRef := "developer/planning/0.3.8/index.yaml"
	schemaRef := "developer/planning/schemas/planning-index.schema.json"
	index, err := repo.Read(indexRef)
	if err != nil { t.Fatal(err) }
	if err := repo.Validate(schemaRef, index); err != nil { t.Fatal(err) }
	rootIndex, err := repo.Read("developer/planning/index.yaml")
	if err != nil { t.Fatal(err) }
	if err := repo.Validate("developer/planning/schemas/planning-root-index.schema.json", rootIndex); err != nil { t.Fatal(err) }
	mainCount := 0
	for _, raw := range rootIndex["plans"].([]any) {
		p := raw.(map[string]any)
		if p["integration_branch"] != "main" { continue }
		mainCount++
		if p["path"] != indexRef { t.Fatal("main root entry must resolve exact version index", p) }
		routes := p["entry_routing"].(map[string]any)["branch_entrypoints"].([]any)
		if len(routes) != 1 || routes[0].(map[string]any)["entry_document"] != indexRef { t.Fatal("ambiguous main entry", routes) }
	}
	if mainCount != 1 { t.Fatal("main requires one version index", mainCount) }
	ids, paths := map[string]bool{}, map[string]bool{}
	for _, raw := range index["independent_plans"].([]any) {
		entry := raw.(map[string]any)
		id, path := entry["plan_id"].(string), entry["document"].(string)
		if ids[id] || paths[path] || !strings.HasPrefix(path, "developer/planning/"+index["plan_version"].(string)+"/") { t.Fatal("duplicate or wrong version registration", entry) }
		ids[id], paths[path] = true, true
		assertIndependentPlanRegistration(t, repo, entry)
	}
	if !ids["DEV-038-GO-UNIFIED-POLICY-SOURCE-DIGEST-SYNC"] { t.Fatal("existing independent plan lost") }
	index["plan_document"] = "obsolete"
	if err := repo.Validate(schemaRef, index); err == nil { t.Fatal("legacy aggregate plan must be rejected") }
	t.Run("YAMLRegistration", testIndependentDeveloperPlanYAMLRegistration)
}

func assertIndependentPlanRegistration(t *testing.T, repo *testrepo.Repository, entry testrepo.Object) {
	t.Helper()
	path := entry["document"].(string)
	var plan testrepo.Object
	if strings.HasSuffix(path, ".json") {
		plan = testrepo.ReadJSON(t, repo, path)
	} else {
		var err error
		plan, err = repo.Read(path)
		if err != nil { t.Fatal(err) }
	}
	locator := entry["work_unit_locator"].(string)
	var identity, status any
	var unitField string
	switch {
	case strings.HasPrefix(locator, "/work_unit/"):
		ident, _ := plan["Plan_Identity"].(map[string]any)
		lifecycle, _ := plan["Plan_lifecycle"].(map[string]any)
		identity, status, unitField = ident["plan_id"], lifecycle["status"], "work_unit"
	case strings.HasPrefix(locator, "/work_units/"):
		identity, status, unitField = plan["plan_id"], plan["status"], "work_units"
	default:
		t.Fatal("unsupported work unit locator", locator)
	}
	if identity != entry["plan_id"] || status != entry["status"] { t.Fatal("registration differs from plan", entry) }
	n, err := strconv.Atoi(strings.TrimPrefix(locator, "/"+unitField+"/"))
	units, ok := plan[unitField].([]any)
	if err != nil || !ok || n < 0 || n >= len(units) { t.Fatal("work unit locator mismatch", entry) }
	unit, ok := units[n].(map[string]any)
	if !ok || unit["id"] != entry["work_unit_id"] { t.Fatal("work unit identity mismatch", entry) }
}

func testIndependentDeveloperPlanYAMLRegistration(t *testing.T) {
	const schemaRef = "developer/planning/schemas/planning-index.schema.json"
	repo := testrepo.Open(t.TempDir())
	testrepo.CopyFiles(t, repo, schemaRef)
	index, err := testrepo.Open(testrepo.Root(t)).Read("developer/planning/0.3.8/index.yaml")
	if err != nil { t.Fatal(err) }
	entry := testrepo.Object{
		"plan_id": "plan-T123", "document_role": "TEST_FIXTURE", "work_unit_id": "WU-AB-001",
		"work_unit_locator": "/work_unit/0", "status": "Draft.Proposed", "implementation_authorization": "HOLD_NOT_AUTHORIZED",
		"approval_source": "TEST_ONLY", "scope": "TEST_ONLY", "registration_authority": "TEST_ONLY",
	}
	index["independent_plans"] = []any{entry}
	for _, suffix := range []string{".yaml", ".yml"} {
		path := "developer/planning/0.3.8/example"+suffix
		entry["document"] = path
		testrepo.Write(t, repo, path, testrepo.Object{
			"SchemaVersion": "SCH.1.00", "Plan_Identity": testrepo.Object{"plan_id": "plan-T123"},
			"Plan_lifecycle": testrepo.Object{"status": "Draft.Proposed"},
			"work_unit": []any{testrepo.Object{"id": "WU-AB-001", "task_id": []any{}}},
		})
		if err := repo.Validate(schemaRef, index); err != nil { t.Fatal(err) }
		assertIndependentPlanRegistration(t, repo, entry)
	}
	// The retired compatibility marker is not an index registration or execution gate.
	entry["resolver_compatibility"] = "NOT_VERIFIED"
	if err := repo.Validate(schemaRef, index); err == nil { t.Fatal("retired resolver compatibility field accepted") }
	delete(entry, "resolver_compatibility")
	if err := repo.Validate(schemaRef, index); err != nil { t.Fatal(err) }
	entry["document"] = "developer/planning/0.3.8/example.txt"
	if err := repo.Validate(schemaRef, index); err == nil { t.Fatal("unsupported extension accepted") }
	entry["document"] = "developer/planning/0.3.8/example.yaml"
	entry["work_unit_locator"] = "/work_units/0"
	if err := repo.Validate(schemaRef, index); err == nil { t.Fatal("mixed work unit identity and locator accepted") }
}

func TestRetiredContextMigrationAndReleasePlanReferences(t *testing.T) {
	root := testrepo.Root(t)
	old := []string{"developer/planning/0.3.8/0.3.8_dev_last.yaml", "developer/planning/migrations/MPD-0012-agent-context-machine-migration.yaml", ".github/checks/agent-context-migration.ps1"}
	for _, p := range old {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(p))); !os.IsNotExist(err) { t.Fatalf("retired artifact exists: %s (%v)", p, err) }
	}
	fixture := testrepo.ReadJSON(t, testrepo.Open(root), "developer/tests/rootfamily/testdata/go_automation_protocol_vectors.json")
	frozen := fixture["entry"].(map[string]any)["states"].(map[string]any)["context_migration"].(map[string]any)
	if frozen["record"].(map[string]any)["ref"] != old[1] || fixture["projection_authority"] != false { t.Fatal("historical vector was lost") }
	// Scan tracked files; historical evidence, this guard and retired-test guards are not active consumers.
	allowed := map[string]bool{"developer/planning/retirement.report.json":true, "developer/tests/rootfamily/testdata/go_automation_protocol_vectors.json":true, "developer/tests/rootfamily/go_automation_test.go":true, "developer/tests/workflows/routing_test.go":true, "developer/tests/workflows/planning_retirement_test.go":true}
	for _, needle := range []string{old[0],old[1],old[2],"\"context_migration\""} {
		cmd := exec.Command("git", "-C", root, "grep", "-l", "-F", "-e", needle, "--")
		out, err := cmd.CombinedOutput()
		if err != nil {
			if e, ok := err.(*exec.ExitError); ok && e.ExitCode() == 1 { continue }
			t.Fatalf("reference scan failed: %v %s", err, out)
		}
		for _, p := range strings.Split(strings.TrimSpace(string(out)), "\n") { if !allowed[strings.TrimSpace(p)] { t.Errorf("unexpected live legacy reference %s: %s", needle, p) } }
	}
	// The current Go entrypoint must not register the removed state command.
	cmd := exec.Command("go", "-C", filepath.Join(root, ".ptsip/engine/developer"), "run", "-mod=readonly", ".", "--root", root, "--validator", "repository-state")
	out, err := cmd.CombinedOutput()
	if err == nil { t.Fatal("retired repository-state command accepted") }
	// go run adds an exit status line after the JSON; parse the response itself.
	start := strings.Index(string(out), "{")
	end := strings.LastIndex(string(out), "}")
	var result map[string]any
	if start < 0 || end < start || json.Unmarshal(out[start:end+1], &result) != nil || result["reason"] != "UNREGISTERED_DEVELOPER_VALIDATOR" { t.Fatalf("current CLI did not reject retired route explicitly: %v %s", err, out) }
}
