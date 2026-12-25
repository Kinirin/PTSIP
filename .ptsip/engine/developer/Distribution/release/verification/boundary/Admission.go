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
		"executor":                  "AGENT_1",
		"trigger":                   "workflow_dispatch",
		"services":                  []any{"GITHUB_NATIVE_ZIP", "PYPI_WHEEL"},
		"termination":               "RELEASE_COMPLETION_OR_OWNER_REVOCATION",
		"required_conditions":       []any{"VALID_EXPLICIT_OWNER_RELEASE_APPROVAL", "VALID_RELEASE_SPECIFIC_EXECUTOR_AUTHORITY", "GOVERNING_PLAN_AND_EFFECTIVE_ADMISSION_CONTRACT_ALIGNED", "EXACT_RELEASE_TARGET_SOURCE_AND_ARTIFACT_IDENTITY", "ALL_APPLICABLE_MANDATORY_VERIFICATION_AND_EVIDENCE_SATISFIED"},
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
