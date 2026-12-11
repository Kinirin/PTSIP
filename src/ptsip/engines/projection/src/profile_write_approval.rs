//! WU-14 implementation candidate. Projection cannot issue approval.
use crate::source::{self, Root};
use serde_json::{json, Value};

/// Project only the same current discovered and evaluated binding. The
/// result remains non-authorizing; Execution must independently consume
/// the existing admitted authority and revalidate the current request.
pub(crate) fn produce(root_path: &str, discovered: &Value, evaluated: &Value) -> Result<Value, String> {
    if evaluated["valid"] != true || evaluated["execution_authorized"] != false
        || discovered["execution_authorized"] != false
        || evaluated["binding"] != *discovered
        || discovered["operation_id"] != "execution.profile.identity-rewrite"
        || evaluated["profile_validation"]["valid"] != true
    { return Err("matching Profile write validation evidence required".into()); }
    let mut root = Root::new(root_path)?;
    for field in ["registry_ref", "authority_ref", "manifest_ref", "contract_ref", "request_ref"] {
        root.bound(&discovered[field])?;
    }
    for field in ["profile_ref", "binding_ref"] {
        root.file(&discovered[field])?;
    }
    let path = source::text(&discovered["artifact_ref"], "path")?;
    let artifact = root.bytes(path, 268_435_456)?;
    if discovered["artifact_ref"]["sha256"] != source::hash(&artifact) {
        return Err("artifact changed before evidence production".into());
    }
    root.finish()?;
    if root.bytes(path, 268_435_456)? != artifact {
        return Err("artifact changed during evidence production".into());
    }
    Ok(json!({"binding": discovered,
              "profile_validation": evaluated["profile_validation"],
              "evidence_producer": "PROJECTION",
              "execution_authorized": false,
              "new_permission_granted": false}))
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn unvalidated_or_different_binding_does_not_produce_evidence() {
        let discovery = json!({"operation_id":"execution.profile.identity-rewrite","execution_authorized":false});
        for verdict in [
            json!({}),
            json!({"valid":true,"execution_authorized":true,"binding":discovery,"profile_validation":{"valid":true}}),
            json!({"valid":true,"execution_authorized":false,"binding":{},"profile_validation":{"valid":true}}),
            json!({"valid":true,"execution_authorized":false,"binding":discovery,"profile_validation":{"valid":false}}),
        ] {
            assert!(produce(".", &discovery, &verdict).is_err());
        }
    }
}
