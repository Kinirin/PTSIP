use serde_json::{json, Value};
const CONTRACT: &str = include_str!("../contract.json");
const TRANSPORT: &str = include_str!("../transport.json");
const MANIFEST: &str = include_str!("../manifest.json");
mod cases;
mod composition;
mod handoff;
mod retrieval;
mod schema;
#[cfg(test)]
mod schema_reference_tests;
mod source;
use source::planning;
mod rbac;
mod cli;
// WU-14 source candidate; no dispatch or registration until exact admission.
#[allow(dead_code)]
mod profile_write_approval;
mod user_contracts;
mod profile;
mod profile_identity_rewrite;
mod profile_observation;
mod profile_path;
mod profile_source;
mod profile_state;
mod profile_yaml;
mod repository;
mod rule_records;

fn evaluate(operation: &str, input: &Value) -> Result<Value, String> {
    match operation {
        "validation.profile.identity" => return profile::identity(input),
        "validation.profile.identity-rewrite" => return profile_identity_rewrite::verify(input),
        "validation.profile.verify-observation" => return profile_observation::verify(input),
        "validation.profile.transition" => return profile::transition(input),
        "validation.profile.rules" => return rule_records::validate(input),
        "validation.profile.path" => return profile_path::resolve(input),
        "validation.profile.transition-state" => return profile_state::transition_state(input),
        "validation.profile.convergence" => return profile_state::convergence(input),
        "validation.repository.snapshot" => return repository::compare(input),
        _ => {}
    }
    if user_contracts::algorithm(operation).is_some() {
        return user_contracts::evaluate(operation, input);
    }
    match operation {
        "validation.planning.impact" => return planning::impact(input),
        "validation.planning.prepare" => return planning::prepare(input),
        _ => {}
    }
    if matches!(
        operation,
        "validation.prepare-cases" | "validation.select-cases" | "validation.prepare-composition"
    ) {
        return cases::prepare(operation, input);
    }
    if operation == "validation.verify-context-handoff" {
        return handoff::verify_context(input);
    }
    if operation == "validation.verify-handoff" {
        let contract: Value = serde_json::from_str(CONTRACT).map_err(|e| e.to_string())?;
        return handoff::verify(input, &contract);
    }
    if operation == "validation.compose" {
        return composition::validate(input);
    }
    let (diagnostics, evidence) = schema::validate_with_resolution(
        &input["schema"],
        &input["instance"],
        input.get("schema_resources"),
        input.get("schema_resolution"),
    )?;
    Ok(
        json!({"valid":diagnostics.is_empty(),"diagnostics":diagnostics,"schema_resources_used":evidence,"ptsip_conformance_verdict":"NOT_ASSERTED"}),
    )
}
fn dispatch(request: &Value) -> Result<Value, String> {
    let contract: Value = serde_json::from_str(CONTRACT).map_err(|e| e.to_string())?;
    let manifest: Value = serde_json::from_str(MANIFEST).map_err(|e| e.to_string())?;
    let transport: Value = serde_json::from_str(TRANSPORT).map_err(|e| e.to_string())?;
    jsonschema::validate(&transport["request_schema"], request).map_err(|e| e.to_string())?;
    for (field, expected) in [
        ("engine_id", &manifest["engine_id"]),
        ("engine_version", &manifest["implementation_version"]),
        ("contract_id", &contract["contract_id"]),
        ("contract_version", &contract["version"]),
    ] {
        if &request[field] != expected {
            return Err(format!("current identity/version mismatch: {field}"));
        }
    }
    let operation = request["operation_id"]
        .as_str()
        .ok_or("operation identity required")?;
    let definition = contract["operations"]
        .as_array()
        .ok_or("closed contract operations required")?
        .iter()
        .find(|o| o["operation_id"] == operation)
        .ok_or("unsupported operation")?;
    jsonschema::validate(&definition["typed_input"], &request["input"])
        .map_err(|e| e.to_string())?;
    let algorithm = match operation {
        "validation.profile.identity" => "VALIDATE_EXPLICIT_SELECTED_PROFILE_IDENTITY_REVISION_AND_OPERATION_SUPPORT",
        "validation.profile.identity-rewrite" => profile_identity_rewrite::ALGORITHM,
        "validation.profile.verify-observation" => profile_observation::ALGORITHM,
        "validation.profile.transition" => "VERIFY_EXACT_REGISTERED_PROFILE_TRANSITION_WITHOUT_INTERMEDIATE_MATERIALIZATION",
        "validation.profile.rules" => "VALIDATE_OPAQUE_RULE_RECORD_IDS_AND_EXPLICIT_RELATION_GRAPH",
        "validation.profile.path" => profile_path::ALGORITHM,
        "validation.profile.transition-state" => profile_state::TRANSITION,
        "validation.profile.convergence" => profile_state::CONVERGENCE,
        "validation.repository.snapshot" => repository::ALGORITHM,
        "validation.planning.impact" => "VERIFY_HASH_BOUND_DEPENDENCY_GRAPH_AND_REPORT_TRANSITIVE_CONSUMER_SCOPE",
        "validation.planning.prepare" => "VERIFY_EXPLICIT_PLAN_STEPS_AND_BOUND_INVOCATION_IDENTITIES_WITHOUT_EXECUTION",
"validation.prepare-cases" => "VERIFY_CURRENT_CASE_CATALOG_REFERENCE_CLOSURE_AND_INDEPENDENT_INLINE_CASE_CONTRACTS",
"validation.select-cases" => "SELECT_EXPLICIT_CASE_IDS_OR_CURRENT_REGISTERED_SELECTOR_WITH_NO_EXECUTION",
"validation.prepare-composition" => "VERIFY_ALL_SELECTED_CASE_ADAPTERS_AND_CONTRACT_INPUTS_BEFORE_ANY_INVOCATION",

        "validation.contract" => {
            "INDEPENDENT_JSON_SCHEMA_VALIDATION_WITH_SCOPED_REFERENCE_RESOLUTION"
        }
        "validation.schema" => {
            "INDEPENDENT_JSON_SCHEMA_VALIDATION_WITH_SCOPED_REFERENCE_RESOLUTION"
        }
        "validation.typed-io" => {
            "INDEPENDENT_JSON_SCHEMA_VALIDATION_WITH_SCOPED_REFERENCE_RESOLUTION"
        }
        "validation.precondition" => {
            "INDEPENDENT_JSON_SCHEMA_VALIDATION_WITH_SCOPED_REFERENCE_RESOLUTION"
        }
        "validation.case" => {
            "INDEPENDENT_JSON_SCHEMA_VALIDATION_WITH_SCOPED_REFERENCE_RESOLUTION"
        }
        "validation.compose" => "EXPLICIT_OPTIONAL_INDEPENDENT_VALIDATION_CHECK_DAG_WITHOUT_IMPLICIT_VPMS_EQUIVALENCE",
        "validation.verify-handoff" => "VERIFY_CURRENT_VERSIONED_VPMS_RELATIONS_AND_FULL_RESPONSIBILITY_CLASSIFICATION_WITHOUT_PUBLIC_API_CUTOVER",
        "validation.verify-context-handoff" => "VERIFY_EXPLICIT_CONTEXT_SOURCE_AND_PROJECTION_OUTPUT_OWNERS_WITH_PRESERVED_PUBLIC_API",
        _ => user_contracts::algorithm(operation)
            .ok_or("unsupported registered adapter operation")?,
    };
    if definition["machine_semantics"]["algorithm"] != algorithm {
        return Err("unsupported neutral module semantics".into());
    }
    let output = evaluate(operation, &request["input"])?;
    jsonschema::validate(&definition["typed_output"], &output)
        .map_err(|e| format!("output contract violation: {e}"))?;
    Ok(output)
}
fn main() {
    cli::run();
}
#[cfg(test)]
mod tests {
    use super::*;
    fn request(input: Value, operation: &str) -> Value {
        let manifest: Value = serde_json::from_str(MANIFEST).unwrap();
        let c: Value = serde_json::from_str(CONTRACT).unwrap();
        json!({"engine_id":manifest["engine_id"],"engine_version":manifest["implementation_version"],"contract_id":c["contract_id"],"contract_version":c["version"],"operation_id":operation,"input":input})
    }
    #[test]
    fn planning_preparation_checks_bound_references() {
        let root = std::env::temp_dir().join(format!(
            "ptsip-planning-prepare-{}-{}",
            std::process::id(),
            std::time::SystemTime::now()
                .duration_since(std::time::UNIX_EPOCH)
                .unwrap()
                .as_nanos()
        ));
        std::fs::create_dir(&root).unwrap();
        let write = |path: &str, value: Value| {
            let bytes = serde_json::to_vec(&value).unwrap();
            std::fs::write(root.join(path), &bytes).unwrap();
            json!({"id":value["id"], "version":value["version"], "path":path,
                   "sha256":source::hash(&bytes)})
        };
        let plan_ref = write(
            "plan.json",
            json!({"id":"test-plan","version":"1","steps":[
                {"id":"load","dependencies":[],"invocation_id":"load-context"}
            ]}),
        );
        let invocation_ref = write(
            "invocation.json",
            json!({"id":"load-context","version":"1","engine_id":"engine",
                   "capability_id":"capability","contract_version":"2",
                   "operation_id":"context.load"}),
        );
        let mut input = json!({"root":root,"plan_ref":plan_ref,"invocation_refs":[invocation_ref]});
        let operation = "validation.planning.prepare";
        let prepared = dispatch(&request(input.clone(), operation)).unwrap();
        assert_eq!(prepared["step_ids"], json!(["load"]));
        assert_eq!(prepared["execution_authorized"], false);
        input["invocation_refs"] = json!([]);
        assert_eq!(dispatch(&request(input, operation)).unwrap_err(), "missing invocation reference");
        std::fs::remove_file(root.join("plan.json")).unwrap();
        std::fs::remove_file(root.join("invocation.json")).unwrap();
        std::fs::remove_dir(root).unwrap();
    }

