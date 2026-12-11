//! WU-14 candidate transaction orchestration. Not registered or externally
//! callable. A real conditional file-replacement provider and a registered
//! Native Validation invocation are required before activation.
use crate::{authority::Consumed, source::{self, Root}};
use serde_json::Value;
use std::path::{Path, PathBuf};

const OPERATION: &str = "execution.profile.identity-rewrite";

/// Implementations must make the comparison and replacement one operation
/// under the admitted owner concurrency boundary. None means no mutation.
/// An error is an unknown effect, not proof of absence. A separate read
/// followed by an unconditional rename/write is not a conforming provider.
/// A byte digest alone is not a mutation receipt: another writer can replace
/// the file with identical bytes. Receipt identity is local to the provider
/// and must be checked under the same admitted concurrency boundary.
pub(crate) trait ConditionalProfileFile {
    type WriteReceipt;

    // Read must reject aliases/non-regular files and enforce the Profile byte limit.
    fn read(&mut self, path: &Path) -> Result<Vec<u8>, String>;
    // Enforce current authority at the mutation boundary, and return an
    // opaque receipt for this particular successful replacement.
    fn replace_if_equal(&mut self, path: &Path, expected: &[u8], replacement: &[u8], current: &dyn Fn() -> bool)
        -> Result<Option<Self::WriteReceipt>, String>;
    // Under the admitted concurrency boundary, return the actual observed
    // bytes only if both their value and the mutation receipt match. None
    // means ownership or bytes were not established. The returned snapshot
    // remains evidence of that observation, not a claim about later writes.
    fn observes_owned(&mut self, path: &Path, receipt: &Self::WriteReceipt, expected: &[u8])
        -> Result<Option<Vec<u8>>, String>;
    // Compare the write receipt, expected bytes and recovery authority under
    // the mutation boundary. Never emulate this by calling replace_if_equal
    // after an independent observes_owned check. Return a new restoration receipt.
    fn restore_if_owned(&mut self, path: &Path, receipt: &Self::WriteReceipt, expected: &[u8],
        original: &[u8], current: &dyn Fn() -> bool) -> Result<Option<Self::WriteReceipt>, String>;
}

/// Validation must be a real registered Native call, not a caller-supplied
/// verdict. It must independently inspect the actual file and exact bytes.
pub(crate) trait NativeProfileValidation {
    fn proposed(&mut self, request: &Value) -> Result<(), String>;
    fn post_write(&mut self, request: &Value) -> Result<(), String>;
    fn restored(&mut self, request: &Value) -> Result<(), String>;
}

#[derive(Debug, PartialEq, Eq)]
pub(crate) enum Outcome {
    Applied,
    DeniedBeforeWrite,
    RolledBack,
    RecoveryRequired,
}

#[derive(Debug, PartialEq, Eq)]
pub(crate) struct TransactionResult {
    pub outcome: Outcome,
    pub reason: String,
    pub before_sha256: String,
    pub candidate_sha256: String,
    // Applied/RolledBack: digest of the final owned observation that proved
    // the outcome. Other outcomes: optional diagnostic observation only.
    pub observed_sha256: Option<String>,
}

struct Prepared {
    root: Root,
    consumed: Consumed,
    path: PathBuf,
    request: Value,
    before: Vec<u8>,
    after: Vec<u8>,
}

