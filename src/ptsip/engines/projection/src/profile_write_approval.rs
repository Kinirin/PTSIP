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
    let registry = root.bound(&discovered["registry_ref"])?;
    let approval = root.bound(&discovered["authority_ref"])?;
    root.bound(&discovered["manifest_ref"])?;
    root.bound(&discovered["contract_ref"])?;
    let stored = root.bound(&discovered["request_ref"])?;
    let owner = root.file(&discovered["profile_ref"])?;
    root.file(&discovered["binding_ref"])?;
    if registry["index_ref"] != "src/ptsip/engines/index.json"
        || discovered["index_ref"]["path"] != registry["index_ref"] {
        return Err("official index binding required".into());
    }
    root.file(&discovered["index_ref"])?;
    let matches: Vec<_> = registry["invocations"].as_array().ok_or("registered invocations required")?
        .iter().filter(|entry| entry["id"] == discovered["invocation_id"]).collect();
    if matches.len() != 1 {
        return Err("exact registered invocation required".into());
    }
    for field in ["manifest_ref", "contract_ref", "binding_ref", "request_ref", "artifact_ref", "operation_id"] {
        if discovered[field].is_null() || discovered[field] != matches[0][field] {
            return Err(format!("registered invocation changed: {field}"));
        }
    }
    if registry["owner_id"] != owner["owner_id"]
        || discovered["repository_id"] != owner["repository_id"]
        || discovered["owner_id"] != owner["owner_id"]
        || discovered["authority_owner_id"] != approval["owner_id"]
        || approval["owner_id"] != owner["owner_id"]
        || approval["actor_id"] != discovered["actor_id"]
        || approval["invocation_id"] != discovered["invocation_id"]
        || approval["request_sha256"] != discovered["request_ref"]["sha256"]
        || approval["artifact_sha256"] != discovered["artifact_ref"]["sha256"] {
        return Err("observed authority binding changed".into());
    }
    if evaluated["profile_validation"]["errors"].as_array().is_none_or(|e| !e.is_empty())
        || evaluated["profile_validation"]["observed_sha256"] != stored["request"]["input"]["plan"]["source_sha256"]
        || stored["request"]["input"]["plan"]["source_sha256"].as_str().is_none_or(|s| s.len() != 64) {
        return Err("exact original byte observation required for projection".into());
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
