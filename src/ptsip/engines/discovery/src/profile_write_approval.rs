//! WU-14 implementation candidate. No operation registration or permission grant.
use crate::{invocation, source::{self, Root}};
use serde_json::{json, Value};

/// Resolve the already admitted authority and the exact registered request.
/// Discovery returns references and observed identities, never a verdict.
pub(crate) fn lookup(input: &Value) -> Result<Value, String> {
    let mut root = Root::new(source::text(input, "root")?)?;
    let invocation_id = source::text(input, "invocation_id")?;
    let actor_id = source::text(input, "actor_id")?;
    let registry = root.bound(&input["registry_ref"])?;
    if registry["index_ref"] != "src/ptsip/engines/index.json" {
        return Err("official engine index required for Profile write".into());
    }
    let (index, index_hash) = root.read("src/ptsip/engines/index.json")?;
    invocation::verify(input)?;
    let (selected, _, _) = source::invocation(&mut root, &input["registry_ref"], invocation_id)?;
    let entries = index["official_engine_entries"].as_array().ok_or("official engine entries required")?;
    let entries: Vec<_> = entries.iter().filter(|e| e["kind"] == "EXECUTION").collect();
    if index["schema_version"] != "ptsip-official-engine-index/v1" || entries.len() != 1 {
        return Err("exact official Execution registration required".into());
    }
    let entry = entries[0];
    if entry["engine_id"] != selected["engine_id"]
        || entry["version"] != selected["engine_version"]
        || entry["capability_id"] != selected["capability_id"]
        || entry["manifest_ref"] != selected["manifest_ref"]["path"]
        || entry["contract_ref"] != selected["contract_ref"]["path"]
        || entry["execution_binding_ref"] != selected["binding_ref"]["path"]
        || !entry["operations"].as_array().ok_or("registered operations required")?
            .iter().any(|op| op == &selected["operation_id"]) {
        return Err("Profile write invocation differs from official registration".into());
    }
    if selected["operation_id"] != "execution.profile.identity-rewrite" {
        return Err("not an exact registered Profile write invocation".into());
    }
    let owner = root.file(&input["profile_ref"])?;
    let approval = root.bound(&input["authority_ref"])?;
    for value in [&owner, &approval] {
        source::text(value, "repository_id")?;
        source::text(value, "owner_id")?;
    }
    if registry["owner_id"] != owner["owner_id"] {
        return Err("invocation registry and admitted owner differ".into());
    }
    root.finish()?;
    Ok(json!({
        "index_ref": {"path": "src/ptsip/engines/index.json", "sha256": index_hash},
        "registry_ref": input["registry_ref"],
        "invocation_id": invocation_id,
        "actor_id": actor_id,
        "profile_ref": input["profile_ref"],
        "authority_ref": input["authority_ref"],
        "manifest_ref": selected["manifest_ref"],
        "contract_ref": selected["contract_ref"],
        "binding_ref": selected["binding_ref"],
        "request_ref": selected["request_ref"],
        "artifact_ref": selected["artifact_ref"],
        "operation_id": selected["operation_id"],
        "repository_id": owner["repository_id"],
        "owner_id": owner["owner_id"],
        "authority_owner_id": approval["owner_id"],
        "execution_authorized": false
    }))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn missing_invocation_or_authority_does_not_produce_discovery_evidence() {
        let input = json!({"root":".","invocation_id":"missing","actor_id":"actor"});
        assert!(lookup(&input).is_err());
        assert!(lookup(&json!({})).is_err());
    }
}
