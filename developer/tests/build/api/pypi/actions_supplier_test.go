package pypi_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gh "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	gq "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github/query"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/history"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi/query"
	specification "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
)

func supplierConfig(t *testing.T, target pypi.WheelTarget, extraCheck bool) pypi.Config {
	t.Helper()
	rootBytes, err := exec.Command("git", "rev-parse", "--show-toplevel").Output()
	if err != nil { t.Fatal(err) }
	root := strings.TrimSpace(string(rootBytes))
	dir := t.TempDir()
	schema := ".github/release-config/pypi.schema.json"
	for _, pair := range [][2]string{{schema, schema}, {"developer/tests/build/pypi/testdata/pypi.json", pypi.ConfigPath}} {
		raw, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(pair[0])))
		if err != nil { t.Fatal(err) }
		if pair[1] == pypi.ConfigPath {
			raw = bytes.ReplaceAll(raw, []byte("testpypi"), []byte("pypi"))
			raw = bytes.ReplaceAll(raw, []byte("test.pypi.org"), []byte("pypi.org"))
			var doc map[string]any
			if err := json.Unmarshal(raw, &doc); err != nil { t.Fatal(err) }
			doc["wheel_targets"] = []pypi.WheelTarget{target}
			checks := []string{"installed-version", "official-engine-installation", "common-contract-lookup", "registered-profile-verification"}
			if extraCheck { checks = append(checks, "extra-operational-check") }
			doc["verification"] = map[string]any{"install_smoke_checks": checks}
			raw, err = json.Marshal(doc)
			if err != nil { t.Fatal(err) }
		}
		dest := filepath.Join(dir, filepath.FromSlash(pair[1]))
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil { t.Fatal(err) }
		if err := os.WriteFile(dest, raw, 0600); err != nil { t.Fatal(err) }
	}
	config, err := pypi.LoadConfig(dir, pypi.ConfigPath)
	if err != nil { t.Fatal(err) }
	return config
}

type supplierFixture struct {
	sel history.ActionsSelection
	wheel []byte
	repository, workflow, run, job, artifact map[string]any
	producer, independent map[string]any
	archiveMutation string
	artifactMutation string
	proofMutation string
	missingPublication, extraCheck, duplicateSelection, badStorage, badArchiveDigest, paginated bool
}

func newSupplierFixture(target pypi.WheelTarget) supplierFixture {
	wheel := []byte("wheel-byte fixture, not actual publication or verification")
	sha := strings.Repeat("a", 40)
	filename := "ptsip-1.2.3-"+target.PythonTag+"-"+target.ABITag+"-"+target.PlatformTag+".whl"
	sel := history.ActionsSelection{RunID: 101, Attempt: 1, JobID: 202, ArtifactID: 303, Revision: sha, Version: "1.2.3", Filename: filename, Digest: wheelDigest(wheel), Target: target}
	identity := map[string]any{"id": 4, "full_name": "Kinirin/PTSIP"}
	name, prefix := "Build and install / pypi / windows-2025", "wheel-verification-windows-amd64"
	if target.NativeTarget.OS == "linux" { name, prefix = "Build and install / pypi / Debian Bookworm amd64", "wheel-verification-linux-amd64" }
	coords := pypi.WheelFile{Filename: filename, Compatibility: target, Revision: sha, Version: sel.Version, BytesSHA256: sel.Digest}
	return supplierFixture{
		sel: sel, wheel: wheel,
		repository: identity, workflow: map[string]any{"id": 7, "path": ".github/workflows/tooling-test.yml"},
		run: map[string]any{"id": 101, "workflow_id": 7, "path": ".github/workflows/tooling-test.yml", "event":"workflow_dispatch", "run_attempt": 1, "head_sha": sha, "status": "completed", "conclusion": "success", "repository": identity, "head_repository": identity},
		job: map[string]any{"id": 202, "run_id": 101, "run_attempt": 1, "head_sha": sha, "name": name, "status": "completed", "conclusion": "success", "steps": []any{map[string]any{"name": "Preserve producer and independent Wheel measurements", "status": "completed", "conclusion":"success"}}},
		artifact: map[string]any{"id":303, "name":prefix+"-attempt-1", "expired":false, "expires_at":time.Now().Add(time.Hour), "workflow_run":map[string]any{"id":101,"repository_id":4,"head_repository_id":4,"head_sha":sha}},
		producer: map[string]any{"wheel_path":"/untrusted/path/never-opened", "wheel":coords, "production_checks":pypi.WheelChecks{FilenameAndTagsMatch:true, BytesMatchDigest:true}, "size":len(wheel)},
		independent: map[string]any{"Wheel":coords, "MeasuredSize":len(wheel), "ContentsPassed":true, "InstallResults":map[string]bool{"installed-version":true,"official-engine-installation":true,"common-contract-lookup":true,"registered-profile-verification":true}},
	}
}

