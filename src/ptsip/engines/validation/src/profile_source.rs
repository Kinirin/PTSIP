use crate::{profile_path, profile_yaml, source};
use serde_json::{json, Value};
use std::fs::File;
use std::io::Read;
use std::path::PathBuf;

const RESOURCE_LIMIT: u64 = 2_097_152;

pub(crate) fn read(root: &str, path: &str) -> Result<Vec<u8>, String> {
    let location = profile_path::resolve(&json!({"root": root,"path": path}))?;
    if location["normalized_path"] != path {
        return Err("Profile resource path must already be normalized".into());
    }
    let path = PathBuf::from(source::text(&location, "path_on_disk")?);
    if !path.is_file() {
        return Err("Profile resource must be a regular file".into());
    }
    let file = File::open(path).map_err(|error| error.to_string())?;
    let mut bytes = Vec::new();
    file.take(RESOURCE_LIMIT + 1)
        .read_to_end(&mut bytes)
        .map_err(|error| error.to_string())?;
    if bytes.len() as u64 > RESOURCE_LIMIT {
        return Err("Profile resource exceeds the native read limit".into());
    }
    Ok(bytes)
}

pub(crate) fn profile_payload(bytes: &[u8]) -> Result<Value, String> {
    let bytes = bytes.strip_prefix(b"\xef\xbb\xbf").unwrap_or(bytes);
    profile_yaml::parse_yaml(bytes)
}

pub(crate) fn registered_schema(
    package: &str,
    target: &str,
) -> Result<(Value, String, Vec<u8>), String> {
    let config = read(package, "schemas/config.json")?;
    let data = source::parse(&config)?;
    let mut matches = data["storage"]["profile"]
        .as_object()
        .ok_or("registered Profile schema catalog required")?
        .iter()
        .filter(|(_, entry)| entry["version"] == target);
    let (selector, registration) = matches
        .next()
        .ok_or("unregistered target Profile contract")?;
    if matches.next().is_some() {
        return Err("ambiguous target Profile schema registration".into());
    }
    let path = source::text(registration, "path")?;
    let expected_path = if selector == "ptsip.project-profile" {
        "storage/profile/project-profile.schema.json".to_owned()
    } else if selector == &format!("ptsip.project-profile.{target}") {
        format!("history/profile/project-profile-{target}.schema.json")
    } else {
        return Err("Profile contract is not registered at its exact version selector".into());
    };
    if path != expected_path {
        return Err("target does not resolve to a registered Profile schema path".into());
    }
    let relative = format!("schemas/{path}");
    let bytes = read(package, &relative)?;
    let canonical = std::str::from_utf8(&bytes)
        .map_err(|error| error.to_string())?
        .replace("\r\n", "\n");
    if registration["schema_sha256"] != source::hash(canonical.as_bytes()) {
        return Err("target Profile schema SHA-256 mismatch".into());
    }
    let schema = source::parse(&bytes)?;
    if schema["$id"] != registration["$id"]
        || !schema["$id"].is_string()
        || schema.pointer("/properties/ptsip/properties/version/const") != Some(&json!(target))
    {
        return Err("target Profile schema identity mismatch".into());
    }
    if read(package, "schemas/config.json")? != config {
        return Err("Profile catalog changed during target schema resolution".into());
    }
    Ok((schema, relative, bytes))
}
