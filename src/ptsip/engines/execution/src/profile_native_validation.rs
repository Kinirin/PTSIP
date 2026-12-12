//! Internal WU-14 adapter. Reuses the admitted execution.invoke path for
//! two independently bound, read-only Validation invocations.
//! No caller verdict, new approval, or Profile write registration is created.
use crate::{authority::Consumed, invocation, profile_write_transaction::NativeProfileValidation,
    source::{self, Root}, CONTRACT, MANIFEST};
use serde_json::Value;

const OPERATION: &str = "validation.profile.identity-rewrite";
const INDEX: &str = "src/ptsip/engines/index.json";

pub(crate) struct RegisteredProfileValidation {
    proposed_call: Value,
    post_call: Value,
    manifest: Value,
    contract: Value,
}

impl RegisteredProfileValidation {
    /// Both calls must already have exact registered request and artifact
    /// references and existing authority for execution.invoke. Neither
    /// invocation's permission is a Profile write grant.
    pub(crate) fn new(proposed_call: Value, post_call: Value) -> Result<Self, String> {
        if proposed_call["root"] != post_call["root"]
            || proposed_call["profile_ref"] != post_call["profile_ref"]
            || proposed_call["actor_id"] != post_call["actor_id"]
            || proposed_call["invocation_id"] == post_call["invocation_id"]
            || proposed_call["authority_ref"] == post_call["authority_ref"]
        {
            return Err("distinct exact Validation requests under the same admitted owner required".into());
        }
        let manifest = source::parse(MANIFEST.as_bytes())?;
        let contract = source::parse(CONTRACT.as_bytes())?;
        Ok(Self { proposed_call, post_call, manifest, contract })
    }

    /// Bind both independently admitted read calls to the actual write's
    /// owner and actor, without transferring write authority to Validation.
    pub(crate) fn for_write(write: &Value, proposed_call: Value, post_call: Value) -> Result<Self, String> {
        for field in ["root", "profile_ref", "actor_id"] {
            if write[field].is_null() || write[field] != proposed_call[field] || write[field] != post_call[field] {
                return Err(format!("Validation call differs from write owner binding: {field}"));
            }
        }
        Self::new(proposed_call, post_call)
    }

    fn preflight(&self, call: &Value, input: &Value) -> Result<(Value, Value), String> {
        let operations = self.contract["operations"].as_array().ok_or("Execution operations required")?;
        let definition = operations.iter().find(|op| op["operation_id"] == "execution.invoke")
            .ok_or("existing execution.invoke registration required")?;
        jsonschema::validate(&definition["typed_input"], call).map_err(|e| e.to_string())?;
        let mut root = Root::new(source::text(call, "root")?)?;
        if source::text(input, "root")? != source::text(call, "root")? {
            return Err("Validation request owner root differs".into());
        }
        let id = source::text(call, "invocation_id")?;
        let registry = root.bound(&call["registry_ref"])?;
        let owner = root.file(&call["profile_ref"])?;
        if registry["owner_id"] != owner["owner_id"] {
            return Err("Validation registry and admitted owner differ".into());
        }
        if registry["index_ref"] != INDEX {
            return Err("official engine index reference required".into());
        }
        let (selected, request, _) = source::invocation(&mut root, &call["registry_ref"], id)?;
        if selected["operation_id"] != OPERATION || request["input"] != *input {
            return Err("registered Validation request is not the exact transaction phase".into());
        }
        let (index, _) = root.read(INDEX)?;
        let entries = index["official_engine_entries"].as_array().ok_or("official engine entries required")?;
        let matches: Vec<_> = entries.iter().filter(|entry| entry["kind"] == "VALIDATION").collect();
        if index["schema_version"] != "ptsip-official-engine-index/v1" || matches.len() != 1 {
            return Err("exact official Validation registration required".into());
        }
        let entry = matches[0];
        if entry["engine_id"] != selected["engine_id"]
            || entry["version"] != selected["engine_version"]
            || entry["capability_id"] != selected["capability_id"]
            || entry["manifest_ref"] != selected["manifest_ref"]["path"]
            || entry["contract_ref"] != selected["contract_ref"]["path"]
            || entry["execution_binding_ref"] != selected["binding_ref"]["path"]
            || !entry["operations"].as_array().ok_or("registered operations required")?
                .iter().any(|op| op == OPERATION)
        {
            return Err("Validation invocation differs from the official registration".into());
        }
        let consumed = Consumed::check(&mut root, call, &self.manifest, &self.contract,
            "execution.invoke", id, &selected["request_ref"]["sha256"], &selected["artifact_ref"]["sha256"])?;
        root.finish()?;
        if !consumed.current(&root) { return Err("Validation invocation authority changed".into()); }
        Ok((selected["request_ref"]["sha256"].clone(), selected["artifact_ref"]["sha256"].clone()))
    }