impl Prepared {
    fn resolve(input: &Value, evidence: &Value, manifest: &Value, contract: &Value) -> Result<Self, String> {
        let mut root = Root::new(source::text(input, "root")?)?;
        let id = source::text(input, "invocation_id")?;
        let registry = root.bound(&input["registry_ref"])?;
        let (invocation, request, artifact) = source::invocation(&mut root, &input["registry_ref"], id)?;
        // Generic invocation permission must never become Profile write permission.
        if invocation["operation_id"] != OPERATION
            || invocation["engine_id"] != manifest["engine_id"]
            || invocation["engine_version"] != manifest["implementation_version"]
            || invocation["capability_id"] != contract["contract_id"]
            || invocation["contract_version"] != contract["version"]
        { return Err("exact registered Profile write operation required".into()); }
        let current = std::fs::canonicalize(std::env::current_exe().map_err(|e| e.to_string())?)
            .map_err(|e| e.to_string())?;
        if artifact != current { return Err("Profile write artifact is not the executing native binary".into()); }
        let binding = &evidence["binding"];
        if evidence["evidence_producer"] != "PROJECTION"
            || evidence["execution_authorized"] != false || evidence["new_permission_granted"] != false
            || evidence["profile_validation"]["valid"] != true
            || binding["execution_authorized"] != false
        { return Err("non-authorizing Projection evidence required".into()); }
        for field in ["registry_ref", "invocation_id", "actor_id", "profile_ref", "authority_ref"] {
            if binding[field].is_null() || binding[field] != input[field] {
                return Err(format!("evidence/input mismatch: {field}"));
            }
        }
        for field in ["manifest_ref", "contract_ref", "binding_ref", "request_ref", "artifact_ref", "operation_id"] {
            if binding[field].is_null() || binding[field] != invocation[field] {
                return Err(format!("evidence/invocation mismatch: {field}"));
            }
        }
        if registry["index_ref"] != "src/ptsip/engines/index.json"
            || binding["index_ref"]["path"] != registry["index_ref"] {
            return Err("official index binding required".into());
        }
        let index = root.file(&binding["index_ref"])?;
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
        let owner = root.file(&input["profile_ref"])?;
        if registry["owner_id"] != owner["owner_id"]
            || binding["repository_id"] != owner["repository_id"]
            || binding["owner_id"] != owner["owner_id"]
            || binding["authority_owner_id"] != owner["owner_id"] {
            return Err("Projection evidence and current admitted owner differ".into());
        }
        if binding["manifest_ref"]["path"] != "src/ptsip/engines/execution/manifest.json"
            || binding["contract_ref"]["path"] != "src/ptsip/engines/execution/contract.json"
            || root.bound(&invocation["manifest_ref"])? != *manifest
            || root.bound(&invocation["contract_ref"])? != *contract {
            return Err("registered and executing Profile write contracts differ".into());
        }
        let consumed = Consumed::check(&mut root,input,manifest,contract,OPERATION,id,
            &invocation["request_ref"]["sha256"],&invocation["artifact_ref"]["sha256"])?;
        let payload = request["input"].clone();
        if payload["phase"] != "PROPOSED" || payload["plan"]["kind"] != "PP_IDENTITY_ONLY_REWRITE"
            || payload["plan"]["source_declared_version"] != "pp.1.02"
            || payload["plan"]["target_contract"] != "pp.2.00"
            || std::fs::canonicalize(source::text(&payload,"root")?).map_err(|e| e.to_string())? != root.directory()
        { return Err("unsupported or cross-owner Profile write request".into()); }
        let relative = source::text(&payload["plan"],"source_path")?;
        let path = root.path(relative)?;
        for reference in [&input["authority_ref"], &input["profile_ref"], &input["registry_ref"],
                          &invocation["manifest_ref"], &invocation["contract_ref"],
                          &invocation["binding_ref"], &invocation["request_ref"], &invocation["artifact_ref"], &binding["index_ref"]] {
            if root.path(source::text(reference,"path")?)? == path {
                return Err("Profile cannot overwrite an invocation or authority source".into());
            }
        }
        let before = source::text(&payload,"before_content")?.as_bytes().to_vec();
        let after = source::text(&payload,"after_content")?.as_bytes().to_vec();
        if before == after || before.len() > 2_097_152 || after.len() > 2_097_152
            || payload["plan"]["source_sha256"] != source::hash(&before)
            || payload["after_sha256"] != source::hash(&after)
            || evidence["profile_validation"]["errors"].as_array().is_none_or(|e| !e.is_empty())
            || evidence["profile_validation"]["observed_sha256"] != source::hash(&before)
        { return Err("exact Profile byte evidence required".into()); }
        root.finish()?;
        if !consumed.current(&root) { return Err("approval changed before Profile write".into()); }
        Ok(Self {root,consumed,path,request:payload,before,after})
    }
}