func (f *supplierFixture) archive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	for _, name := range []string{"producer.json","independent.json"} {
		doc := f.producer
		if name == "independent.json" { doc = f.independent }
		raw, err := json.Marshal(doc)
		if err != nil { t.Fatal(err) }
		if name == "producer.json" {
			switch f.archiveMutation {
			case "duplicate key": raw = append([]byte(`{"size":1,`), raw[1:]...)
			case "alias": raw = append([]byte(`{"Size":1,`), raw[1:]...)
			case "malformed": raw = []byte("{")
			case "unsafe path": name = "../producer.json"
			case "duplicate member": name = "independent.json"
			}
		}
		entry, err := z.Create(name)
		if err != nil { t.Fatal(err) }
		if _, err := entry.Write(raw); err != nil { t.Fatal(err) }
	}
	if f.archiveMutation == "extra member" {
		if _, err := z.Create("unexpected.json"); err != nil { t.Fatal(err) }
	}
	if err := z.Close(); err != nil { t.Fatal(err) }
	return buf.Bytes()
}

func (f *supplierFixture) supplier(t *testing.T) (*history.ActionsSupplier, *int) {
	t.Helper()
	archive := f.archive(t)
	f.artifact["size_in_bytes"] = len(archive)
	f.artifact["digest"] = "sha256:"+wheelDigest(archive)
	if f.badArchiveDigest { f.artifact["digest"] = "sha256:"+strings.Repeat("0",64) }
	const storageURL = "https://productionresultssa12.blob.core.windows.net/actions-results/fixture/artifacts/evidence.zip?sig=fixture"
	location := storageURL
	if f.badStorage { location = "https://example.test/archive?sig=fixture" }
	jsonResponse := func(value any, header http.Header) (*http.Response,error) {
		raw, err := json.Marshal(value)
		if err != nil { return nil, err }
		return &http.Response{StatusCode:200, Header:header, Body:io.NopCloser(bytes.NewReader(raw))},nil
	}
	api := transportFunc(func(r *http.Request) (*http.Response,error) {
		if r.URL.Host != "api.github.com" || r.Method != "GET" || strings.Contains(r.URL.Path,"/releases") { t.Fatalf("unexpected service request: %s", r.URL.Path) }
		switch r.URL.Path {
		case "/repos/Kinirin/PTSIP": return jsonResponse(f.repository,nil)
		case "/repos/Kinirin/PTSIP/actions/workflows/tooling-test.yml": return jsonResponse(f.workflow,nil)
		case "/repos/Kinirin/PTSIP/actions/runs/101": return jsonResponse(f.run,nil)
		case "/repos/Kinirin/PTSIP/actions/runs/101/attempts/1/jobs":
			jobs := []any{f.job}
			for i, name := range []string{"Current engine source / engine-snapshot", "Current engine source / engine-dependency-graph", "Verify exact committed engine source"} {
				if f.proofMutation == "missing" && i == 2 { continue }
				conclusion := "success"
				if f.proofMutation == "failed" && i == 2 { conclusion = "failure" }
				jobs = append(jobs, map[string]any{"id":501+i,"run_id":101,"run_attempt":1,"head_sha":f.sel.Revision,"name":name,"status":"completed","conclusion":conclusion})
			}
			if f.run["conclusion"] == "failure" {
				jobs = append(jobs, map[string]any{"id":600,"run_id":101,"run_attempt":1,"head_sha":f.sel.Revision,"name":"Build and install / github / windows-2025","status":"completed","conclusion":"failure"})
			}
			return jsonResponse(map[string]any{"total_count":len(jobs),"jobs":jobs},nil)
		case "/repos/Kinirin/PTSIP/actions/runs/101/artifacts":
			items := []any{f.artifact}
			switch f.artifactMutation {
			case "missing": items = []any{}
			case "duplicate": items = append(items,f.artifact)
			case "ambiguous":
				copy := map[string]any{}
				for k,v := range f.artifact { copy[k]=v };copy["id"]=404;items=append(items,copy)
			}
			if f.paginated {
				other := map[string]any{}
				for k,v := range f.artifact { other[k]=v };other["id"]=404;other["name"]="other-evidence"
				if r.URL.Query().Get("page")=="1" {
					return jsonResponse(map[string]any{"total_count":2,"artifacts":[]any{other}},http.Header{"Link":{`<https://api.github.com/example?page=2>; rel="next"`}})
				}
				return jsonResponse(map[string]any{"total_count":2,"artifacts":items},nil)
			}
			return jsonResponse(map[string]any{"total_count":len(items),"artifacts":items},nil)
		case "/repos/Kinirin/PTSIP/actions/artifacts/303/zip":
			return &http.Response{StatusCode:302,Header:http.Header{"Location":{location}},Body:io.NopCloser(strings.NewReader(""))},nil
		default: return nil,errors.New("unknown fixture service route")
		}
	})
	actions, err := gq.New(gh.QueryInput{Repository:gh.Repository{Owner:"Kinirin",Repo:"PTSIP"},BaseURL:"https://api.github.com",APIVersion:"2022-11-28"},api)
	if err != nil { t.Fatal(err) }
	storage := transportFunc(func(r *http.Request) (*http.Response,error) {
		if r.URL.String()!=storageURL || r.Header.Get("Authorization")!="" || r.Header.Get("Cookie")!="" || r.Header.Get("X-GitHub-Api-Version")!="" { t.Fatal("API credentials or headers reached storage") }
		return &http.Response{StatusCode:200,Body:io.NopCloser(bytes.NewReader(archive))},nil
	})
	metadata := publicationMetadata(f.sel.Version,f.sel.Filename,"files.pythonhosted.org",f.wheel)
	if f.missingPublication { metadata.Files=[]query.DistributionFile{} }
	downloads:=0
	pypiTransport:=wheelTransport(t,"https://pypi.org",f.sel.Version,metadata,f.wheel,200,nil,&downloads)
	config:=supplierConfig(t,f.sel.Target,f.extraCheck)
	selections:=[]history.ActionsSelection{f.sel}
	if f.duplicateSelection { selections=append(selections,f.sel) }
	supplier,err:=history.NewActionsSupplier(config,"PTSIP",actions,pypiTransport,storage,selections)
	if err!=nil { t.Fatal(err) }
	return supplier,&downloads
}