    #[test]
    fn unknown_and_wrong_identity_fail_closed() {
        let r = request(json!({}), "UNKNOWN");
        assert!(dispatch(&r).is_err());
        let mut r = r;
        r["engine_version"] = json!("999.0.0");
        assert!(dispatch(&r).is_err());
    }
    #[test]
    fn invalid_input_and_unknown_fields_fail_closed() {
        let c: Value = serde_json::from_str(CONTRACT).unwrap();
        let op = c["operations"][0]["operation_id"].as_str().unwrap();
        let mut r = request(json!({}), op);
        assert!(dispatch(&r).is_err());
        r["grant_write"] = json!(true);
        assert!(dispatch(&r).is_err());
    }
    #[test]
    fn independent_capabilities_validate_without_conformance_claim() {
        for op in [
            "validation.contract",
            "validation.schema",
            "validation.typed-io",
            "validation.precondition",
            "validation.case",
        ] {
            let v = json!({"schema":{"type":"integer"},"instance":"bad"});
            let out = dispatch(&request(v, op)).unwrap();
            assert_eq!(out["valid"], false);
            assert_eq!(out["ptsip_conformance_verdict"], "NOT_ASSERTED");
        }
        let out = dispatch(&request(
            json!({"schema":{"type":"integer"},"instance":3}),
            "validation.schema",
        ))
        .unwrap();
        assert_eq!(out["valid"], true);
    }

