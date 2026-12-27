package specification

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

const legacy038OwnerPlan = "src/planning/0.3.8/ptsip-schema-centralization.plan.json"
const legacy038PlanPath = "src/ptsip/schemas/plan/public-structure-plan.v1.schema.json"
const legacy038PlanID = "urn:ptsip:contract:public-structure-plan"

type HistoricalLineageResource struct {
	Path, SHA256, Role string
}
type HistoricalLineageEvidence struct {
	OwnerPath, OwnerSHA, OwnerPlanID, Decision                           string
	OwnerPointers                                                        []string
	PriorSource, PriorArtifact                                           []HistoricalLineageResource
	MappedPredecessorPath, MappedPredecessorID, MappedPredecessorVersion string
	MappedSourcePresent, MappedArtifactPresent                           bool
	MappedIdentitySourceMatches, MappedIdentityArtifactMatches           []string
}
type legacy038Owner struct {
	doc map[string]any
	sha string
}

// Select only relevant approved owner records, rejecting duplicate selected
// fields and malformed syntax. The existing large legacy plan also contains
// unrelated draft records (including duplicate keys); those are not evidence
// for this judgment and are not admitted or interpreted.
func select038OwnerFields(raw []byte, fields ...string) (map[string]json.RawMessage, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	token, err := dec.Token()
	if err != nil || token != json.Delim('{') {
		return nil, fmt.Errorf("owner root is not an object")
	}
	out := map[string]json.RawMessage{}
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			return nil, err
		}
		name, ok := k.(string)
		if !ok {
			return nil, fmt.Errorf("invalid owner field")
		}
		var value json.RawMessage
		if err = dec.Decode(&value); err != nil {
			return nil, err
		}
		if !slices.Contains(fields, name) {
			continue
		}
		if out[name] != nil {
			return nil, fmt.Errorf("duplicate selected owner field %s", name)
		}
		out[name] = value
	}
	token, err = dec.Token()
	if err != nil || token != json.Delim('}') {
		return nil, fmt.Errorf("invalid owner object closure")
	}
	var trailing json.RawMessage
	if err = dec.Decode(&trailing); err != io.EOF {
		return nil, fmt.Errorf("trailing owner data")
	}
	for _, k := range fields {
		if out[k] == nil {
			return nil, fmt.Errorf("owner field absent %s", k)
		}
	}
	return out, nil
}
func read038Owner(ctx context.Context, revision string, read revisionReader) (legacy038Owner, error) {
	raw, err := read(ctx, revision, legacy038OwnerPlan)
	if err != nil {
		return legacy038Owner{}, err
	}
	selected, err := select038OwnerFields(raw, "plan_id", "approved_direction", "target_schemas", "source_migration_ledger", "policy_v4_rbac_focus")
	if err != nil {
		return legacy038Owner{}, err
	}
	doc := map[string]any{}
	for k, b := range selected {
		var sub map[string]json.RawMessage
		switch k {
		case "approved_direction":
			sub, err = select038OwnerFields(b, "policy_v4_legacy_compatibility", "policy_v4_v3_field_inheritance", "policy_v4_registry_key", "rbac_pp300_contract", "plan_schema_2026_11_20")
		case "policy_v4_rbac_focus":
			sub, err = select038OwnerFields(b, "source_evidence", "excluded_field_basis", "scoped_design_approval")
		default:
			doc[k], err = jsondoc.Decode(b)
		}
		if err != nil {
			return legacy038Owner{}, err
		}
		if sub != nil {
			val := map[string]any{}
			for key, body := range sub {
				val[key], err = jsondoc.Decode(body)
				if err != nil {
					return legacy038Owner{}, err
				}
			}
			doc[k] = val
		}
	}
	if doc["plan_id"] != "PTSIP-038-SCHEMA-CENTRALIZATION" {
		return legacy038Owner{}, fmt.Errorf("historical lineage owner plan identity differs")
	}
	return legacy038Owner{doc: doc, sha: digestHistory(raw)}, nil
}
func oneOwnerRow(rows any, field, key string) (map[string]any, int, bool) {
	var matched map[string]any
	idx := -1
	for i, r := range source.Array(rows) {
		m := source.Object(r)
		if m[field] != key {
			continue
		}
		if idx >= 0 {
			return nil, -1, false
		}
		matched, idx = m, i
	}
	return matched, idx, idx >= 0
}
func hasOwnerValue(rows any, value string) bool {
	for _, v := range source.Array(rows) {
		if v == value {
			return true
		}
	}
	return false
}