/// This candidate calls the existing final authority check; the transaction
/// rechecks current source closure and authority at every write boundary.
pub(crate) fn execute(input: &Value, evidence: &Value, manifest: &Value, contract: &Value,
    file: &mut impl ConditionalProfileFile, validation: &mut impl NativeProfileValidation)
    -> Result<TransactionResult, String>
{
    let p = Prepared::resolve(input,evidence,manifest,contract)?;
    Ok(transaction(file,validation,&p.path,&p.request,&p.before,&p.after,
        || p.root.finish().is_ok() && p.consumed.current(&p.root),
        // No admitted recovery binding is wired yet. A current write grant
        // alone does not prove the owner approved the inverse mutation.
        || false))
}

/// Future registered write entrypoint's internal handoff. This selects the
/// real existing Native Validation adapter, not an injected success verdict.
/// The filesystem provider and write/rollback admission remain prerequisites.
pub(crate) fn execute_registered_validation(
    input: &Value, evidence: &Value, manifest: &Value, contract: &Value,
    file: &mut impl ConditionalProfileFile, proposed_call: Value, post_call: Value,
) -> Result<TransactionResult, String> {
    let mut validation = crate::profile_native_validation::RegisteredProfileValidation::for_write(input, proposed_call, post_call)?;
    execute(input, evidence, manifest, contract, file, &mut validation)
}

// Hash the actual snapshot returned by the ownership observation, never
// the requested bytes alone and never a separate later filesystem read.
fn owned_observed_digest<F: ConditionalProfileFile>(file: &mut F, path: &Path,
    receipt: &F::WriteReceipt, expected: &[u8]) -> Option<String>
{
    let bytes = file.observes_owned(path,receipt,expected).ok().flatten()?;
    if bytes.as_slice() != expected { return None; }
    Some(source::hash(&bytes))
}

