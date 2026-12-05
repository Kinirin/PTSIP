use crate::profile_source::{profile_payload, read, registered_schema};
use crate::{profile, schema, source};
use serde_json::{json, Value};

pub const ALGORITHM: &str =
    "INDEPENDENTLY_READ_AND_VERIFY_DISCOVERED_PROFILE_AGAINST_REGISTERED_CONTRACT";
const CATALOG: &str = "schemas/config.json";
const SUPPORT: &str = "engines/discovery/profile-support.json";

fn verify_profile(input: &Value) -> Result<Result<Value, Vec<String>>, String> {
    let root = source::text(input, "root")?;
    let package = source::text(input, "package_root")?;
    let observation = &input["observation"];
    let contract = &input["contract"];
    let path = source::text(observation, "path")?;
    let version = source::text(observation, "declared_version")?;
    if profile::is_retired_source(version) {
        return Err("UNSUPPORTED_SOURCE_FAMILY: this Draft Profile has been retired".into());
    }
    let raw = read(root, path).map_err(|err| format!("PROFILE_PATH_OR_READ_ERROR: {err}"))?;
    if observation["content_sha256"] != source::hash(&raw) {
        return Err("PROFILE_CONTENT_STALE: bytes differ from the Discovery observation".into());
    }
    let payload = profile_payload(&raw).map_err(|err| format!("PROFILE_PARSE_ERROR: {err}"))?;
    let identity = &payload["ptsip"];
    let specification = &identity["specification"];
    if identity["version"] != observation["declared_version"]
        || specification["revision"] != observation["specification_revision"]
        || specification["source"] != observation["specification_source"]
    {
        return Err(
            "PROFILE_IDENTITY_MISMATCH: declared identity differs from the Discovery observation"
                .into(),
        );
    }
    let catalog = read(package, CATALOG)?;
    let supported = read(package, SUPPORT)?;
    if !source::parse(&supported)?[version]
        .as_array()
        .is_some_and(|ops| ops.iter().any(|op| op == "VALIDATE"))
    {
        return Err(
            "PROFILE_CONTRACT_UNSUPPORTED: version has no registered validation support".into(),
        );
    }
    let (registered, schema_path, schema_bytes) = registered_schema(package, version)
        .map_err(|err| format!("PROFILE_CONTRACT_UNRESOLVED: {err}"))?;
    if contract["contract_id"] != registered["$id"]
        || contract["version"] != version
        || contract["schema_resource"] != schema_path
        || contract["source_sha256"] != source::hash(&schema_bytes)
    {
        return Err(
            "PROFILE_CONTRACT_MISMATCH: Discovery selection differs from the registered schema"
                .into(),
        );
    }
    let (diagnostics, _) = schema::validate_with_resolution(&registered, &payload, None, None)?;
    if !diagnostics.is_empty() {
        return Ok(Err(diagnostics));
    }
    if read(root, path)? != raw
        || read(package, &schema_path)? != schema_bytes
        || read(package, CATALOG)? != catalog
        || read(package, SUPPORT)? != supported
    {
        return Err(
            "PROFILE_VERIFICATION_STALE: verification inputs changed during validation".into(),
        );
    }
    Ok(Ok(json!({
        "owner_root":root,
        "package_root":package,
        "observation":observation,
        "contract":contract,
        "scope":"REGISTERED_PROFILE_CONFORMANCE",
        "profile":payload
    })))
}

pub fn verify(input: &Value) -> Result<Value, String> {
    let result = verify_profile(input).unwrap_or_else(|err| Err(vec![err]));
    Ok(match result {
        Ok(evidence) => json!({"valid":true,"diagnostics":[],"evidence":evidence}),
        Err(diagnostics) => json!({"valid":false,"diagnostics":diagnostics,"evidence":null}),
    })
}
