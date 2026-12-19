//! WU-14 candidate: independently evaluate a current exact approval binding.
//! A validation result cannot create authority or activate an operation.
use crate::{profile_identity_rewrite, source::{self, Root}};
use serde_json::{json, Value};
use std::{fs, time::{SystemTime, UNIX_EPOCH}};

const OPERATION: &str = "execution.profile.identity-rewrite";
const RUNTIME_SCHEMA: &str = "src/ptsip/engines/execution/runtime-contracts.json";

fn now_ms() -> Result<u64, String> {
    u64::try_from(SystemTime::now().duration_since(UNIX_EPOCH)
        .map_err(|e| e.to_string())?.as_millis()).map_err(|e| e.to_string())
}

fn suitable(owner: &Value, approval: &Value, binding: &Value, manifest: &Value,
            contract: &Value, now: u64) -> Result<(), String> {
    for (actual, expected) in [
        (&approval["profile_ref"], &binding["profile_ref"]),
        (&approval["repository_id"], &owner["repository_id"]),
        (&approval["owner_id"], &owner["owner_id"]),
        (&approval["actor_id"], &binding["actor_id"]),
        (&approval["engine_id"], &manifest["engine_id"]),
        (&approval["capability_id"], &contract["contract_id"]),
        (&approval["contract_version"], &contract["version"]),
        (&approval["operation_id"], &binding["operation_id"]),
        (&approval["invocation_id"], &binding["invocation_id"]),
        (&approval["request_sha256"], &binding["request_ref"]["sha256"]),
        (&approval["artifact_sha256"], &binding["artifact_ref"]["sha256"]),
    ] {
        if actual.is_null() || actual != expected {
            return Err("approval does not cover the exact Profile write invocation".into());
        }
    }
    if binding["operation_id"] != OPERATION
        || approval["approval_source"] != "USER_EXPLICIT"
        || approval["status"] != "APPROVED"
        || approval["grant_is_engine_issued"] != false
    {
        return Err("existing explicit Profile write approval required".into());
    }
    if !owner["actors"].as_array().ok_or("owner actors required")?.contains(&binding["actor_id"]) {
        return Err("actor not admitted".into());
    }
    let subjects = owner["operation_subjects"].as_array().ok_or("owner subjects required")?;
    if subjects.iter().filter(|subject|
        subject["engine_id"] == manifest["engine_id"]
        && subject["capability_id"] == contract["contract_id"]
        && subject["contract_version"] == contract["version"]
        && subject["operation_id"] == OPERATION
    ).count() != 1 {
        return Err("exact Profile write mandate missing or ambiguous".into());
    }
    let starts = approval["not_before_unix_ms"].as_u64().ok_or("approval start required")?;
    let expires = approval["expires_unix_ms"].as_u64().ok_or("approval expiry required")?;
    if starts > now || now >= expires || starts >= expires {
        return Err("approval not currently valid".into());
    }
    Ok(())
}

