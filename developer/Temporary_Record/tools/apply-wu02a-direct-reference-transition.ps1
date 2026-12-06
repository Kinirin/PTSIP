[CmdletBinding()]
param([switch]$Push)
$ErrorActionPreference = 'Stop'
$baseline = '2bb1d45d98bfd82078cc8141401d1c61242ed1d1'
$scriptPath = 'developer/Temporary_Record/tools/apply-wu02a-direct-reference-transition.ps1'
$previousScriptCommit = '4b8c2636e80683238b3baa2b061607075e81a4e2'
$paths = @(
    'src/policy/CHANGE/SFP-CHANGE-0001.yaml',
    'src/policy/CNTR/SFP-CNTR-0009.yaml'
)
function Run-Native([string]$exe, [string[]]$argv) {
    & $exe @argv
    if ($LASTEXITCODE -ne 0) { throw "$exe exited $LASTEXITCODE" }
}
function Git-Text([string[]]$argv) {
    $out = & git @argv
    if ($LASTEXITCODE -ne 0) { throw 'Git command failed' }
    return ($out -join [char]10).Trim()
}
$root = Git-Text @('rev-parse','--show-toplevel')
$origin = Git-Text @('-C',$root,'remote','get-url','origin')
if ($origin -notmatch '(?i)github\.com[:/]Kinirin/PTSIP(?:\.git)?/?$') { throw 'Unexpected origin' }
$temp = Join-Path ([IO.Path]::GetTempPath()) ('ptsip-wu02a-reference-' + [guid]::NewGuid().ToString('N'))
$work = Join-Path $temp 'checkout'
$log = Join-Path ([IO.Path]::GetTempPath()) ('ptsip-wu02a-reference-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '.log')
$created = $false
$transcript = $false
try {
    Start-Transcript -Path $log | Out-Null
    $transcript = $true
    New-Item -ItemType Directory -Path $temp | Out-Null
    Run-Native 'git' @('-C',$root,'fetch','origin','main')
    $head = Git-Text @('-C',$root,'rev-parse','FETCH_HEAD')
    if ((Git-Text @('-C',$root,'rev-parse',"$head^")) -ne $previousScriptCommit) { throw 'Remote HEAD changed; review exact policy baseline again.' }
    if ((Git-Text @('-C',$root,'rev-parse',"$previousScriptCommit^")) -ne $baseline) { throw 'Unexpected original script parent.' }
    if ((Git-Text @('-C',$root,'diff','--name-status',$baseline,$previousScriptCommit)) -ne ("A" + [char]9 + $scriptPath)) { throw 'Unexpected original script delta.' }
    if ((Git-Text @('-C',$root,'diff','--name-status',$previousScriptCommit,$head)) -ne ("M" + [char]9 + $scriptPath)) { throw 'Unexpected script correction delta.' }
    if ((Git-Text @('-C',$root,'diff','--name-status',$baseline,$head)) -ne ("A" + [char]9 + $scriptPath)) { throw 'Unexpected total successor changes.' }
    Run-Native 'git' @('-C',$root,'worktree','add','--detach',$work,$head)
    $created = $true
    $helper = Join-Path $temp 'apply.go'
    $goSource = @'
package main

import (
    "bytes"
    "fmt"
    "os"
    "os/exec"
    "path/filepath"
    "reflect"
    "strings"

    "github.com/Kinirin/PTSIP/.ptsip/engine/developer/policy/contract/check"
    "github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

const baseline = "2bb1d45d98bfd82078cc8141401d1c61242ed1d1"

type change struct {
    path, blob, item, parent, key, anchor, replacement, snippet string
}

var changes = []change{
    {"src/policy/CHANGE/SFP-CHANGE-0001.yaml", "03998c99e6428d6c43b3106fae17deef0017c000", "SRC-0009", "profile_contract_and_identity_transition", "derived_contract_reference_transition", "        exact_mapping_operation_and_transport: PLAN_AND_REGISTERED_CONTRACT_REVIEW\n      legacy_source_profile_retirement:\n", "        exact_mapping_operation_and_transport: PLAN_AND_REGISTERED_CONTRACT_REVIEW\n        derived_contract_reference_transition:\n          decision_source: \"USER_EXPLICIT_CHAT_2026_12_06\"\n          scope: \"CONSUMER_CONTRACTS_WITH_VERIFIED_OFFICIAL_PROFILE_DERIVATION\"\n          official_field_transition_mapping_owner: \"RESPECTIVE_OFFICIAL_CONTRACT_OWNER\"\n          version_transition_reference_update: \"DIRECT_VERIFIED_TARGET_OFFICIAL_CONTRACT_REFERENCE\"\n          update_basis: \"APPROVED_REGISTERED_SOURCE_TARGET_TRANSITIONS_AND_VERIFIED_FIELD_SEMANTIC_MAPPING\"\n          consumer_owned_field_identity_structure_and_meaning: \"PRESERVE\"\n          intermediate_runtime_dependencies_solely_for_completed_reference_transition: \"FORBIDDEN\"\n          transition_history_and_evidence: \"PRESERVE\"\n          unresolved_or_lossy_mapping: \"FAIL_CLOSED_AFFECTED_TRANSITION\"\n          non_transitioned_supported_contracts: \"PRESERVE_EXISTING_SUPPORT\"\n          write_authority_and_approval: \"EXISTING_GATES_PRESERVED\"\n          exact_mapping_operation_and_transport: \"PLAN_AND_REGISTERED_CONTRACT_REVIEW\"\n      legacy_source_profile_retirement:\n", "derived_contract_reference_transition:\n  decision_source: \"USER_EXPLICIT_CHAT_2026_12_06\"\n  scope: \"CONSUMER_CONTRACTS_WITH_VERIFIED_OFFICIAL_PROFILE_DERIVATION\"\n  official_field_transition_mapping_owner: \"RESPECTIVE_OFFICIAL_CONTRACT_OWNER\"\n  version_transition_reference_update: \"DIRECT_VERIFIED_TARGET_OFFICIAL_CONTRACT_REFERENCE\"\n  update_basis: \"APPROVED_REGISTERED_SOURCE_TARGET_TRANSITIONS_AND_VERIFIED_FIELD_SEMANTIC_MAPPING\"\n  consumer_owned_field_identity_structure_and_meaning: \"PRESERVE\"\n  intermediate_runtime_dependencies_solely_for_completed_reference_transition: \"FORBIDDEN\"\n  transition_history_and_evidence: \"PRESERVE\"\n  unresolved_or_lossy_mapping: \"FAIL_CLOSED_AFFECTED_TRANSITION\"\n  non_transitioned_supported_contracts: \"PRESERVE_EXISTING_SUPPORT\"\n  write_authority_and_approval: \"EXISTING_GATES_PRESERVED\"\n  exact_mapping_operation_and_transport: \"PLAN_AND_REGISTERED_CONTRACT_REVIEW\"\n"},
    {"src/policy/CNTR/SFP-CNTR-0009.yaml", "5e2d59679d38f371ee17e38168d33d6ac8cb18c5", "SRC-0008", "profile_semantic_relationship_management", "official_version_reference_transition", "          exact_relation_taxonomy_schema_storage_and_validation: \"PLAN_AND_REGISTERED_CONTRACT_REVIEW\"\n          new_central_authoritative_relation_registry: false\n", "          exact_relation_taxonomy_schema_storage_and_validation: \"PLAN_AND_REGISTERED_CONTRACT_REVIEW\"\n          official_version_reference_transition:\n            decision_source: \"USER_EXPLICIT_CHAT_2026_12_06\"\n            transition_policy_ref: \"SFP-CHANGE-0001#SRC-0009.profile_contract_and_identity_transition.derived_contract_reference_transition\"\n            completed_transition_relation: \"DIRECT_VERIFIED_TARGET_OFFICIAL_CONTRACT_REFERENCE\"\n            intermediate_version_runtime_chain_solely_for_completed_transition: \"FORBIDDEN\"\n            historical_transition_evidence: \"PRESERVED_NOT_RUNTIME_BRIDGE\"\n            consumer_semantic_and_registration_ownership: \"PRESERVED\"\n            affected_mapping_and_target_contract_conformance: \"MACHINE_VERIFIED\"\n            unresolved_semantic_change: \"EXISTING_ESCALATION_REQUIRED\"\n            reference_transition_is_write_grant: false\n          new_central_authoritative_relation_registry: false\n", "official_version_reference_transition:\n  decision_source: \"USER_EXPLICIT_CHAT_2026_12_06\"\n  transition_policy_ref: \"SFP-CHANGE-0001#SRC-0009.profile_contract_and_identity_transition.derived_contract_reference_transition\"\n  completed_transition_relation: \"DIRECT_VERIFIED_TARGET_OFFICIAL_CONTRACT_REFERENCE\"\n  intermediate_version_runtime_chain_solely_for_completed_transition: \"FORBIDDEN\"\n  historical_transition_evidence: \"PRESERVED_NOT_RUNTIME_BRIDGE\"\n  consumer_semantic_and_registration_ownership: \"PRESERVED\"\n  affected_mapping_and_target_contract_conformance: \"MACHINE_VERIFIED\"\n  unresolved_semantic_change: \"EXISTING_ESCALATION_REQUIRED\"\n  reference_transition_is_write_grant: false\n"},
}

func must(err error) { if err != nil { panic(err) } }
func require(ok bool, message string) { if !ok { panic(message) } }
func git(root string, args ...string) []byte {
    b, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
    must(err)
    return b
}
func digestField(doc source.Document) source.Document {
    return source.Object(source.Object(doc["Policy_Content"])["source_document"])
}
func parent(doc source.Document, c change) source.Document {
    var found source.Document
    count := 0
    for _, raw := range source.Array(source.Object(doc["Policy_Content"])["items"]) {
        item := source.Object(raw)
        if source.String(item["id"]) == c.item {
            count++
            found = source.Object(source.Object(item["value"])[c.parent])
        }
    }
    require(count == 1 && found != nil, "wrong source item or parent: "+c.path)
    return found
}
func verify(root string, c change, doc source.Document) {
    _, err := source.Restore(doc); must(err)
    _, err = source.ProjectSupport(doc, strings.TrimPrefix(c.path,"src/policy/")); must(err)
    report, err := check.CheckUnifiedDocument(root, doc); must(err)
    fmt.Printf("REGISTERED_POLICY_CHECK %s %v\n", c.path, report)
}
func main() {
    require(len(os.Args)==3,"expected isolated worktree root and exact HEAD")
    root, head := os.Args[1], os.Args[2]
    require(strings.TrimSpace(string(git(root,"rev-parse","HEAD")))==head,"HEAD mismatch")
    type prepared struct { c change; filename string; data []byte; mode os.FileMode }
    pending := []prepared{}
    for _, c := range changes {
        for _, rev := range []string{baseline,head} {
            require(strings.TrimSpace(string(git(root,"rev-parse",rev+":"+c.path)))==c.blob,"policy blob mismatch: "+c.path)
        }
        filename := filepath.Join(root,filepath.FromSlash(c.path))
        raw := git(root,"show",head+":"+c.path)
        work, err := os.ReadFile(filename); must(err)
        require(bytes.Equal(bytes.ReplaceAll(work,[]byte("\r\n"),[]byte("\n")),raw),"unexpected worktree bytes: "+c.path)
        doc, err := source.Decode(raw); must(err)
        verify(root,c,doc)
        expected, err := source.Decode(raw); must(err)
        addition, err := source.Decode([]byte(c.snippet)); must(err)
        require(len(addition)==1 && addition[c.key]!=nil,"invalid approved addition")
        target := parent(expected,c)
        _, exists := target[c.key]
        require(!exists,"approved key already exists")
        target[c.key] = addition[c.key]
        require(strings.Count(string(raw),c.anchor)==1,"ambiguous textual anchor: "+c.path)
        proposed := strings.Replace(string(raw),c.anchor,c.replacement,1)
        old := source.String(digestField(doc)["sha256"])
        require(len(old)==64 && strings.Count(proposed,old)==1,"ambiguous source digest: "+c.path)
        proposedDoc, err := source.Decode([]byte(proposed)); must(err)
        require(reflect.DeepEqual(expected,proposedDoc),"unapproved semantic delta: "+c.path)
        next, err := source.ReconstructedDigest(proposedDoc); must(err)
        require(next!=old,"digest did not change")
        final := strings.Replace(proposed,old,next,1)
        read, err := source.Decode([]byte(final)); must(err)
        digestField(expected)["sha256"]=next
        require(reflect.DeepEqual(expected,read),"unexpected digest update delta")
        verify(root,c,read)
        require(strings.Replace(strings.Replace(final,next,old,1),c.replacement,c.anchor,1)==string(raw),"reverse patch mismatch")
        info, err := os.Stat(filename); must(err)
        pending=append(pending,prepared{c,filename,[]byte(final),info.Mode().Perm()})
        fmt.Printf("APPROVED_DELTA %s %s -> %s\n",c.path,old,next)
    }
    for _, p := range pending {
        must(os.WriteFile(p.filename,p.data,p.mode))
        observed,err:=os.ReadFile(p.filename);must(err)
        require(bytes.Equal(observed,p.data),"write/read mismatch")
        doc,err:=source.Decode(observed);must(err)
        verify(root,p.c,doc)
    }
}

'@
    [IO.File]::WriteAllText($helper,$goSource,[Text.UTF8Encoding]::new($false))
    $engine = Join-Path $work '.ptsip/engine/developer'
    Run-Native 'go' @('-C',$engine,'run','-mod=readonly',$helper,$work,$head)
    Run-Native 'git' @('-C',$work,'diff','--check')
    $changed = (Git-Text @('-C',$work,'diff','--name-only')) -split [char]10
    if (@(Compare-Object ($paths | Sort-Object) ($changed | Sort-Object)).Count -ne 0) { throw 'Unexpected policy scope.' }
    $verifiedDiff = Git-Text @('-C',$work,'diff','--no-ext-diff','--binary')
    foreach ($policy in $paths) {
        Run-Native 'go' @('-C',$engine,'run','-mod=readonly','.','--validator','contract-entry','--root',$work,'--target',$policy)
    }
    Run-Native 'go' @('-C',(Join-Path $work 'src/ptsip/common_contract'),'test','-mod=readonly','./...','-count=1')
    Run-Native 'go' @('-C',(Join-Path $work 'developer/tests'),'test','-mod=readonly','./policy/applicability/...','-count=1')
    Run-Native 'go' @('-C',(Join-Path $work 'developer/tests'),'test','-mod=readonly','./policy/contract/...','./policy/verification/...','./policy/review/...','./responsibility_authority','-count=1')
    if ((Git-Text @('-C',$work,'diff','--no-ext-diff','--binary')) -ne $verifiedDiff) { throw 'Verification changed policy content.' }
    if (Git-Text @('-C',$work,'diff','--cached','--name-only')) { throw 'Unexpected staged files.' }
    Run-Native 'git' (@('-C',$work,'add','--') + $paths)
    Run-Native 'git' @('-C',$work,'diff','--cached','--check')
    if ((Git-Text @('-C',$work,'diff','--cached','--no-ext-diff','--binary')) -ne $verifiedDiff) { throw 'Staged content differs from verified policy delta.' }
    # Snapshot validation binds to a clean, committed HEAD. Commit only in the
    # isolated detached worktree; do not update any remote ref before tests pass.
    Run-Native 'git' @('-C',$work,'commit','-m','Approve direct official Profile reference transition without runtime chains')
    $result = Git-Text @('-C',$work,'rev-parse','HEAD')
    function Assert-Candidate {
        if ((Git-Text @('-C',$work,'rev-parse','HEAD')) -ne $result) { throw 'Candidate HEAD changed.' }
        if ((Git-Text @('-C',$work,'rev-parse',"$result^")) -ne $head) { throw 'Unexpected candidate parent.' }
        if ((Git-Text @('-C',$work,'diff','--no-ext-diff','--binary',$head,$result)) -ne $verifiedDiff) { throw 'Committed delta differs from verified content.' }
        if (Git-Text @('-C',$work,'status','--porcelain=v1','--untracked-files=all')) { throw 'Candidate checkout is not clean.' }
    }
    Assert-Candidate
    Write-Host "LOCAL_CANDIDATE $result"
    $inputFile = Join-Path $temp 'applicability-input.json'
    $outputFile = Join-Path $temp 'applicability-result.json'
    $snapshot = & go -C $engine run -mod=readonly ./policy/applicability/cmd/policy-applicability --snapshot --root $work
    if ($LASTEXITCODE -ne 0) { throw 'Applicability snapshot failed.' }
    [IO.File]::WriteAllText($inputFile,($snapshot -join [char]10),[Text.UTF8Encoding]::new($false))
    Run-Native 'go' @('-C',$engine,'run','-mod=readonly','./policy/applicability/cmd/policy-applicability','--input',$inputFile,'--output',$outputFile,'--summary')
    Assert-Candidate
    Write-Host "VERIFIED_SNAPSHOT_COMMIT $result"
    if ($Push) {
        Run-Native 'git' @('-C',$root,'fetch','origin','main')
        if ((Git-Text @('-C',$root,'rev-parse','FETCH_HEAD')) -ne $head) { throw 'Remote main changed; no push.' }
        Assert-Candidate
        Run-Native 'git' @('-C',$work,'push','origin',"${result}:refs/heads/main")
        Write-Host "PUSHED $result"
    } else {
        Write-Host 'VERIFIED ONLY; detached local candidate commit; no remote push. Run with -Push to apply.'
    }
} finally {
    if ($created) {
        & git -C $root worktree remove --force $work
        if ($LASTEXITCODE -ne 0) { Write-Warning "Temporary worktree cleanup failed: $work" }
        else { Remove-Item -LiteralPath $temp -Recurse -Force }
    } elseif (Test-Path -LiteralPath $temp) { Remove-Item -LiteralPath $temp -Recurse -Force }
    if ($transcript) { Stop-Transcript | Out-Null }
    Write-Host "LOG: $log"
}
