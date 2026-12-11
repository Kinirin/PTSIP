use serde_json::{json, Value};
const CONTRACT: &str = include_str!("../contract.json");
const TRANSPORT: &str = include_str!("../transport.json");
const MANIFEST: &str = include_str!("../manifest.json");
mod rendering;
mod cli;
// WU-14 source candidate; no dispatch or registration until exact admission.
#[allow(dead_code)]
mod profile_write_approval;
mod source;
mod profile;
mod profile_conversion;
mod historical_templates;
fn evaluate(operation: &str, input: &Value) -> Result<Value, String> {
    match operation {
        "projection.migration.pp200-to-pp300" => return profile_conversion::project(input),
        _ => {}
    }
    if operation == "projection.profile.metadata" {
        return profile::metadata(input);
    }
    if operation == "projection.render" {
        return rendering::render(input);
    }
    let mut selected = serde_json::Map::new();
    for pointer in input["pointers"].as_array().ok_or("pointers required")? {
        let key = pointer.as_str().ok_or("pointer must be a string")?;
        if !key.starts_with('/') {
            return Err("explicit RFC 6901 pointer required".into());
        }
        let value = input["content"]
            .pointer(key)
            .ok_or("unknown projection pointer")?;
        if selected.insert(key.to_owned(), value.clone()).is_some() {
            return Err("duplicate projection pointer".into());
        }
    }
    Ok(
        json!({"context_id":input["context_id"],"projection":selected,"semantic_owner":"PROJECTION","source_semantics_owner":"CONTEXT"}),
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
        "projection.migration.pp200-to-pp300" => profile_conversion::ALGORITHM,
"projection.profile.metadata" => "PROJECT_EXPLICIT_PROFILE_AND_SPECIFICATION_METADATA_WITHOUT_SOURCE_MUTATION",
"projection.render" => "VERIFY_CURRENT_CONTEXT_SNAPSHOT_AND_SOURCE_THEN_APPLY_REGISTERED_PROJECTION_FIELDS_AND_OUTPUT_SCHEMA",

        "projection.select" => {
            "EXPLICIT_JSON_POINTER_SELECTION_WITHOUT_SOURCE_MUTATION_OR_LEGACY_OUTPUT_PARITY"
        }
        _ => return Err("unsupported registered adapter operation".into()),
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
    fn draft_profile_operations_are_no_longer_registered() {
        for operation in [
            "projection.migration.source",
            "projection.migration.coverage",
            "projection.migration.compatibility",
        ] {
            assert_eq!(dispatch(&request(json!({}), operation)).unwrap_err(), "unsupported operation");
        }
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
    fn output_selection_preserves_source_and_pointer_escaping() {
        let v = json!({"context_id":"c","content":{"a/b":{"~x":2}},"pointers":["/a~1b/~0x"]});
        let out = dispatch(&request(v.clone(), "projection.select")).unwrap();
        assert_eq!(out["projection"]["/a~1b/~0x"], 2);
        assert_eq!(v["content"]["a/b"]["~x"], 2);
    }
    #[test]
    fn missing_and_duplicate_pointers_fail() {
        for pointers in [json!(["/missing"]), json!(["/x", "/x"])] {
            assert!(dispatch(&request(
                json!({"context_id":"c","content":{"x":1},"pointers":pointers}),
                "projection.select"
            ))
            .is_err());
        }
    }
}
