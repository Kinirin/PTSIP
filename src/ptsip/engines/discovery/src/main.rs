use ptsip_engine_discovery::source;
#[cfg(test)]
use serde_json::json;
use serde_json::Value;
const CONTRACT: &str = include_str!("../contract.json");
const TRANSPORT: &str = include_str!("../transport.json");
const MANIFEST: &str = include_str!("../manifest.json");
mod environment;
mod invocation;
mod registry;
mod profile;
mod profile_candidates;
mod repository;
mod rule_records;
mod cli;
// WU-14 source candidate; no dispatch or registration until exact admission.
#[allow(dead_code)]
mod profile_write_approval;

fn evaluate(operation: &str, input: &Value) -> Result<Value, String> {
    match operation {
        "discovery.profile.contract" => return profile::contract(input),
        "discovery.profile.catalog" => return profile::catalog(input),
        "discovery.profile.rules" => return rule_records::resolve(input),
        "discovery.profile.candidates" => return profile_candidates::discover(input),
        "discovery.repository.inspect" => return repository::inspect(input),
        _ => {}
    }
    if operation == "discovery.planning" {
        return registry::discover_plan(input);
    }
    if operation == "discovery.check-environment" {
        return environment::assess(input);
    }
    if operation == "discovery.verify-invocation" {
        return invocation::verify(input);
    }
    registry::verify(input, operation == "discovery.resolve")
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
        "discovery.planning" => "RESOLVE_EXPLICIT_PLAN_CATALOG_AND_VERIFY_SELECTED_SOURCE_IDENTITY_VERSION_AND_DIGEST",
        "discovery.check-environment" => "ASSESS_REGISTERED_OFFICIAL_ENGINE_SOURCE_TRANSPORT_AND_DECLARED_DEPENDENCY_EVIDENCE_WITHOUT_ACTIVATION",
        "discovery.verify-invocation" => {
            "VERIFY_REGISTERED_CURRENT_ENGINE_BINDING_REQUEST_AND_NATIVE_ARTIFACT_WITHOUT_GRANT"
        }

        "discovery.resolve" => {
            "VERIFY_CURRENT_OWNER_SOURCE_HASH_CLOSURE_THEN_EXACT_REGISTERED_CAPABILITY"
        }
        "discovery.verify-registry" => {
            "VERIFY_CURRENT_OWNER_SOURCE_HASH_CLOSURE_WITHOUT_AUTHORIZATION"
        }
        "discovery.profile.rules" => rule_records::ALGORITHM,
        "discovery.profile.candidates" => profile_candidates::ALGORITHM,
        "discovery.repository.inspect" => repository::ALGORITHM,
        _ => profile::algorithm(operation).ok_or("unsupported registered adapter operation")?,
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
    fn self_reported_current_flags_are_not_source_proof() {
        let input = json!({"engine_id":"e","capability_id":"c","version":"1","contract_id":"k","registrations":[{"current":true,"eligible":true}]});
        assert!(dispatch(&request(input, "discovery.resolve")).is_err());
    }
}
