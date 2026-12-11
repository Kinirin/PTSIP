//! WU-14 implementation candidate. No operation registration or permission grant.
use crate::{invocation, source::{self, Root}};
use serde_json::{json, Value};

/// Resolve the already admitted authority and the exact registered request.
/// Discovery returns references and observed identities, never a verdict.
pub(crate) fn lookup(input: &Value) -> Result<Value, String> {
    let mut root = Root::new(source::text(input, "root")?)?;
    let invocation_id = source::text(input, "invocation_id")?;
    let actor_id = source::text(input, "actor_id")?;
    invocation::verify(input)?;
    let (selected, _, _) = source::invocation(&mut root, &input["registry_ref"], invocation_id)?;
    if selected["operation_id"] != "execution.profile.identity-rewrite" {
        return Err("not an exact registered Profile write invocation".into());
    }
    let owner = root.file(&input["profile_ref"])?;
    let approval = root.bound(&input["authority_ref"])?;
    for value in [&owner, &approval] {
        source::text(value, "repository_id")?;
        source::text(value, "owner_id")?;
    }
    root.finish()?;
    Ok(json!({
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