func TestPyPIActionsMeasurementAcquisitionAndProvenanceGate(t *testing.T) {
	ctx:=context.Background()
	for _,target:=range []pypi.WheelTarget{
		{PythonTag:"py3",ABITag:"none",PlatformTag:"win_amd64",NativeTarget:pypi.NativeTarget{OS:"windows",Architecture:"amd64"}},
		{PythonTag:"py3",ABITag:"none",PlatformTag:"manylinux_2_34_x86_64",NativeTarget:pypi.NativeTarget{OS:"linux",Architecture:"amd64"}},
	} {
		t.Run(target.NativeTarget.OS,func(t *testing.T){
			f:=newSupplierFixture(target)
			f.paginated=true
			// A failed unrelated GitHub ZIP job does not invalidate the PyPI measurement.
			if target.NativeTarget.OS == "linux" { f.run["conclusion"] = "failure" }
			s,downloads:=f.supplier(t)
			got,err:=s.Inspect(ctx,f.sel)
			if err!=nil || got.ArtifactID!=f.sel.ArtifactID || got.WheelDigest!=f.sel.Digest || got.MeasuredSize!=int64(len(f.wheel)) || *downloads!=1 {
				t.Fatalf("run-bound report acquisition failed: %+v %v",got,err)
			}
			// Even a consistent, digest-authenticated run archive is not an
			// authenticated producer-job record. It must not reach History.
			p:=specification.Publication{Platform:"pypi",Reference:"PTSIP/"+f.sel.Version,Version:f.sel.Version,SourceSHA:f.sel.Revision,ArtifactName:f.sel.Filename,ArtifactSHA256:f.sel.Digest}
			registrationCalls:=0
			verify:=specification.PublishedWheelVerifier(s.Observer(nil),func(context.Context,string)([]specification.PublishedResource,error){
				registrationCalls++;return nil,errors.New("unreachable")
			},func(context.Context,string,string)([]byte,error){return nil,errors.New("unreachable")})
			if result,err:=verify(ctx,p);result!=nil || err==nil || !strings.Contains(err.Error(),"producing-job and run-attempt") || registrationCalls!=0 {
				t.Fatalf("unauthenticated evidence escaped to History: %v %v",result,err)
			}
		})
	}
}

