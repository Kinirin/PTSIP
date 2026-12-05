use crate::source::{hash, parse, text};
use serde_json::Value;
use std::collections::{BTreeMap, BTreeSet};

const TEMPLATE_CATALOG: &[u8] = include_bytes!("historical-profile-templates.json");

fn strings(data: &[Value]) -> impl Iterator<Item = &str> {
    data.iter().filter_map(Value::as_str)
}

fn indexed(values: &[Value]) -> Result<BTreeMap<&str, &Value>, String> {
    let mut index = BTreeMap::new();
    for row in values {
        let id = text(row, "id")?;
        if index.insert(id, row).is_some() {
            return Err(format!("Duplicate declaration ID {id:?}"));
        }
    }
    Ok(index)
}

pub(crate) fn merge_template_rows<'a>(
    base: &'a [Value],
    replacements: &'a [Value],
    removals: &[Value],
) -> Result<Vec<(&'a Value, &'static str)>, String> {
    let base_ids = indexed(base)?;
    let overrides = indexed(replacements)?;
    let mut removed = BTreeSet::new();
    for id in strings(removals) {
        if !removed.insert(id) || !base_ids.contains_key(id) || overrides.contains_key(id) {
            return Err(format!("Hybrid removal must be unique, name a template declaration, and have no matching override: {id:?}"));
        }
    }
    let mut result = Vec::new();
    for row in base {
        let id = text(row, "id")?;
        if !removed.contains(id) {
            result.push(match overrides.get(id) {
                Some(replacement) => (*replacement, "PROJECT_OVERRIDE"),
                None => (row, "TEMPLATE_EFFECTIVE"),
            });
        }
    }
    for replacement in replacements {
        if !base_ids.contains_key(text(replacement, "id")?) {
            result.push((replacement, "PROJECT_OVERRIDE"));
        }
    }
    Ok(result)
}

pub(crate) fn resolve_historical_template(
    template_id: &Value,
    template_revision: &Value,
) -> Result<Value, String> {
    let catalog = parse(TEMPLATE_CATALOG)?;
    let selected = catalog
        .as_array()
        .ok_or("Embedded template catalog must be an array")?;
    let mut identities = BTreeSet::new();
    let mut template = None;
    for row in selected {
        let id = text(row, "id")?;
        let revision = text(row, "revision")?;
        let bytes = serde_json::to_vec(&row["map"]).map_err(|e| e.to_string())?;
        if !identities.insert((id, revision)) || revision != format!("sha256:{}", hash(&bytes)) {
            return Err(format!(
                "Embedded template revision is invalid: {id}@{revision}"
            ));
        }
        if *template_id == id && *template_revision == revision {
            template = Some(row["map"].clone());
        }
    }
    template
        .ok_or_else(|| format!("No admitted template matches {template_id}@{template_revision}"))
}
