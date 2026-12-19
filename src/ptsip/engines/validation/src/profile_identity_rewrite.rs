use crate::profile_source::{profile_payload, read, registered_schema};
use crate::{profile, schema, source};
use serde_json::{json, Value};

pub const ALGORITHM: &str = "VERIFY_IDENTITY_ONLY_PROFILE_REWRITE_AGAINST_REGISTERED_TARGET_SCHEMA";
fn check_change(before: &[u8], after: &[u8], plan: &Value) -> Result<(Value, Value), String> {
    let from = source::text(plan, "source_declared_version")?;
    let target = source::text(plan, "target_contract")?;
    let revision = source::text(plan, "specification_revision")?;
    let family = source::text(plan, "specification_family")?;
    let transition = profile::transition(&json!({
        "source_contract_version":from,"target_contract_version":target,
        "source_revision":revision,"declared_transition":"IDENTITY_ONLY"
    }))?;
    if transition["allowed"] != true || from != family {
        return Err("no exact registered identity-only transition matches the plan".into());
    }
    let original = profile_payload(before)?;
    let mut expected = original.clone();
    let after = profile_payload(after)?;
    let ptsip = expected["ptsip"]
        .as_object_mut()
        .ok_or("source Profile is missing its ptsip mapping")?;
    if ptsip.get("version").and_then(Value::as_str) != Some(from) {
        return Err("source Profile version differs from the rewrite plan".into());
    }
    let spec = ptsip
        .get_mut("specification")
        .and_then(Value::as_object_mut)
        .ok_or("source Profile is missing its specification mapping")?;
    if spec.get("revision").and_then(Value::as_str) != Some(revision) {
        return Err("source specification revision differs from the rewrite plan".into());
    }
    if !transition["legacy_target_filename"].is_null() {
        if spec.contains_key("family") {
            return Err("historical source already declares the specification family".into());
        }
        spec.insert("family".into(), json!(family));
    }
    ptsip.insert("version".into(), json!(target));
    if expected != after {
        return Err(
            "rewrite changed Profile fields beyond the registered identity transition".into(),
        );
    }
    Ok((original, after))
}

pub fn verify(input: &Value) -> Result<Value, String> {
    let plan = &input["plan"];
    let repository = source::text(input, "root")?;
    let package = source::text(input, "package_root")?;
    let path = source::text(plan, "source_path")?;
    let before = source::text(input, "before_content")?.as_bytes();
    let observed = read(repository, path)?;
    let proposed = input["phase"] == "PROPOSED";
    let after = if proposed {
        source::text(input, "after_content")?.as_bytes()
    } else {
        observed.as_slice()
    };
    let after_sha256 = source::hash(after);
    let observed_sha256 = source::hash(&observed);
    let errors = (|| {
        if plan["source_sha256"] != source::hash(before)
            || (proposed && observed != before)
            || input["after_sha256"] != after_sha256
        {
            return Err("Profile rewrite byte evidence differs from the planned sources".into());
        }
        let (original, payload) = check_change(before, after, plan)?;
        // Both ends of an identity-only transition must use their own current,
        // pinned registered schema. Target validity alone is not evidence of
        // a valid registered source, or of an unchanged catalog.
        let catalog = read(package, "schemas/config.json")?;
        let (source_schema, source_path, source_bytes) =
            registered_schema(package, source::text(plan, "source_declared_version")?)
                .map_err(|error| format!("source Profile registration: {error}"))?;
        let (target_schema, target_path, target_bytes) =
            registered_schema(package, source::text(plan, "target_contract")?)?;
        let (source_diagnostics, _) =
            schema::validate_with_resolution(&source_schema, &original, None, None)?;
        let (mut diagnostics, _) =
            schema::validate_with_resolution(&target_schema, &payload, None, None)?;
        diagnostics.extend(
            source_diagnostics
                .into_iter()
                .map(|error| format!("source Profile: {error}")),
        );
        if payload["ptsip"]["profile_role"] == "DISTRIBUTED_EXAMPLE" {
            diagnostics.push("Project Profile rewrite requires a project-owned Profile".into());
        }
        if read(repository, path)? != observed
            || read(package, &source_path)? != source_bytes
            || read(package, &target_path)? != target_bytes
            || read(package, "schemas/config.json")? != catalog
        {
            return Err("Profile or registered schemas/catalog changed during rewrite verification".into());
        }
        Ok(diagnostics)
    })()
    .unwrap_or_else(|error| vec![error]);
    Ok(
        json!({"valid":errors.is_empty(),"errors":errors,"warnings":[],"observed_sha256":observed_sha256}),
    )
}