func TestPyPIActionsSupplierRejectsInvalidEvidence(t *testing.T) {
	ctx:=context.Background()
	target:=pypi.WheelTarget{PythonTag:"py3",ABITag:"none",PlatformTag:"win_amd64",NativeTarget:pypi.NativeTarget{OS:"windows",Architecture:"amd64"}}
	for _,tc:=range []struct{name string; mutate func(*supplierFixture)}{
		{"repository",func(f *supplierFixture){f.run["repository"]=map[string]any{"id":99,"full_name":"Kinirin/PTSIP"}}},
		{"workflow",func(f *supplierFixture){f.run["workflow_id"]=99}},
		{"run",func(f *supplierFixture){f.run["id"]=99}},
		{"attempt",func(f *supplierFixture){f.run["run_attempt"]=2}},
		{"job",func(f *supplierFixture){f.job["id"]=99}},
		{"job attempt",func(f *supplierFixture){f.job["run_attempt"]=2}},
		{"revision",func(f *supplierFixture){f.run["head_sha"]=strings.Repeat("b",40)}},
		{"cancelled run",func(f *supplierFixture){f.run["conclusion"]="cancelled"}},
		{"missing Wheel source proof",func(f *supplierFixture){f.proofMutation="missing"}},
		{"failed Wheel source proof",func(f *supplierFixture){f.proofMutation="failed"}},
		{"failed job",func(f *supplierFixture){f.job["conclusion"]="failure"}},
		{"missing step",func(f *supplierFixture){delete(f.job,"steps")}},
		{"missing artifact",func(f *supplierFixture){f.artifactMutation="missing"}},
		{"duplicate artifact",func(f *supplierFixture){f.artifactMutation="duplicate"}},
		{"ambiguous artifact",func(f *supplierFixture){f.artifactMutation="ambiguous"}},
		{"wrong artifact run",func(f *supplierFixture){f.artifact["workflow_run"].(map[string]any)["id"]=99}},
		{"expired",func(f *supplierFixture){f.artifact["expired"]=true}},
		{"expired time",func(f *supplierFixture){f.artifact["expires_at"]=time.Now().Add(-time.Hour)}},
		{"archive digest",func(f *supplierFixture){f.badArchiveDigest=true}},
		{"storage redirect",func(f *supplierFixture){f.badStorage=true}},
		{"malformed JSON",func(f *supplierFixture){f.archiveMutation="malformed"}},
		{"duplicate JSON field",func(f *supplierFixture){f.archiveMutation="duplicate key"}},
		{"aliased JSON field",func(f *supplierFixture){f.archiveMutation="alias"}},
		{"unsafe archive member",func(f *supplierFixture){f.archiveMutation="unsafe path"}},
		{"duplicate archive member",func(f *supplierFixture){f.archiveMutation="duplicate member"}},
		{"extra archive member",func(f *supplierFixture){f.archiveMutation="extra member"}},
		{"producer filename",func(f *supplierFixture){w:=f.producer["wheel"].(pypi.WheelFile);w.Filename="other.whl";f.producer["wheel"]=w}},
		{"producer version",func(f *supplierFixture){w:=f.producer["wheel"].(pypi.WheelFile);w.Version="2.0.0";f.producer["wheel"]=w}},
		{"producer target",func(f *supplierFixture){w:=f.producer["wheel"].(pypi.WheelFile);w.Compatibility.PlatformTag="wrong";f.producer["wheel"]=w}},
		{"producer size",func(f *supplierFixture){f.producer["size"]=1}},
		{"producer digest",func(f *supplierFixture){w:=f.producer["wheel"].(pypi.WheelFile);w.BytesSHA256=strings.Repeat("0",64);f.producer["wheel"]=w}},
		{"producer checks",func(f *supplierFixture){f.producer["production_checks"]=pypi.WheelChecks{}}},
		{"independent digest",func(f *supplierFixture){w:=f.independent["Wheel"].(pypi.WheelFile);w.BytesSHA256=strings.Repeat("0",64);f.independent["Wheel"]=w}},
		{"independent revision",func(f *supplierFixture){w:=f.independent["Wheel"].(pypi.WheelFile);w.Revision=strings.Repeat("0",40);f.independent["Wheel"]=w}},
		{"independent size",func(f *supplierFixture){f.independent["MeasuredSize"]=1}},
		{"independent contents",func(f *supplierFixture){f.independent["ContentsPassed"]=false}},
		{"independent missing check",func(f *supplierFixture){delete(f.independent["InstallResults"].(map[string]bool),"installed-version")}},
		{"independent failed check",func(f *supplierFixture){f.independent["InstallResults"].(map[string]bool)["installed-version"]=false}},
		{"stronger operational config",func(f *supplierFixture){f.extraCheck=true}},
		{"CI without actual publication",func(f *supplierFixture){f.missingPublication=true}},
		{"ambiguous selection",func(f *supplierFixture){f.duplicateSelection=true}},
	}{
		t.Run(tc.name,func(t *testing.T){
			f:=newSupplierFixture(target);tc.mutate(&f)
			s,_:=f.supplier(t)
			if !f.duplicateSelection {
				if got,err:=s.Inspect(ctx,f.sel);err==nil || got.ArtifactID!=0 { t.Fatalf("invalid inspection accepted: %+v %v",got,err) }
			}
			handoff,independent,err:=s.Evidence(ctx,"PTSIP",f.sel.Version,f.sel.Revision,f.sel.Filename,f.sel.Digest)
			if err==nil || handoff.Size()!=0 || independent.ContentsPassed { t.Fatalf("unverified evidence admitted: %+v %+v %v",handoff,independent,err) }
			if strings.Contains(fmt.Sprint(err),"sig=fixture") { t.Fatal("signed URL leaked into error") }
		})
	}
}