/// Reopen current referenced records, check existing registered authority
/// schemas and run the existing Native PROPOSED Profile validation.
pub(crate) fn evaluate(root_path: &str, binding: &Value) -> Result<Value, String> {
    let mut root = Root::new(root_path)?;
    let registry = root.bound(&binding["registry_ref"])?;
    if registry["index_ref"] != "src/ptsip/engines/index.json"
        || binding["index_ref"]["path"] != registry["index_ref"] {
        return Err("official index binding required".into());
    }
    let index = root.file(&binding["index_ref"])?;
    let matches: Vec<_> = registry["invocations"].as_array().ok_or("invocations required")?
        .iter().filter(|entry| entry["id"] == binding["invocation_id"]).collect();
    if matches.len() != 1 { return Err("exact invocation required".into()); }
    let invocation = matches[0];
    for field in ["manifest_ref", "contract_ref", "binding_ref", "request_ref", "artifact_ref", "operation_id"] {
        if invocation[field].is_null() || invocation[field] != binding[field] {
            return Err(format!("discovered invocation changed: {field}"));
        }
    }
    if binding["execution_authorized"] != false || invocation["operation_id"] != OPERATION {
        return Err("not a registered Profile write target".into());
    }
    if binding["manifest_ref"]["path"] != "src/ptsip/engines/execution/manifest.json"
        || binding["contract_ref"]["path"] != "src/ptsip/engines/execution/contract.json" {
        return Err("existing Execution owner registration required".into());
    }
    let entries: Vec<_> = index["official_engine_entries"].as_array().ok_or("official engine entries required")?
        .iter().filter(|e| e["kind"] == "EXECUTION").collect();
    if index["schema_version"] != "ptsip-official-engine-index/v1" || entries.len() != 1 {
        return Err("exact official Execution registration required".into());
    }
    let entry = entries[0];
    if entry["engine_id"] != invocation["engine_id"]
        || entry["version"] != invocation["engine_version"]
        || entry["capability_id"] != invocation["capability_id"]
        || entry["manifest_ref"] != invocation["manifest_ref"]["path"]
        || entry["contract_ref"] != invocation["contract_ref"]["path"]
        || entry["execution_binding_ref"] != invocation["binding_ref"]["path"]
        || !entry["operations"].as_array().ok_or("registered operations required")?
            .iter().any(|op| op == OPERATION) {
        return Err("Profile write invocation differs from official registration".into());
    }
    let manifest = root.bound(&binding["manifest_ref"])?;
    let contract = root.bound(&binding["contract_ref"])?;
    if manifest["engine_id"] != invocation["engine_id"]
        || manifest["implementation_version"] != invocation["engine_version"]
        || contract["engine_id"] != manifest["engine_id"]
        || contract["contract_id"] != invocation["capability_id"]
        || contract["version"] != invocation["contract_version"]
        || manifest["capabilities"].as_array().ok_or("capabilities required")?
            .iter().filter(|r| *r == &binding["contract_ref"]).count() != 1
    { return Err("registered engine contract identity mismatch".into()); }
    let extensions: Vec<_> = manifest["extensions"].as_array().ok_or("extensions required")?
        .iter().filter(|r| r["path"] == RUNTIME_SCHEMA).collect();
    if extensions.len() != 1 { return Err("existing runtime authority schema registration required".into()); }
    let schemas = root.bound(extensions[0])?;
    if schemas["engine_id"] != manifest["engine_id"] {
        return Err("runtime schema owner mismatch".into());
    }
    let owner = root.file(&binding["profile_ref"])?;
    let approval = root.bound(&binding["authority_ref"])?;
    let stored = root.bound(&binding["request_ref"])?;
    for (schema, value) in [("owner_admission", &owner), ("authority_consumption", &approval),
                            ("invocation_registry", &registry), ("request", &stored)] {
        source::inline(&schemas[schema])?;
        jsonschema::validate(&schemas[schema], value).map_err(|e| format!("{schema}: {e}"))?;
    }
    if registry["owner_id"] != owner["owner_id"]
        || binding["repository_id"] != owner["repository_id"] || binding["owner_id"] != owner["owner_id"]
        || binding["authority_owner_id"] != approval["owner_id"] {
        return Err("discovered owner identity changed".into());
    }
    let request = &stored["request"];
    for (field, expected) in [
        ("engine_id", &invocation["engine_id"]), ("engine_version", &invocation["engine_version"]),
        ("contract_id", &invocation["capability_id"]), ("contract_version", &invocation["contract_version"]),
        ("operation_id", &invocation["operation_id"]),
    ] {
        if &request[field] != expected { return Err(format!("request identity mismatch: {field}")); }
    }
    let registered_bindings = root.file(&binding["binding_ref"])?;
    let native_bindings: Vec<_> = registered_bindings["bindings"].as_array().ok_or("native bindings required")?
        .iter().filter(|entry| entry["engine_id"] == invocation["engine_id"]
            && entry["engine_version"] == invocation["engine_version"]
            && entry["capability_id"] == invocation["capability_id"]
            && entry["contract_version"] == invocation["contract_version"]).collect();
    if native_bindings.len() != 1 || native_bindings[0]["permission_grant"] != false {
        return Err("exact registered native binding required".into());
    }
    let transport = root.bound(&native_bindings[0]["transport_ref"])?;
    source::inline(&transport["request_schema"])?;
    jsonschema::validate(&transport["request_schema"], request).map_err(|e| e.to_string())?;
    let operations: Vec<_> = contract["operations"].as_array().ok_or("registered operations required")?
        .iter().filter(|op| op["operation_id"] == OPERATION).collect();
    if operations.len() != 1 { return Err("Profile write contract not registered".into()); }
    source::inline(&operations[0]["typed_input"])?;
    jsonschema::validate(&operations[0]["typed_input"], &request["input"]).map_err(|e| e.to_string())?;
    let artifact_path = source::text(&binding["artifact_ref"], "path")?;
    let resolved_artifact = root.path(artifact_path)?;
    let filename = resolved_artifact.file_name().and_then(|v| v.to_str()).ok_or("artifact filename required")?;
    if native_bindings[0]["entrypoint"].as_str() != Some(filename.strip_suffix(".exe").unwrap_or(filename)) {
        return Err("registered artifact entrypoint mismatch".into());
    }
    let artifact = root.bytes(artifact_path, 268_435_456)?;
    if binding["artifact_ref"]["sha256"] != source::hash(&artifact) {
        return Err("artifact bytes differ from approval binding".into());
    }
    suitable(&owner, &approval, binding, &manifest, &contract, now_ms()?)?;
    let proposed = &request["input"];
    if proposed["phase"] != "PROPOSED"
        || proposed["plan"]["kind"] != "PP_IDENTITY_ONLY_REWRITE"
        || proposed["plan"]["source_declared_version"] != "pp.1.02"
        || proposed["plan"]["target_contract"] != "pp.2.00"
        || fs::canonicalize(source::text(proposed, "root")?).map_err(|e| e.to_string())?
            != fs::canonicalize(root_path).map_err(|e| e.to_string())?
    { return Err("unsupported or cross-owner Profile write request".into()); }
    let validation = profile_identity_rewrite::verify(proposed)?;
    if validation["valid"] != true {
        return Err(format!("Profile pre-validation failed: {}", validation["errors"]));
    }
    root.finish()?;
    if root.bytes(artifact_path, 268_435_456)? != artifact {
        return Err("artifact changed during approval evaluation".into());
    }
    suitable(&owner, &approval, binding, &manifest, &contract, now_ms()?)?;
    Ok(json!({"binding": binding, "profile_validation": validation, "valid": true,
              "execution_authorized": false}))
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn approval_suitability_never_reuses_unrelated_operation_or_request() {
        let manifest = json!({"engine_id":"execution"});
        let contract = json!({"contract_id":"contract","version":"1"});
        let owner = json!({"repository_id":"repo","owner_id":"owner","actors":["actor"],
            "operation_subjects":[{"engine_id":"execution","capability_id":"contract","contract_version":"1","operation_id":OPERATION}]});
        let binding = json!({"profile_ref":{"path":"owner.json","sha256":"owner-hash"},
            "actor_id":"actor","operation_id":OPERATION,"invocation_id":"write",
            "request_ref":{"sha256":"request-hash"},"artifact_ref":{"sha256":"artifact-hash"}});
        let approval = json!({"profile_ref":binding["profile_ref"],"repository_id":"repo","owner_id":"owner",
            "actor_id":"actor","engine_id":"execution","capability_id":"contract","contract_version":"1",
            "operation_id":OPERATION,"invocation_id":"write","request_sha256":"request-hash","artifact_sha256":"artifact-hash",
            "approval_source":"USER_EXPLICIT","status":"APPROVED","grant_is_engine_issued":false,
            "not_before_unix_ms":10,"expires_unix_ms":20});
        assert!(suitable(&owner,&approval,&binding,&manifest,&contract,15).is_ok());
        for (field, value) in [
            ("operation_id",json!("execution.invoke")),("actor_id",json!("other")),
            ("owner_id",json!("other")),("repository_id",json!("other")),
            ("request_sha256",json!("other")),("artifact_sha256",json!("other")),
            ("invocation_id",json!("other")),("contract_version",json!("2")),
            ("approval_source",json!("CALLER_DIGEST")),("status",json!("PENDING")),
            ("grant_is_engine_issued",json!(true)),
        ] {
            let mut changed = approval.clone();
            changed[field] = value;
            assert!(suitable(&owner,&changed,&binding,&manifest,&contract,15).is_err(), "{field}");
        }
        assert!(suitable(&owner,&approval,&binding,&manifest,&contract,20).is_err());
        assert!(suitable(&owner,&approval,&binding,&manifest,&contract,9).is_err());
        let mut changed = owner.clone();
        changed["operation_subjects"] = json!([]);
        assert!(suitable(&changed,&approval,&binding,&manifest,&contract,15).is_err());
    }
}
