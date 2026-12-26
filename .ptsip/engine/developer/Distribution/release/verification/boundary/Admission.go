package boundary

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"reflect"

	authoring "github.com/Kinirin/PTSIP/.ptsip/engine/developer/internal/contract_authoring"
)

const AdmissionPath = ".ptsip/contracts/release/Platform/Common/admission.json"
const OperationalAdmissionRef = AdmissionPath + "#/operational_admission"

// CheckAdmissionContract validates routing and constraints only. No candidate
// acquires publication authority from a checked-in projection.
func CheckAdmissionContract(root string) error {
	path, err := authoring.LocalFile(root, AdmissionPath)
	if err != nil {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// Option B projection: SRC-0009 temporary_publication_admission_20261220
	// execution_delegation.executor = PROJECT_OWNER_OR_AGENT_1 with the
	// enumerated release-scoped roles. Executor identity is SELF_DECLARED and
	// existing GitHub execution records are reused; independent role
	// authentication is withdrawn for this release. A declaration grants no
	// authority and publication_authorized stays false.
	expected := map[string]any{
		"schema_version":            "ptsip-release-admission/v2",
		"normative_policy_status":   "NOT_ACTIVE_NORMATIVE_POLICY",
		"old_root_policy_fallback":  "FORBIDDEN",
		"verification_module":       ".ptsip/engine/developer/Distribution/release/",
		"publication_authorized":    false,
		"verification_boundary_ref": ".ptsip/contracts/release/Platform/Common/verification-boundary.json",
		"decision_ref":              "MPD-ARCH-5000#SRC-0009/temporary_publication_admission_20261220",
		"plan":                      "plan-BR16/WU-BR-016/G04/S08",
		"repository":                "Kinirin/PTSIP",
		"branch":                    "main",
		"release_type":              "PTSIP_PACKAGE",
		"version":                   "0.3.8",
		"executor":                  "PROJECT_OWNER_OR_AGENT_1",
		"authorized_executors":      []any{"PROJECT_OWNER", "AGENT_1"},
		"executor_identity_recording": map[string]any{
			"role_declaration":                "SELF_DECLARED",
			"platform_execution_evidence":     "REUSE_EXISTING_GITHUB_EXECUTION_RECORDS",
			"independent_role_authentication": "NOT_REQUIRED_FOR_THIS_RELEASE",
			"declaration_grants_authority":    false,
		},
		"duplicate_prevention": "REQUIRED_PER_RELEASE_AND_DISTRIBUTION_SERVICE_WITH_PLATFORM_INDEPENDENCE_PRESERVED",
		"trigger":              "workflow_dispatch",
		"services":             []any{"GITHUB_NATIVE_ZIP", "PYPI_WHEEL"},
		"termination":          "RELEASE_COMPLETION_OR_OWNER_REVOCATION",
		"operational_admission": map[string]any{
			"observations":                   "INDEPENDENT_RUNTIME_OBSERVATION_OF_ALL_REQUIRED_CONDITIONS",
			"activation":                     "EXPLICIT_APPLICABLE_GOVERNING_PLAN_ACTIVATION_REQUIRED",
			"permit":                         "IN_MEMORY_EXACT_ARTIFACT_AND_RELEASE_INVOCATION",
			"caller_reports_grant_authority": false,
		},
		"required_conditions": []any{"VALID_EXPLICIT_OWNER_RELEASE_APPROVAL", "VALID_RELEASE_SPECIFIC_EXECUTOR_AUTHORITY", "GOVERNING_PLAN_AND_EFFECTIVE_ADMISSION_CONTRACT_ALIGNED", "EXACT_RELEASE_TARGET_SOURCE_AND_ARTIFACT_IDENTITY", "ALL_APPLICABLE_MANDATORY_VERIFICATION_AND_EVIDENCE_SATISFIED"},
	}
	dec := json.NewDecoder(f)
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return fmt.Errorf("invalid admission object")
	}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return err
		}
		name, ok := key.(string)
		var value any
		want, known := expected[name]
		if !ok || !known || dec.Decode(&value) != nil || !reflect.DeepEqual(value, want) {
			return fmt.Errorf("invalid or duplicate admission field %q", name)
		}
		delete(expected, name)
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') || len(expected) != 0 || dec.Decode(new(any)) != io.EOF {
		return fmt.Errorf("incomplete or trailing admission contract")
	}
	return nil
}