    fn run(&self, call: &Value, input: &Value) -> Result<(), String> {
        let (request_hash, artifact_hash) = self.preflight(call, input)?;
        let receipt = invocation::invoke(call, &self.manifest, &self.contract)?;
        if receipt["request_sha256"] != request_hash || receipt["artifact_sha256"] != artifact_hash {
            return Err("Native Validation receipt differs from the registered request or artifact".into());
        }
        let expected = if input["phase"] == "PROPOSED" {
            &input["plan"]["source_sha256"]
        } else { &input["after_sha256"] };
        verify_receipt(&receipt, call, expected)?;
        if self.preflight(call, input)? != (request_hash, artifact_hash) {
            return Err("Native Validation binding changed during invocation".into());
        }
        Ok(())
    }
}

fn verify_receipt(receipt: &Value, call: &Value, expected: &Value) -> Result<(), String> {
    let response = &receipt["response"];
    let output = &response["output"];
    if receipt["attempt_status"] != "SUCCEEDED" || receipt["invoked"] != true
        || receipt["cause"] != "COMPLETED" || receipt["exit_code"] != 0
        || receipt["authority_consumed"] != true
        || receipt["invocation_id"] != call["invocation_id"]
        || receipt["authority_sha256"] != call["authority_ref"]["sha256"]
        || receipt["normative_permission_created"] != false
        || response["status"] != "PASS" || response["normative_authority"] != false
        || response["execution_authorized"] != false || !response["error"].is_null()
        || output["valid"] != true || output["errors"].as_array().is_none_or(|e| !e.is_empty())
        || expected.as_str().is_none_or(|s| s.len() != 64) || &output["observed_sha256"] != expected
    {
        return Err(format!("registered Native Profile Validation did not prove the expected bytes: {}", output["errors"]));
    }
    Ok(())
}

impl NativeProfileValidation for RegisteredProfileValidation {
    fn proposed(&mut self, request: &Value) -> Result<(), String> {
        if request["phase"] != "PROPOSED" { return Err("PROPOSED phase required".into()); }
        let mut post = request.clone();
        post["phase"] = Value::String("POST_WRITE".into());
        post.as_object_mut().ok_or("Profile request object required")?.remove("after_content");
        // Check the independently admitted post-call before any write.
        self.preflight(&self.post_call, &post)?;
        self.run(&self.proposed_call, request)
    }

    fn post_write(&mut self, request: &Value) -> Result<(), String> {
        if request["phase"] != "POST_WRITE" || request.get("after_content").is_some() {
            return Err("POST_WRITE must observe actual on-disk bytes".into());
        }
        self.run(&self.post_call, request)
    }

