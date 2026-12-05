[CmdletBinding()]
param([switch]$Push)
$ErrorActionPreference = 'Stop'
$base = '6da5f2c626447568fe492ec4d421787818f3ff17'
$failedHead = '19599c2d5b62b638624b2a6151fa00ad17e69083'
$scriptPath = 'developer/Temporary_Record/tools/repair-wu02a-digest.ps1'
$paths = @(
 'src/policy/ARCH/SFP-ARCH-0001.yaml',
 'src/policy/CNTR/SFP-CNTR-0005.yaml',
 'src/policy/CNTR/SFP-CNTR-0009.yaml',
 'src/policy/INFO/SFP-INFO-0001.yaml',
 'src/policy/CHANGE/SFP-CHANGE-0001.yaml'
)
function Run-Native([string]$exe, [string[]]$argv) {
    & $exe @argv
    if ($LASTEXITCODE -ne 0) { throw "$exe exited $LASTEXITCODE" }
}
function Git-Text([string[]]$argv) {
    $out = & git @argv
    if ($LASTEXITCODE -ne 0) { throw 'Git command failed' }
    return ($out -join "`n").Trim()
}
$root = Git-Text @('rev-parse','--show-toplevel')
$origin = Git-Text @('-C',$root,'remote','get-url','origin')
if ($origin -notmatch '(?i)github\.com[:/]Kinirin/PTSIP(?:\.git)?/?$') { throw 'Unexpected origin; expected Kinirin/PTSIP.' }
$temp = Join-Path ([IO.Path]::GetTempPath()) ('ptsip-wu02a-' + [guid]::NewGuid().ToString('N'))
$work = Join-Path $temp 'checkout'
$log = Join-Path ([IO.Path]::GetTempPath()) ('ptsip-wu02a-digest-' + (Get-Date -Format 'yyyyMMdd-HHmmss') + '.log')
$created = $false
$transcript = $false
try {
    Start-Transcript -Path $log | Out-Null
    $transcript = $true
    New-Item -ItemType Directory -Path $temp | Out-Null
    Run-Native 'git' @('-C',$root,'fetch','origin','main')
    $head = Git-Text @('-C',$root,'rev-parse','FETCH_HEAD')
    # Permit only the failed commit, or its immediate child adding this script alone.
    if ($head -ne $failedHead) {
        if ((Git-Text @('-C',$root,'rev-parse',"$head^")) -ne $failedHead) { throw 'Remote main changed; re-review required.' }
        if ((Git-Text @('-C',$root,'diff','--name-status',$failedHead,$head)) -ne ("A" + [char]9 + $scriptPath)) { throw 'Unexpected successor changes; re-review required.' }
    }
    if ((Git-Text @('-C',$root,'rev-parse',"$failedHead^")) -ne $base) { throw 'Unexpected failed-commit parent.' }
    $delta = (Git-Text @('-C',$root,'diff','--name-only',$base,$failedHead)) -split "`n"
    if (@(Compare-Object ($paths | Sort-Object) ($delta | Sort-Object)).Count -ne 0) { throw 'Unexpected original commit scope.' }
    Run-Native 'git' @('-C',$root,'worktree','add','--detach',$work,$head)
    $created = $true
    $helper = Join-Path $temp 'repair.go'
    $goSource = @'
package main

import (
    "bytes"
    "fmt"
    "os"
    "os/exec"
    "path/filepath"
    "reflect"
    "regexp"
    "strings"

    "github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

const base = "6da5f2c626447568fe492ec4d421787818f3ff17"
const failedHead = "19599c2d5b62b638624b2a6151fa00ad17e69083"
var expected = []struct{ path, blob string }{
    {"src/policy/ARCH/SFP-ARCH-0001.yaml", "c7b8028ab26e4fcac2c43f1905d66aafeecedc18"},
    {"src/policy/CNTR/SFP-CNTR-0005.yaml", "103d6036ab28a670c1f9b63bb86c02236da9cb53"},
    {"src/policy/CNTR/SFP-CNTR-0009.yaml", "fb40b9e795eff7b37ce88d4bd6530f72bf12d86f"},
    {"src/policy/INFO/SFP-INFO-0001.yaml", "1c3c496862d7dcdb040b33fa1661160937659f7d"},
    {"src/policy/CHANGE/SFP-CHANGE-0001.yaml", "51e9bdfb3b77604d7f607d70221a22e9dd686522"},
}
func must(err error) { if err != nil { panic(err) } }
func git(root string, args ...string) []byte {
    b, err := exec.Command("git", append([]string{"-C",root},args...)...).Output(); must(err); return b
}
func digestField(d source.Document) source.Document {
    return source.Object(source.Object(d["Policy_Content"])["source_document"])
}
func main() {
    if len(os.Args)!=3 { panic("expected isolated checkout root and exact execution HEAD") }
    root,head := os.Args[1],os.Args[2]
    if strings.TrimSpace(string(git(root,"rev-parse","HEAD")))!=head { panic("unexpected HEAD") }
    type repair struct { path string; raw []byte; digest string }
    repairs := make([]repair,0,len(expected))
    for _, e := range expected {
        for _,rev := range []string{failedHead,head} {
            if strings.TrimSpace(string(git(root,"rev-parse",rev+":"+e.path)))!=e.blob { panic("unexpected blob: "+e.path) }
        }
        baseline := git(root,"show",base+":"+e.path)
        baselineDoc,err:=source.Decode(baseline); must(err)
        _,err=source.Restore(baselineDoc); must(err)
        rel:=strings.TrimPrefix(e.path,"src/policy/")
        _,err=source.ProjectSupport(baselineDoc,rel); must(err)
        raw:=git(root,"show",head+":"+e.path)
        path:=filepath.Join(root,filepath.FromSlash(e.path))
        work,err:=os.ReadFile(path); must(err)
        if !bytes.Equal(bytes.ReplaceAll(work,[]byte("\r\n"),[]byte("\n")),raw) { panic("unexpected worktree bytes: "+e.path) }
        doc,err:=source.Decode(raw); must(err)
        old:=source.String(digestField(doc)["sha256"])
        if old!=source.String(digestField(baselineDoc)["sha256"]) { panic("unexpected old digest") }
        if _,err=source.Restore(doc); err==nil || err.Error()!="SOURCE_DIGEST_MISMATCH" { panic(fmt.Sprintf("unexpected integrity result: %s: %v",e.path,err)) }
        digest,err:=source.ReconstructedDigest(doc); must(err)
        if digest==old { panic("no digest change") }
        // Replace only the single source_document.sha256 scalar, preserving all other bytes.
        re:=regexp.MustCompile(`(?m)^([ \t]+sha256:[ \t]*"?)`+regexp.QuoteMeta(old)+`("?[ \t]*)$`)
        matches:=re.FindAllSubmatchIndex(raw,-1)
        if len(matches)!=1 { panic("ambiguous digest location: "+e.path) }
        m:=matches[0]; start,end:=m[3],m[4]
        next:=append(append(append([]byte{},raw[:start]...),[]byte(digest)...),raw[end:]...)
        read,err:=source.Decode(next); must(err)
        digestField(doc)["sha256"]=digest
        if !reflect.DeepEqual(doc,read) { panic("unexpected semantic change: "+e.path) }
        _,err=source.Restore(read); must(err)
        _,err=source.ProjectSupport(read,rel); must(err)
        repairs=append(repairs,repair{path,next,digest})
        fmt.Printf("VERIFIED %s %s\n",e.path,digest)
    }
    for _, r:=range repairs {
        info,err:=os.Stat(r.path); must(err)
        must(os.WriteFile(r.path,r.raw,info.Mode().Perm()))
        observed,err:=os.ReadFile(r.path); must(err)
        if !bytes.Equal(observed,r.raw) { panic("write/read mismatch") }
        doc,err:=source.Decode(observed); must(err)
        _,err=source.Restore(doc); must(err)
        if source.String(digestField(doc)["sha256"])!=r.digest { panic("digest mismatch") }
    }
}
'@
    [IO.File]::WriteAllText($helper,$goSource,[Text.UTF8Encoding]::new($false))
    Run-Native 'go' @('-C',(Join-Path $work 'src/ptsip/common_contract'),'run','-mod=readonly',$helper,$work,$head)
    Run-Native 'git' @('-C',$work,'diff','--check')
    $changed = (Git-Text @('-C',$work,'diff','--name-only')) -split "`n"
    if (@(Compare-Object ($paths | Sort-Object) ($changed | Sort-Object)).Count -ne 0) { throw 'Unexpected repair scope.' }
    $stat = Git-Text @('-C',$work,'diff','--numstat')
    $rows = $stat -split "`n"
    if ($rows.Count -ne 5 -or @($rows | Where-Object { $_ -notmatch '^1\s+1\s+' }).Count -ne 0) { throw 'Repair must be exactly five one-line replacements.' }
    $repairDiff = Git-Text @('-C',$work,'diff','--no-ext-diff','--binary')
    Write-Host $stat
    $engine = Join-Path $work '.ptsip/engine/developer'
    foreach ($path in $paths) {
        Run-Native 'go' @('-C',$engine,'run','-mod=readonly','.','--validator','contract-entry','--root',$work,'--target',$path)
    }
    Run-Native 'go' @('-C',(Join-Path $work 'src/ptsip/common_contract'),'test','-mod=readonly','./...','-count=1')
    Run-Native 'go' @('-C',(Join-Path $work 'developer/tests'),'test','-mod=readonly','./policy/applicability/...','-count=1')
    $inputFile = Join-Path $temp 'applicability-input.json'
    $outputFile = Join-Path $temp 'applicability-result.json'
    $snapshot = & go -C $engine run -mod=readonly ./policy/applicability/cmd/policy-applicability --snapshot --root $work
    if ($LASTEXITCODE -ne 0) { throw 'Applicability snapshot failed.' }
    [IO.File]::WriteAllText($inputFile,($snapshot -join "`n"),[Text.UTF8Encoding]::new($false))
    Run-Native 'go' @('-C',$engine,'run','-mod=readonly','./policy/applicability/cmd/policy-applicability','--input',$inputFile,'--output',$outputFile,'--summary')
    if ((Git-Text @('-C',$work,'diff','--no-ext-diff','--binary')) -ne $repairDiff) { throw 'Verification changed repair content.' }
    if (Git-Text @('-C',$work,'diff','--cached','--name-only')) { throw 'Unexpected staged files.' }
    Run-Native 'git' (@('-C',$work,'add','--') + $paths)
    Run-Native 'git' @('-C',$work,'diff','--cached','--check')
    if ((Git-Text @('-C',$work,'diff','--cached','--no-ext-diff','--binary')) -ne $repairDiff) { throw 'Staged content differs from verified repair.' }
    if ($Push) {
        Run-Native 'git' @('-C',$root,'fetch','origin','main')
        if ((Git-Text @('-C',$root,'rev-parse','FETCH_HEAD')) -ne $head) { throw 'Remote main changed; no push.' }
        Run-Native 'git' @('-C',$work,'commit','-m','Repair WU-02A policy source digests without semantic changes')
        $repairHead = Git-Text @('-C',$work,'rev-parse','HEAD')
        if ((Git-Text @('-C',$work,'diff','--no-ext-diff','--binary',$head,$repairHead)) -ne $repairDiff) { throw 'Committed content differs from verified repair.' }
        Run-Native 'git' @('-C',$work,'push','origin','HEAD:refs/heads/main')
        Write-Host "PUSHED $repairHead"
        Write-Host "https://github.com/Kinirin/PTSIP/commit/$repairHead"
    } else {
        Write-Host 'VERIFIED ONLY; no commit or push. Run with -Push to apply.'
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