// Resolve only owner-declared lineage. Related paths are evidence of the
// old owner domains, not a heuristic for selecting a predecessor. A known
// predecessor is compared only from its exact Git and published member bytes.
func resolve038OwnerLineage(ctx context.Context, owner legacy038Owner, c PublishedContract, previous Publication, read revisionReader, prior map[string]*zip.File, seen map[string]bool, sourceDigests, artifactDigests map[string]string, oldPlanSourceMatches, oldPlanArtifactMatches []string) (HistoricalLineageEvidence, []byte, error) {
	e := HistoricalLineageEvidence{OwnerPath: legacy038OwnerPlan, OwnerSHA: owner.sha, OwnerPlanID: "PTSIP-038-SCHEMA-CENTRALIZATION"}
	directions := source.Object(owner.doc["approved_direction"])
	focus := source.Object(owner.doc["policy_v4_rbac_focus"])
	approval := source.Object(focus["scoped_design_approval"])
	target, i, ok := oneOwnerRow(owner.doc["target_schemas"], "path", c.SourcePath)
	if !ok {
		return e, nil, fmt.Errorf("registered schema owner target not unique")
	}
	e.OwnerPointers = append(e.OwnerPointers, fmt.Sprintf("/target_schemas/%d", i))
	add := func(prefix, role string, rows map[string]string, into *[]HistoricalLineageResource) {
		for p, d := range rows {
			if strings.HasPrefix(p, prefix) {
				*into = append(*into, HistoricalLineageResource{p, d, role})
			}
		}
	}
	sortRows := func(v []HistoricalLineageResource) {
		slices.SortFunc(v, func(a, b HistoricalLineageResource) int { return strings.Compare(a.Path, b.Path) })
	}
	defer func() { sortRows(e.PriorSource); sortRows(e.PriorArtifact) }()
	// Prior support owner is explicit: capability catalog, not project
	// authority. Verify its actual registered source and published mirror.
	supportPath := "src/policy/registries/ptsip-support-authority-schema-registry.yaml"
	supportMember := "ptsip/support/registries/ptsip-support-authority-schema-registry.yaml"
	supportPresent := seen[supportPath] || prior[supportMember] != nil
	for n := range artifactDigests {
		if strings.HasPrefix(n, "ptsip/support/schemas/") {
			supportPresent = true
			break
		}
	}
	if supportPresent {
		b, err := read(ctx, previous.SourceSHA, supportPath)
		if err != nil {
			return e, nil, err
		}
		p, err := readWheelContract(prior[supportMember])
		if err != nil || !bytes.Equal(p, b) {
			return e, nil, fmt.Errorf("prior support registry bytes unresolved")
		}
		d, err := source.Decode(b)
		if err != nil || d["registry_role"] != "SUPPORT_AUTHORITY_CAPABILITY_CATALOG_NOT_PROJECT_AUTHORITY" || d["policy_class"] != "PTSIP_SUPPORT_FEATURE" {
			return e, nil, fmt.Errorf("historical support owner role unresolved")
		}
		for _, prefix := range []string{"src/policy/schemas/", "src/policy/registries/", "src/policy/index.yaml"} {
			add(prefix, "LEGACY_SUPPORT_FEATURE_OWNER", sourceDigests, &e.PriorSource)
		}
		for _, prefix := range []string{"ptsip/support/schemas/", "ptsip/support/registries/"} {
			add(prefix, "LEGACY_SUPPORT_FEATURE_OWNER", artifactDigests, &e.PriorArtifact)
		}
	}
	switch c.Domain {
	case "policy":
		if approval["source"] != "PROJECT_OWNER_EXPLICIT" || approval["state"] != "APPROVED_CONTINUOUS_DEPENDENCY_DRIVEN_IMPLEMENTATION" || directions["policy_v4_registry_key"] != c.Key || directions["policy_v4_legacy_compatibility"] != "NONE" || directions["policy_v4_v3_field_inheritance"] != "FORBIDDEN" || target["decision"] != "EXACT_USER_APPROVED_V4_NEW_CONTRACT_NOT_LEGACY_MIGRATION" || !hasOwnerValue(focus["excluded_field_basis"], ".ptsip/**") {
			return e, nil, fmt.Errorf("owner decision excluding old policy contract lineage unresolved")
		}
		for _, v := range source.Array(source.Object(focus["source_evidence"])["policy"]) {
			row := source.Object(v)
			if row["eligible_as_v4_source"] != false || row["role"] != "LEGACY_VALIDATION_OWNED_NOT_V4_AUTHORITY" {
				return e, nil, fmt.Errorf("legacy policy source role unresolved")
			}
		}
		if len(source.Array(source.Object(focus["source_evidence"])["policy"])) == 0 || !hasOwnerValue(approval["included_contracts"], "Policy_Content") {
			return e, nil, fmt.Errorf("legacy policy evidence absent")
		}
		add(".ptsip/contracts/schemas/", "DEVELOPER_CONTRACT_EXCLUDED_BY_OWNER", sourceDigests, &e.PriorSource)
		add(".ptsip/contracts/schemas/", "DEVELOPER_CONTRACT_EXCLUDED_BY_OWNER", artifactDigests, &e.PriorArtifact)
		add("src/ptsip/engines/validation/src/policy/", "LEGACY_VALIDATION_OWNED_NOT_V4_AUTHORITY", sourceDigests, &e.PriorSource)
		add("ptsip/engines/validation/src/policy/", "LEGACY_VALIDATION_OWNED_NOT_V4_AUTHORITY", artifactDigests, &e.PriorArtifact)
		e.OwnerPointers = append(e.OwnerPointers, "/approved_direction/policy_v4_legacy_compatibility", "/approved_direction/policy_v4_v3_field_inheritance", "/policy_v4_rbac_focus/source_evidence/policy", "/policy_v4_rbac_focus/excluded_field_basis", "/policy_v4_rbac_focus/scoped_design_approval")
		e.Decision = "OWNER_EXPLICIT_NEW_V4_NOT_LEGACY_MIGRATION"
	case "rbac":
		row, j, ok := oneOwnerRow(owner.doc["source_migration_ledger"], "target_path", c.SourcePath)
		if !ok || approval["source"] != "PROJECT_OWNER_EXPLICIT" || approval["state"] != "APPROVED_CONTINUOUS_DEPENDENCY_DRIVEN_IMPLEMENTATION" || !hasOwnerValue(approval["included_contracts"], c.Key) || directions["rbac_pp300_contract"] != "PRESERVE_UNCHANGED_NO_REUSE" || row["retention"] != "IMMUTABLE_PP300_HISTORICAL_SOURCE" {
			return e, nil, fmt.Errorf("owner role-specific RBAC lineage unresolved")
		}
		switch c.Key {
		case "RA_list":
			if row["action"] != "OLD_PP300_SOURCE_RETAINED_NOT_V4_FIELD_BASIS" || target["decision"] != "ONE_RA_LIST_OWNS_RELATIONSHIPS" {
				return e, nil, fmt.Errorf("RA owner exclusion unresolved")
			}
		case "RAC_list", "AEC_list":
			if row["action"] != "REVIEW_CONTRACT_MEANING_FOR_NEW_RBAC_SCHEMA_NOT_COPY_OR_DELETE_OLD_PP300" || target["legacy_contract_transfer_allowed"] != false || target["proposed_field_review_status"] != "REJECTED_ALL_PREVIOUS_FIELDS" {
				return e, nil, fmt.Errorf("condition owner exclusion unresolved")
			}
		default:
			return e, nil, fmt.Errorf("unregistered RBAC history role")
		}
		e.OwnerPointers = append(e.OwnerPointers, fmt.Sprintf("/source_migration_ledger/%d", j), "/approved_direction/rbac_pp300_contract", "/policy_v4_rbac_focus/scoped_design_approval")
		consumer, j, ok := oneOwnerRow(source.Object(focus["source_evidence"])["code_consumers"], "file", "src/ptsip/engines/validation/src/rbac.rs")
		if !ok || !strings.Contains(source.String(consumer["responsibility"]), "NOT a field-definition source for new central schemas") {
			return e, nil, fmt.Errorf("legacy compile-sealed responsibility boundary unresolved")
		}
		e.OwnerPointers = append(e.OwnerPointers, fmt.Sprintf("/policy_v4_rbac_focus/source_evidence/code_consumers/%d", j))
		// Published compile-sealed candidate index and field registry expressly
		// disavow contract ownership. They are independently retained records.
		for _, check := range []struct{ p, k, v string }{
			{"src/ptsip/specdata/compile-sealed-rbac/candidate-index.json", "status", "DRAFT_NON_NORMATIVE"},
			{"src/ptsip/specdata/compile-sealed-rbac-registry-fields.json", "purpose", "ID_AND_FILE_REFERENCE_DISCOVERY_NOT_CONTRACT_OWNERSHIP"},
		} {
			member := strings.TrimPrefix(check.p, "src/")
			if !seen[check.p] && prior[member] == nil {
				continue
			}
			b, err := read(ctx, previous.SourceSHA, check.p)
			if err != nil {
				return e, nil, err
			}
			raw, err := readWheelContract(prior[member])
			if err != nil || !bytes.Equal(raw, b) {
				return e, nil, fmt.Errorf("prior RBAC registry bytes differ")
			}
			d, err := jsondoc.Decode(b)
			if err != nil || source.Object(d)[check.k] != check.v {
				return e, nil, fmt.Errorf("prior RBAC registry role unresolved")
			}
		}
		// Legacy root authority wrappers resolve the support-feature schema
		// instead of the current RA/RAC/AEC list ownership. The transition
		// registry expressly describes preauthorized implementation transitions.
		for _, row := range []struct{ path, ref string }{
			{"schemas/ptsip-project-authority-record.schema.json", "ptsip-support-project-authority-record.schema.json"},
			{"schemas/ptsip-authority-eligibility-result.schema.json", "ptsip-support-authority-eligibility-result.schema.json"},
		} {
			if !seen[row.path] {
				continue
			}
			raw, err := read(ctx, previous.SourceSHA, row.path)
			if err != nil {
				return e, nil, err
			}
			v, err := jsondoc.Decode(raw)
			if err != nil || source.Object(v)["$ref"] != row.ref {
				return e, nil, fmt.Errorf("legacy authority wrapper owner unresolved")
			}
			e.PriorSource = append(e.PriorSource, HistoricalLineageResource{row.path, digestHistory(raw), "LEGACY_WRAPPER_REFERENCES_SUPPORT_FEATURE_SCHEMA_NOT_RBAC_LIST"})
		}
		transition := "schemas/ptsip-authorization-transition.schema.json"
		if seen[transition] {
			raw, err := read(ctx, previous.SourceSHA, transition)
			if err != nil {
				return e, nil, err
			}
			v, err := jsondoc.Decode(raw)
			if err != nil {
				return e, nil, err
			}
			props := source.Object(source.Object(v)["properties"])
			if source.Object(props["registry_role"])["const"] != "PROJECT_OWNER_PREAUTHORIZED_IMPLEMENTATION_TRANSITION_CATALOG" || source.Object(props["project_authority"])["const"] != false {
				return e, nil, fmt.Errorf("legacy transition registry role unresolved")
			}
			e.PriorSource = append(e.PriorSource, HistoricalLineageResource{transition, digestHistory(raw), "PREAUTHORIZED_IMPLEMENTATION_TRANSITION_CATALOG_NOT_PROJECT_AUTHORITY"})
		}
		add(".ptsip/contracts/schemas/compile-sealed-rbac/", "DEVELOPER_LEGACY_COMPILE_SEALED_CONTRACT", sourceDigests, &e.PriorSource)
		add("src/ptsip/specdata/compile-sealed-rbac", "LEGACY_COMPILE_SEALED_NON_OWNER", sourceDigests, &e.PriorSource)
		add("ptsip/specdata/compile-sealed-rbac", "LEGACY_COMPILE_SEALED_NON_OWNER", artifactDigests, &e.PriorArtifact)
		add("src/ptsip/compile_sealed_rbac/", "PP300_CONSUMER_NOT_CURRENT_SCHEMA_OWNER", sourceDigests, &e.PriorSource)
		add("ptsip/compile_sealed_rbac/", "PP300_CONSUMER_NOT_CURRENT_SCHEMA_OWNER", artifactDigests, &e.PriorArtifact)
		e.Decision = "OWNER_EXPLICIT_INDEPENDENT_RBAC_NO_PP300_REUSE"
	case "plan":
		row, j, ok := oneOwnerRow(owner.doc["source_migration_ledger"], "target_path", c.SourcePath)
		d := source.Object(directions["plan_schema_2026_11_20"])
		if !ok || d["authority"] != "USER_EXPLICIT_EXACT_FINAL_CREATION_PATH_APPROVAL" || d["owner"] != "PRODUCT_PLAN_SCHEMA_DOMAIN" || d["structure_path"] != c.SourcePath || row["source_path"] != legacy038PlanPath || row["action"] != "RETIRED_V1_SOURCE_HISTORICAL_EVIDENCE_ONLY; DO_NOT_REEXECUTE_CREATION" || row["target_owner"] != "PRODUCT_PLAN_SCHEMA_DOMAIN" || !hasOwnerValue(target["sources"], legacy038PlanPath) {
			return e, nil, fmt.Errorf("owner declared Plan predecessor mapping unresolved")
		}
		e.OwnerPointers = append(e.OwnerPointers, fmt.Sprintf("/source_migration_ledger/%d", j), "/approved_direction/plan_schema_2026_11_20")
		e.MappedPredecessorPath = legacy038PlanPath
		e.MappedPredecessorID = legacy038PlanID
		e.MappedPredecessorVersion = "v.1"
		member := strings.TrimPrefix(legacy038PlanPath, "src/")
		e.MappedSourcePresent = seen[legacy038PlanPath]
		e.MappedArtifactPresent = prior[member] != nil
		e.MappedIdentitySourceMatches = oldPlanSourceMatches
		e.MappedIdentityArtifactMatches = oldPlanArtifactMatches
		add("developer/planning/schemas/", "DEVELOPER_PLAN_NOT_PRODUCT_PLAN_OWNER", sourceDigests, &e.PriorSource)
		add("developer/bindings/schemas/", "DEVELOPER_PLAN_NOT_PRODUCT_PLAN_OWNER", sourceDigests, &e.PriorSource)
		if e.MappedSourcePresent && e.MappedArtifactPresent {
			b, err := read(ctx, previous.SourceSHA, legacy038PlanPath)
			if err != nil {
				return e, nil, err
			}
			p, err := readWheelContract(prior[member])
			if err != nil || !bytes.Equal(b, p) {
				return e, nil, fmt.Errorf("mapped prior Plan published bytes differ")
			}
			v, err := jsondoc.Decode(b)
			if err != nil || source.Object(v)["$id"] != legacy038PlanID || source.Object(v)["version"] != "v.1" {
				return e, nil, fmt.Errorf("mapped prior Plan identity differs")
			}
			e.Decision = "RECOVERED_OWNER_MAPPED_PUBLISHED_PLAN_PREDECESSOR"
			return e, b, nil
		}
		if e.MappedSourcePresent || e.MappedArtifactPresent || len(oldPlanSourceMatches) > 0 || len(oldPlanArtifactMatches) > 0 {
			return e, nil, fmt.Errorf("possible mapped earlier Plan predecessor remains unresolved")
		}
		e.Decision = "OWNER_MAPPED_PLAN_PREDECESSOR_ABSENT_IN_EXACT_PRIOR_SOURCE_AND_PUBLICATION"
	default:
		return e, nil, fmt.Errorf("unregistered legacy schema role")
	}
	return e, nil, nil
}