    #[test]
    fn validates_shared_registered_rbac_conformance_cases() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../../schemas");
        let read_json = |relative: &str| -> Value {
            let path = root.join(relative);
            let bytes = std::fs::read(&path)
                .unwrap_or_else(|error| panic!("cannot read {}: {error}", path.display()));
            source::parse(&bytes)
                .unwrap_or_else(|error| panic!("invalid JSON in {}: {error}", path.display()))
        };
        let config = read_json("config.json");
        let registrations = config["storage"]["Responsibility-Authority"]
            .as_object()
            .expect("central RBAC structure registrations required");
        assert_eq!(registrations.len(), 3);
        let schemas = ["RA_list", "RAC_list", "AEC_list"].map(|key| {
            let row = &registrations[key];
            let relative = row["path"].as_str().expect("registered schema path");
            let filename = relative
                .strip_prefix("storage/rbac/")
                .expect("registered RBAC schema must be under storage/rbac");
            assert!(filename.ends_with(".schema.json") && !filename.contains(['/', '\\', ':']));
            let schema = read_json(relative);
            assert_eq!(schema["$id"], row["$id"]);
            assert_eq!(row["version"], "SCH.1.00");
            assert_eq!(schema["version"], row["version"]);
            assert_eq!(schema["$schema"], "https://json-schema.org/draft/2020-12/schema");
            (key, schema)
        });
        let fixture = read_json("../../tests/ptsip/rbac-list-conformance.json");
        let cases = fixture
            .as_array()
            .expect("conformance cases must be an array");
        assert!(!cases.is_empty(), "conformance cases must not be empty");
        for case in cases {
            let name = case["name"].as_str().expect("case name must be a string");
            let registration = case["registration"]
                .as_str()
                .expect("schema registration must be a string");
            let (_, schema) = schemas
                .iter()
                .find(|(key, _)| *key == registration)
                .unwrap_or_else(|| panic!("{name}: unknown registration {registration}"));
            let instance = case.get("instance").expect("case instance is required");
            let expected = case["valid"]
                .as_bool()
                .expect("case validity must be a boolean");
            let input = json!({"schema": schema, "instance": instance});
            let output = dispatch(&request(input, "validation.schema"))
                .unwrap_or_else(|error| panic!("{name}: {error}"));
            assert_eq!(output["valid"], expected, "{name}: {output}");
            assert_eq!(
                output["ptsip_conformance_verdict"], "NOT_ASSERTED",
                "{name}"
            );
        }
    }

    #[test]
    fn registered_plan_dates_require_rfc3339_timezone() {
        let root = std::path::Path::new(env!("CARGO_MANIFEST_DIR")).join("../../schemas/plan");
        let read = |name: &str| source::parse(&std::fs::read(root.join(name)).unwrap()).unwrap();
        let lifecycle = read("plan-lifecycle.schema.json");
        let test = |schema: &Value, instance: Value, resources: Option<&Value>, valid: bool| {
            let (errors, _) = schema::validate_with_resolution(schema, &instance, resources, None)
                .expect("registered Plan schema must compile");
            assert_eq!(errors.is_empty(), valid, "{instance}: {errors:?}");
        };
        let mut instance = json!({
            "status": "Approval.In_progress",
            "Creation_date": "2026-11-26T09:30:00+09:00",
            "last_modified_date": "2026-11-26T00:30:00Z",
            "completion_date": null
        });
        test(&lifecycle, instance.clone(), None, true);
        instance["completion_date"] = json!("2026-11-26");
        test(&lifecycle, instance.clone(), None, false);
        instance["completion_date"] = json!("2026-11-26T09:30:00+09:00");
        let plan = read("public-structure-plan.schema.json");
        let resources = json!([
            lifecycle,
            read("plan-identity.schema.json"),
            read("plan-unit.schema.json")
        ]);
        test(
            &plan,
            json!({"SchemaVersion": "SCH.1.00", "Plan_lifecycle": instance}),
            Some(&resources),
            true,
        );
        instance["last_modified_date"] = json!("2026-11-26T09:30:00");
        test(
            &plan,
            json!({"SchemaVersion": "SCH.1.00", "Plan_lifecycle": instance}),
            Some(&resources),
            false,
        );
    }

    #[test]
    fn schema_reference_cannot_trigger_external_resolution() {
        assert!(dispatch(&request(
            json!({"schema":{"$ref":"https://example.invalid/schema"},"instance":{}}),
            "validation.schema"
        ))
        .is_err());
    }

    #[test]
    fn registered_operations_and_composition_accept_explicit_schema_resources() {
        let resources = json!([{"$id":"urn:registered:string","type":"string"}]);
        for op in [
            "validation.contract",
            "validation.schema",
            "validation.typed-io",
            "validation.precondition",
            "validation.case",
        ] {
            let input = json!({"schema":{"$ref":"urn:registered:string"},"instance":"ok","schema_resources":resources});
            assert_eq!(dispatch(&request(input, op)).unwrap()["valid"], true);
        }
        let input = json!({"checks":[{"check_id":"a","operation_id":"validation.schema","schema":{"$ref":"urn:registered:string"},"instance":4,"depends_on":[]}],"schema_resources":resources});
        let output = dispatch(&request(input, "validation.compose")).unwrap();
        assert_eq!(output["valid_all"], false);
        assert_eq!(output["ptsip_conformance_verdict"], "NOT_ASSERTED");
    }
}