    fn restored(&mut self, request: &Value) -> Result<(), String> {
        // The original PROPOSED request independently observes the restored
        // source and its original digest. No new permission is inferred.
        if request["phase"] != "PROPOSED" { return Err("original request required".into()); }
        self.run(&self.proposed_call, request)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn invalid_native_validation_receipt_never_accepts_digest_alone() {
        let hash = "a".repeat(64);
        let call = json!({"invocation_id":"pre","authority_ref":{"sha256":hash}});
        let receipt = json!({"attempt_status":"SUCCEEDED","invoked":true,"cause":"COMPLETED",
            "exit_code":0,"authority_consumed":true,"invocation_id":"pre","authority_sha256":hash,
            "normative_permission_created":false,"response":{"status":"PASS","normative_authority":false,
                "execution_authorized":false,"error":null,
                "output":{"valid":true,"errors":[],"observed_sha256":hash}}});
        assert!(verify_receipt(&receipt,&call,&json!(hash)).is_ok());
        for (pointer, value) in [
            ("/response/output/valid",json!(false)),
            ("/response/output/errors",json!(["failure"])),
            ("/response/output/observed_sha256",json!("b".repeat(64))),
            ("/response/execution_authorized",json!(true)),
            ("/attempt_status",json!("FAILED")),
            ("/authority_consumed",json!(false)),
            ("/invocation_id",json!("other")),
        ] {
            let mut bad = receipt.clone();
            *bad.pointer_mut(pointer).unwrap() = value;
            assert!(verify_receipt(&bad,&call,&json!(hash)).is_err(), "{pointer}");
        }
    }

    #[test]
    fn rejects_missing_or_reused_validation_registration() {
        assert!(RegisteredProfileValidation::new(json!({}),json!({})).is_err());
        let a = json!({"root":".","profile_ref":{},"actor_id":"actor","invocation_id":"pre","authority_ref":{"id":"pre"}});
        let mut b = a.clone();
        b["invocation_id"] = json!("post");
        assert!(RegisteredProfileValidation::new(a.clone(),b.clone()).is_err());
        b["authority_ref"] = json!({"id":"post"});
        let mut adapter = RegisteredProfileValidation::new(a,b).unwrap();
        assert!(adapter.proposed(&json!({"phase":"PROPOSED","root":"."})).is_err());
        assert!(adapter.post_write(&json!({"phase":"POST_WRITE","after_content":"caller"})).is_err());
    }
    #[test]
    fn validation_calls_cannot_be_rebound_to_another_write_owner_or_actor() {
        let write = json!({"root":"root","profile_ref":{"path":"owner.json","sha256":"a".repeat(64)},"actor_id":"actor"});
        let mut pre = write.clone();
        pre["invocation_id"] = json!("pre");
        pre["authority_ref"] = json!({"id":"pre"});
        let mut post = write.clone();
        post["invocation_id"] = json!("post");
        post["authority_ref"] = json!({"id":"post"});
        assert!(RegisteredProfileValidation::for_write(&write,pre.clone(),post.clone()).is_ok());
        for (field, value) in [("actor_id",json!("other")),("root",json!("elsewhere")),
            ("profile_ref",json!({"path":"different.json","sha256":"b".repeat(64)}))] {
            let mut changed = post.clone();
            changed[field] = value;
            assert!(RegisteredProfileValidation::for_write(&write,pre.clone(),changed).is_err(),"{field}");
        }
    }

    // Actual registered Validation binary, not a fake process or a supplied
    // success verdict. Direct fixture writes only establish read observations;
    // this test does not assert that the Profile mutation provider exists.
    #[test]
    fn actual_registered_validation_observes_proposed_post_and_restored_bytes() {
        use std::{fs, path::{Path, PathBuf}, process::Command, time::{SystemTime, UNIX_EPOCH}};
        struct Fixture(PathBuf);
        impl Drop for Fixture {
            fn drop(&mut self) { let _ = fs::remove_dir_all(&self.0); }
        }
        fn write(root: &Path, path: &str, bytes: &[u8]) -> Value {
            let destination = root.join(path);
            fs::create_dir_all(destination.parent().unwrap()).unwrap();
            fs::write(destination, bytes).unwrap();
            json!({"path":path,"sha256":source::hash(bytes)})
        }
        fn record(root: &Path, path: &str, value: &Value) -> Value {
            let mut reference = write(root,path,&serde_json::to_vec(value).unwrap());
            reference["id"] = value["id"].clone();
            reference["version"] = value["version"].clone();
            reference
        }
        fn now() -> u64 {
            SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_millis() as u64
        }
        let repository = Path::new(env!("CARGO_MANIFEST_DIR")).ancestors().nth(4).unwrap();
        let temporary = std::env::temp_dir().join(format!("ptsip-native-profile-validation-{}-{}",
            std::process::id(),SystemTime::now().duration_since(UNIX_EPOCH).unwrap().as_nanos()));
        fs::create_dir(&temporary).unwrap();
        let fixture = Fixture(temporary);
        let root = fs::canonicalize(&fixture.0).unwrap();
        let cargo = std::env::var_os("CARGO").unwrap_or_else(|| "cargo".into());
        // Experiment only: use the current job's fresh target for both native builds.
        // The default remains an isolated fixture-local target.
        let target = match std::env::var_os("PTSIP_BENCH_EXECUTION_TARGET") {
            Some(dir) => {
                assert_eq!(std::env::var_os("CARGO_TARGET_DIR").as_ref(), Some(&dir));
                let path = PathBuf::from(dir);
                assert!(path.is_absolute(), "benchmark target must be absolute");
                path
            }
            None => root.join("validator-target"),
        };
        let started = std::time::Instant::now();
        let result = Command::new(cargo).arg("build").arg("--locked").arg("--manifest-path")
            .arg(repository.join("src/ptsip/engines/validation/Cargo.toml"))
            .arg("--target-dir").arg(&target).output().unwrap();
        assert!(result.status.success(), "actual Validation build failed: {}",String::from_utf8_lossy(&result.stderr));
        eprintln!("PTSIP_BENCH nested_validation_build_ms={}", started.elapsed().as_millis());
        let binary_name = format!("ptsip-engine-validation{}",std::env::consts::EXE_SUFFIX);
        let artifact_path = format!("artifacts/{binary_name}");
        fs::create_dir_all(root.join("artifacts")).unwrap();
        fs::copy(target.join("debug").join(&binary_name),root.join(&artifact_path)).unwrap();
        let artifact = json!({"path":artifact_path,"sha256":source::hash(&fs::read(root.join(&artifact_path)).unwrap())});
        let copy = |path: &str| -> (Value,Value) {
            let bytes = fs::read(repository.join(path)).unwrap();
            (source::parse(&bytes).unwrap(),write(&root,path,&bytes))
        };
        let (index,_) = copy(INDEX);
        let entry = index["official_engine_entries"].as_array().unwrap().iter()
            .find(|e| e["kind"] == "VALIDATION").unwrap();
        let (vm,mut vmref) = copy(entry["manifest_ref"].as_str().unwrap());
        vmref["id"] = vm["engine_id"].clone();
        vmref["version"] = vm["implementation_version"].clone();
        let (vc,mut vcref) = copy(entry["contract_ref"].as_str().unwrap());
        vcref["id"] = vc["contract_id"].clone();
        vcref["version"] = vc["version"].clone();
        let (bindings,bindingref) = copy(entry["execution_binding_ref"].as_str().unwrap());
        for b in bindings["bindings"].as_array().unwrap() {
            copy(b["transport_ref"]["path"].as_str().unwrap());
        }
        for extension in vm["extensions"].as_array().unwrap() {
            copy(extension["path"].as_str().unwrap());
        }

        let original = json!({"ptsip":{"version":"pp.1.02","revision":"Rev.0001","profile_role":"PROJECT",
            "specification":{"source":"https://github.com/Kinirin/PTSIP","revision":"1".repeat(40)}},
            "responsibility_map":{"mode":"explicit"},
            "components":[{"id":"example","classification":"PRODUCT","include":["src/example/**"],
                "purpose":"An independent historical contract declaration"}],
            "policies":{"product_to_nonproduct_runtime_dependency":"deny","nonproduct_in_product_package":"deny",
                "independent_build_resolution":"required"}});
        let mut updated = original.clone();
        updated["ptsip"]["version"] = json!("pp.2.00");
        let before = serde_json::to_string_pretty(&original).unwrap();
        let after = serde_json::to_string_pretty(&updated).unwrap();
        write(&root,"ptsip.yaml",before.as_bytes());
        let proposed = json!({"root":root,"package_root":repository.join("src/ptsip"),
            "phase":"PROPOSED","before_content":before,"after_content":after,"after_sha256":source::hash(after.as_bytes()),
            "plan":{"kind":"PP_IDENTITY_ONLY_REWRITE","source_path":"ptsip.yaml",
                "source_sha256":source::hash(before.as_bytes()),"source_declared_version":"pp.1.02",
                "target_contract":"pp.2.00","specification_family":"pp.1.02","specification_revision":"1".repeat(40),
                "repository_snapshot":{"captured_at":"2026-12-11T00:00:00Z","is_git":false,"head":null,
                    "status_fingerprint":source::hash(b""),"tracked_content_fingerprint":source::hash(before.as_bytes()),
                    "tracked_files":1,"observation_errors":[]}}});
        let mut post = proposed.clone();
        post["phase"] = json!("POST_WRITE");
        post.as_object_mut().unwrap().remove("after_content");
        let em = source::parse(MANIFEST.as_bytes()).unwrap();
        let ec = source::parse(CONTRACT.as_bytes()).unwrap();
        let owner = json!({"schema_version":"ptsip-engine-owner-admission/v1",
            "repository_id":"isolated-native-verification","owner_id":"fixture-project-owner",
            "admission_source":"EXPLICIT_CALLER_PROJECT_AUTHORITY","authority_policy_refs":["SFP-GOV-0001","SFP-CTRL-0001"],
            "runtime_enabled":true,"actors":["fixture-operator"],"operation_subjects":[
                {"engine_id":em["engine_id"],"capability_id":ec["contract_id"],"contract_version":ec["version"],
                 "operation_id":"execution.invoke"}]});
        let profile_ref = write(&root,"owner.json",&serde_json::to_vec(&owner).unwrap());
        let mut invocations = Vec::new();
        let mut calls = Vec::new();
        for (id,input) in [("pre",&proposed),("post",&post)] {
            let stored = json!({"id":format!("{id}-request"),"version":"1.0.0","request":{
                "engine_id":vm["engine_id"],"engine_version":vm["implementation_version"],
                "contract_id":vc["contract_id"],"contract_version":vc["version"],"operation_id":OPERATION,"input":input}});
            let request_ref = record(&root,&format!("{id}-request.json"),&stored);
            invocations.push(json!({"id":id,"version":"1.0.0","engine_id":vm["engine_id"],
                "engine_version":vm["implementation_version"],"capability_id":vc["contract_id"],"contract_version":vc["version"],
                "operation_id":OPERATION,"manifest_ref":vmref,"contract_ref":vcref,"binding_ref":bindingref,
                "artifact_ref":artifact,"request_ref":request_ref}));
            let authority = json!({"schema_version":"ptsip-engine-authority-consumption/v1",
                "id":format!("{id}-approval"),"version":"1.0.0","repository_id":owner["repository_id"],
                "owner_id":owner["owner_id"],"approval_source":"USER_EXPLICIT","status":"APPROVED",
                "profile_ref":profile_ref,"actor_id":"fixture-operator","engine_id":em["engine_id"],
                "capability_id":ec["contract_id"],"contract_version":ec["version"],"operation_id":"execution.invoke",
                "invocation_id":id,"request_sha256":request_ref["sha256"],"artifact_sha256":artifact["sha256"],
                "not_before_unix_ms":now()-1000,"expires_unix_ms":now()+600_000,
                "required_remote_sources":[],"grant_is_engine_issued":false});
            calls.push(json!({"root":root,"invocation_id":id,"profile_ref":profile_ref,
                "authority_ref":record(&root,&format!("{id}-approval.json"),&authority),
                "actor_id":"fixture-operator","attempt_id":format!("{id}-attempt"),"budget_ms":60000}));
        }
        let registry = record(&root,"invocations.json",&json!({"schema_version":"ptsip-native-invocation-registry/v1",
            "id":"fixture-registry","version":"1.0.0","owner_id":owner["owner_id"],"index_ref":INDEX,"invocations":invocations}));
        for call in &mut calls { call["registry_ref"] = registry.clone(); }
        let mut adapter = RegisteredProfileValidation::new(calls[0].clone(),calls[1].clone()).unwrap();
        adapter.proposed(&proposed).expect("registered actual pre-validation");
        assert_eq!(fs::read(root.join("ptsip.yaml")).unwrap(),before.as_bytes());
        assert!(adapter.post_write(&post).is_err(),"before bytes cannot prove post-write");
        // Observation fixture only: no claim of authorized transaction write.
        write(&root,"ptsip.yaml",after.as_bytes());
        adapter.post_write(&post).expect("registered actual post-validation");
        assert!(adapter.restored(&proposed).is_err(),"candidate bytes are not restored bytes");
        write(&root,"ptsip.yaml",before.as_bytes());
        adapter.restored(&proposed).expect("registered actual restoration observation");
        let mut altered = proposed.clone();
        altered["after_content"] = json!("caller altered request");
        assert!(adapter.proposed(&altered).is_err());
        // A freshly hashed registry for a different owner is still not the
        // caller's admitted registry, even with unchanged request/artifact.
        let mut different_registry = source::parse(&fs::read(root.join("invocations.json")).unwrap()).unwrap();
        different_registry["owner_id"] = json!("different-owner");
        let different_ref = record(&root,"different-registry.json",&different_registry);
        let mut different_calls = calls.clone();
        for call in &mut different_calls { call["registry_ref"] = different_ref.clone(); }
        let mut different = RegisteredProfileValidation::new(different_calls[0].clone(),different_calls[1].clone()).unwrap();
        assert!(different.proposed(&proposed).unwrap_err().contains("registry and admitted owner differ"));
        let original_index = fs::read(root.join(INDEX)).unwrap();
        let mut missing_operation = source::parse(&original_index).unwrap();
        let validation = missing_operation["official_engine_entries"].as_array_mut().unwrap().iter_mut()
            .find(|e| e["kind"] == "VALIDATION").unwrap();
        validation["operations"].as_array_mut().unwrap().retain(|op| op != OPERATION);
        write(&root,INDEX,&serde_json::to_vec(&missing_operation).unwrap());
        assert!(adapter.proposed(&proposed).unwrap_err().contains("differs from the official registration"));
        write(&root,INDEX,&original_index);
        // Same authority reference with changed bytes must be rejected.
        fs::write(root.join("post-approval.json"),b"{}").unwrap();
        assert!(adapter.proposed(&proposed).is_err());
    }

}