fn transaction<F: ConditionalProfileFile>(file: &mut F, validation: &mut impl NativeProfileValidation,
    path: &Path, request: &Value, before: &[u8], after: &[u8], current: impl Fn() -> bool,
    recovery_admitted: impl Fn() -> bool)
    -> TransactionResult
{
    let mut result = TransactionResult {outcome:Outcome::DeniedBeforeWrite,reason:String::new(),
        before_sha256:source::hash(before),candidate_sha256:source::hash(after),observed_sha256:None};
    let observed = |file: &mut F| file.read(path).ok().map(|v| source::hash(&v));
    if !current() || file.read(path).ok().as_deref() != Some(before) {
        result.reason = "stale authority or original bytes".into();
        result.observed_sha256 = observed(file);
        return result;
    }
    // Do not start a reversible write when its required recovery admission
    // has not been established. This is a candidate activation prerequisite,
    // not a new owner grant or a change to other execution operations.
    if !recovery_admitted() {
        result.reason = "current rollback authority unavailable before write".into();
        result.observed_sha256 = observed(file);
        return result;
    }
    if let Err(error) = validation.proposed(request) {
        result.reason = error;
        result.observed_sha256 = observed(file);
        return result;
    }
    if !current() {
        result.reason = "authority changed after pre-validation".into();
        return result;
    }
    if !recovery_admitted() {
        result.reason = "current rollback authority unavailable after pre-validation".into();
        result.observed_sha256 = observed(file);
        return result;
    }
    let forward_current = || current() && recovery_admitted();
    let written = match file.replace_if_equal(path,before,after,&forward_current) {
        Ok(None) => {
            result.reason = "concurrent source change".into();
            result.observed_sha256 = observed(file);
            return result;
        }
        Err(error) => {
            result.outcome = Outcome::RecoveryRequired;
            result.reason = format!("write effect unknown: {error}");
            result.observed_sha256 = observed(file);
            return result;
        }
        Ok(Some(receipt)) => receipt,
    };
    let mut post = request.clone();
    post["phase"] = Value::String("POST_WRITE".into());
    if let Some(fields) = post.as_object_mut() { fields.remove("after_content"); }
    let verified = validation.post_write(&post);
    if verified.is_ok() && current() {
        if let Some(digest) = owned_observed_digest(file,path,&written,after) {
            result.outcome = Outcome::Applied;
            result.observed_sha256 = Some(digest);
            return result;
        }
    }
    result.outcome = Outcome::RecoveryRequired;
    result.reason = verified.err().unwrap_or_else(|| "post-write bytes or authority changed".into());
    // Do not restore over bytes that do not belong to this attempt. A
    // revoked/expired authority is not an independent rollback grant.
    let recovery_current = || current() && recovery_admitted();
    if recovery_current() {
        match file.restore_if_owned(path,&written,after,before,&recovery_current) {
            Ok(Some(restored)) => {
                if owned_observed_digest(file,path,&restored,before).is_some()
                    && validation.restored(request).is_ok()
                    && recovery_current() {
                    if let Some(digest) = owned_observed_digest(file,path,&restored,before) {
                        result.outcome = Outcome::RolledBack;
                        result.observed_sha256 = Some(digest);
                        // Do not replace proven restoration evidence with a
                        // later unowned diagnostic read.
                        return result;
                    }
                }
                result.reason.push_str("; restoration could not be verified");
            }
            Ok(None) => result.reason.push_str("; concurrent change preserved or write ownership unproven"),
            Err(error) => result.reason.push_str(&format!("; rollback effect unknown: {error}")),
        }
    } else {
        result.reason.push_str("; current rollback authority unavailable");
    }
    result.observed_sha256 = observed(file);
    result
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;
    // Unit tests for orchestration only. Not actual filesystem or installed
    // Native acceptance evidence.
    // Generation here models a provider-issued ownership receipt only.
    // It does not claim an OS filesystem supports this atomic boundary.
    struct File { bytes: Vec<u8>, conflict: bool, same_bytes_conflict: bool, calls: usize, generation: u64 }
    impl ConditionalProfileFile for File {
        type WriteReceipt = u64;
        fn read(&mut self, _: &Path) -> Result<Vec<u8>,String> { Ok(self.bytes.clone()) }
        fn replace_if_equal(&mut self, _: &Path, expected: &[u8], replacement: &[u8], current: &dyn Fn() -> bool) -> Result<Option<u64>,String> {
            self.calls += 1;
            if !current() || self.bytes != expected { return Ok(None); }
            self.bytes = replacement.to_vec();
            self.generation += 1;
            Ok(Some(self.generation))
        }
        fn observes_owned(&mut self, _: &Path, receipt: &u64, expected: &[u8]) -> Result<Option<Vec<u8>>,String> {
            Ok((self.generation == *receipt && self.bytes == expected).then(|| self.bytes.clone()))
        }
        fn restore_if_owned(&mut self, _: &Path, receipt: &u64, expected: &[u8], original: &[u8], current: &dyn Fn() -> bool) -> Result<Option<u64>,String> {
            self.calls += 1;
            if self.conflict {
                self.bytes = b"other actor".to_vec();
                self.generation += 1;
            }
            if self.same_bytes_conflict {
                // A different writer replaced the file with identical bytes.
                self.generation += 1;
            }
            if !current() || self.generation != *receipt || self.bytes != expected { return Ok(None); }
            self.bytes = original.to_vec();
            self.generation += 1;
            Ok(Some(self.generation))
        }
    }
    struct Validator { fail: bool, reject_proposed: bool, reject_restored: bool }
    impl NativeProfileValidation for Validator {
        fn proposed(&mut self, request: &Value) -> Result<(),String> {
            assert_eq!(request["phase"],"PROPOSED");
            if self.reject_proposed { Err("pre-validation rejected".into()) } else { Ok(()) }
        }
        fn post_write(&mut self, request: &Value) -> Result<(),String> {
            assert_eq!(request["phase"],"POST_WRITE");
            assert!(request.get("after_content").is_none());
            if self.fail { Err("post-validation rejected".into()) } else { Ok(()) }
        }
        fn restored(&mut self, request: &Value) -> Result<(), String> {
            assert_eq!(request["phase"],"PROPOSED");
            if self.reject_restored { Err("restoration validation rejected".into()) } else { Ok(()) }
        }
    }
    #[test]
    fn transaction_denies_stale_input_and_preserves_concurrent_change() {
        let request = json!({"phase":"PROPOSED","after_content":"after"});
        for (initial,fail,conflict,want,bytes,calls) in [
            ("before",false,false,Outcome::Applied,"after",1),
            ("before",true,false,Outcome::RolledBack,"before",2),
            ("before",true,true,Outcome::RecoveryRequired,"other actor",2),
            ("other actor",false,false,Outcome::DeniedBeforeWrite,"other actor",0),
        ] {
            let mut file = File{bytes:initial.as_bytes().to_vec(),conflict,same_bytes_conflict:false,calls:0,generation:0};
            let mut validator = Validator{fail,reject_proposed:false,reject_restored:false};
            let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),&request,
                b"before",b"after",|| true,|| true);
            assert_eq!(result.outcome,want);
            assert_eq!(file.bytes,bytes.as_bytes());
            assert_eq!(file.calls,calls);
        }
    }
    #[test]
    fn rejected_prevalidation_and_revocation_never_report_success() {
        use std::cell::Cell;
        let request = json!({"phase":"PROPOSED","after_content":"after"});
        let mut file = File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:false,calls:0,generation:0};
        let mut validator = Validator{fail:false,reject_proposed:true,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),&request,
            b"before",b"after",|| true,|| true);
        assert_eq!(result.outcome,Outcome::DeniedBeforeWrite);
        assert_eq!(file.calls,0);
        assert_eq!(file.bytes.as_slice(),b"before");

        let checks = Cell::new(0);
        let mut validator = Validator{fail:true,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),&request,
            b"before",b"after",|| {
                checks.set(checks.get()+1);
                checks.get() <= 3
            },|| true);
        // Revocation after the replacement prevents unapproved recovery.
        assert_eq!(result.outcome,Outcome::RecoveryRequired);
        assert_eq!(file.calls,1);
        assert_eq!(file.bytes.as_slice(),b"after");
        assert!(result.reason.contains("current rollback authority unavailable"));
    }

    #[test]
    fn ambiguous_write_error_is_not_treated_as_no_effect() {
        struct Unknown;
        impl ConditionalProfileFile for Unknown {
            type WriteReceipt = ();
            fn read(&mut self, _: &Path) -> Result<Vec<u8>,String> { Ok(b"before".to_vec()) }
            fn replace_if_equal(&mut self, _: &Path, _: &[u8], _: &[u8], _: &dyn Fn() -> bool) -> Result<Option<()>,String> {
                Err("provider lost result".into())
            }
            fn observes_owned(&mut self, _: &Path, _: &(), _: &[u8]) -> Result<Option<Vec<u8>>,String> {
                panic!("unknown effect must not be assumed to be owned")
            }
            fn restore_if_owned(&mut self, _: &Path, _: &(), _: &[u8], _: &[u8], _: &dyn Fn() -> bool) -> Result<Option<()>,String> {
                panic!("unknown effect must not trigger blind restoration")
            }
        }
        let mut file = Unknown;
        let mut validator = Validator{fail:false,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| true);
        assert_eq!(result.outcome,Outcome::RecoveryRequired);
        assert!(result.reason.contains("write effect unknown"));
    }

    #[test]
    fn restored_bytes_without_native_restoration_verdict_are_not_success() {
        let mut file = File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:false,calls:0,generation:0};
        let mut validator = Validator{fail:true,reject_proposed:false,reject_restored:true};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| true);
        assert_eq!(file.bytes.as_slice(),b"before");
        assert_eq!(result.outcome,Outcome::RecoveryRequired);
        assert!(result.reason.contains("restoration could not be verified"));
    }

    #[test]
    fn current_write_authority_alone_does_not_admit_rollback() {
        let mut file = File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:false,calls:0,generation:0};
        let mut validator = Validator{fail:true,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| false);
        assert_eq!(result.outcome,Outcome::DeniedBeforeWrite);
        assert_eq!(file.calls,0);
        assert_eq!(file.bytes.as_slice(),b"before");
        assert!(result.reason.contains("current rollback authority unavailable"));
    }

    #[test]
    fn identical_bytes_from_another_writer_are_not_owned_for_rollback() {
        let mut file = File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:true,calls:0,generation:0};
        let mut validator = Validator{fail:true,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| true);
        assert_eq!(result.outcome,Outcome::RecoveryRequired);
        assert_eq!(file.calls,2);
        assert_eq!(file.bytes.as_slice(),b"after");
        assert_eq!(file.generation,2);
        assert_eq!(result.observed_sha256,Some(source::hash(b"after")));
        assert!(result.reason.contains("write ownership unproven"));
    }

    #[test]
    fn recovery_admission_lost_after_write_does_not_restore() {
        use std::cell::Cell;
        let checks = Cell::new(0);
        let mut file = File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:false,calls:0,generation:0};
        let mut validator = Validator{fail:true,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| {
                checks.set(checks.get()+1);
                checks.get() <= 3
            });
        assert_eq!(result.outcome,Outcome::RecoveryRequired);
        assert_eq!(file.calls,1);
        assert_eq!(file.bytes.as_slice(),b"after");
        assert!(result.reason.contains("current rollback authority unavailable"));
    }


    // Deterministic interleaving from independent review: an external writer
    // changes the file immediately AFTER the final owned observation, before
    // any subsequent ordinary read. No real filesystem CAS is simulated.
    struct AfterObservation {
        inner: File,
        observe_count: usize,
        change_after: usize,
        changed: bool,
        corrupt_snapshot: bool,
    }
    impl ConditionalProfileFile for AfterObservation {
        type WriteReceipt = u64;
        fn read(&mut self, path: &Path) -> Result<Vec<u8>,String> { self.inner.read(path) }
        fn replace_if_equal(&mut self, path: &Path, expected: &[u8], replacement: &[u8], current: &dyn Fn() -> bool) -> Result<Option<u64>,String> {
            self.inner.replace_if_equal(path,expected,replacement,current)
        }
        fn observes_owned(&mut self, path: &Path, receipt: &u64, expected: &[u8]) -> Result<Option<Vec<u8>>,String> {
            let observed = self.inner.observes_owned(path,receipt,expected)?;
            if observed.is_some() {
                self.observe_count += 1;
                if self.observe_count == self.change_after {
                    self.inner.bytes = b"later external writer".to_vec();
                    self.inner.generation += 1;
                    self.changed = true;
                }
            }
            if self.corrupt_snapshot && self.changed {
                return Ok(Some(b"unverified snapshot".to_vec()));
            }
            Ok(observed)
        }
        fn restore_if_owned(&mut self, path: &Path, receipt: &u64, expected: &[u8], original: &[u8], current: &dyn Fn() -> bool) -> Result<Option<u64>,String> {
            self.inner.restore_if_owned(path,receipt,expected,original,current)
        }
    }
    fn observation_race(rollback: bool) {
        let mut file = AfterObservation {
            inner: File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:false,calls:0,generation:0},
            observe_count:0,change_after:if rollback {2} else {1},changed:false,corrupt_snapshot:false
        };
        let mut validator = Validator{fail:rollback,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| true);
        assert!(file.changed,"race injection must execute after final owned observation");
        assert_eq!(file.inner.bytes.as_slice(),b"later external writer","later external change must be preserved");
        assert_eq!(file.inner.calls,if rollback {2} else {1});
        assert_eq!(result.outcome,if rollback {Outcome::RolledBack} else {Outcome::Applied});
        let verified: &[u8] = if rollback {b"before"} else {b"after"};
        assert_eq!(result.observed_sha256,Some(source::hash(verified)),
            "success evidence must describe the final owned observation, not a later external write");
    }

    #[test]
    fn rollback_result_evidence_survives_later_external_write() { observation_race(true); }

    #[test]
    fn applied_result_evidence_survives_later_external_write() { observation_race(false); }

    #[test]
    fn unverified_final_restoration_snapshot_cannot_report_success() {
        let mut file = AfterObservation {
            inner: File{bytes:b"before".to_vec(),conflict:false,same_bytes_conflict:false,calls:0,generation:0},
            observe_count:0,change_after:2,changed:false,corrupt_snapshot:true
        };
        let mut validator = Validator{fail:true,reject_proposed:false,reject_restored:false};
        let result = transaction(&mut file,&mut validator,Path::new("ptsip.yaml"),
            &json!({"phase":"PROPOSED","after_content":"after"}),b"before",b"after",|| true,|| true);
        assert!(file.changed);
        assert_eq!(result.outcome,Outcome::RecoveryRequired);
        assert_eq!(file.inner.calls,2);
        assert_eq!(file.inner.bytes.as_slice(),b"later external writer");
        assert_eq!(result.observed_sha256,Some(source::hash(b"later external writer")));
        assert!(result.reason.contains("restoration could not be verified"));
    }

}
