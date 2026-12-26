package contracts_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	specification "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
)

func TestSpecification038LegacyItemComparison(t *testing.T) {
	ctx := context.Background()
	root := repositoryRoot(t)
	git := func(args ...string) []byte {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	currentSHA := strings.TrimSpace(string(git("rev-parse", "HEAD")))
	priorSHA := strings.Repeat("a", 40)
	if currentSHA == priorSHA {
		t.Fatal("fixture revision collision")
	}
	currentRead := func(_ context.Context, rev, name string) ([]byte, error) {
		if rev != currentSHA {
			return nil, fmt.Errorf("unexpected current source")
		}
		return exec.Command("git", "-C", root, "show", rev+":"+name).Output()
	}
	resources, err := specification.RegisteredPublicationResources(ctx, currentSHA, currentRead)
	if err != nil {
		t.Fatal(err)
	}
	currentFiles := map[string][]byte{}
	old := map[string][]byte{}
	for _, r := range resources {
		b := git("show", currentSHA+":"+r.SourcePath)
		currentFiles[r.WheelPath] = b
		if strings.HasPrefix(r.Domain, "engines/") {
			old[r.SourcePath] = bytes.Clone(b)
		}
	}
	old["src/ptsip/engines/index.json"] = git("show", currentSHA+":src/ptsip/engines/index.json")
	for _, kind := range []string{"context", "discovery", "execution", "projection", "storage", "validation"} {
		n := "src/ptsip/engines/" + kind + "/manifest.json"
		old[n] = git("show", currentSHA+":"+n)
	}
	// A recoverable changed engine with a genuinely distinct prior version.
	contractPath := "src/ptsip/engines/context/contract.json"
	var contract map[string]any
	if err := json.Unmarshal(old[contractPath], &contract); err != nil {
		t.Fatal(err)
	}
	contract["version"] = "1.0.0"
	old[contractPath], err = json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	manifestPath := "src/ptsip/engines/context/manifest.json"
	var manifest map[string]any
	if err := json.Unmarshal(old[manifestPath], &manifest); err != nil {
		t.Fatal(err)
	}
	for _, x := range manifest["capabilities"].([]any) {
		v := x.(map[string]any)
		if v["path"] == contractPath {
			v["version"] = "1.0.0"
			v["sha256"] = fmt.Sprintf("%x", sha256.Sum256(old[contractPath]))
		}
	}
	old[manifestPath], err = json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	profilePath := "schemas/ptsip-profile-pp-1.02.schema.json"
	profileBytes := git("show", currentSHA+":src/ptsip/schemas/history/profile/project-profile-pp.1.02.schema.json")
	old[profilePath] = profileBytes
	old["src/ptsip/specdata/ptsip-profile-pp-1.02.schema.json"] = profileBytes
	old["src/ptsip/specdata/project-profile-contracts.yaml"] = []byte("schema_version: ptsip-project-profile-contract-registry/v1\nauthority: PTSIP_PROJECT_PROFILE_CONTRACT_IDENTITY\ncurrent: pp.1.02\ncontracts:\n  - version: pp.1.02\n    lifecycle: CURRENT\n    schema: schemas/ptsip-profile-pp-1.02.schema.json\n")
	archive := func(files map[string][]byte) []byte {
		t.Helper()
		var b bytes.Buffer
		z := zip.NewWriter(&b)
		names := make([]string, 0, len(files))
		for n := range files {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			f, e := z.Create(n)
			if e != nil {
				t.Fatal(e)
			}
			if _, e = f.Write(files[n]); e != nil {
				t.Fatal(e)
			}
		}
		if e := z.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	run := func(prior map[string][]byte, candidateFiles map[string][]byte, corrupt bool, actual bool) (specification.HistoricalComparisonReport, error) {
		oldWheel := map[string][]byte{"ptsip/package-composition.json": []byte(`{"source_sha":"` + priorSHA + `"}`)}
		for n, b := range prior {
			if strings.HasPrefix(n, "src/") {
				oldWheel[strings.TrimPrefix(n, "src/")] = b
			}
		}
		ob, cb := archive(oldWheel), archive(candidateFiles)
		pr := specification.Publication{Platform: "pypi", Reference: "ptsip/0.3.8b5", Version: "0.3.8b5", SourceSHA: priorSHA, ArtifactName: "ptsip-0.3.8b5.whl", ArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(ob))}
		cr := specification.Publication{Platform: "pypi", Reference: "candidate-fixture", Version: "0.3.8", SourceSHA: currentSHA, ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(cb))}
		if corrupt {
			ob = append(ob, 0)
		}
		observePrior := func(_ context.Context, _, _, _, _, _, _ string) ([]byte, error) { return ob, nil }
		read := func(ctx context.Context, rev, n string) ([]byte, error) {
			if rev == priorSHA {
				if b, ok := prior[n]; ok {
					return b, nil
				}
				return nil, fmt.Errorf("missing prior source %s", n)
			}
			return currentRead(ctx, rev, n)
		}
		list := func(_ context.Context, rev string) ([]string, error) {
			if rev != priorSHA {
				return nil, fmt.Errorf("wrong inventory")
			}
			names := make([]string, 0, len(prior))
			for n := range prior {
				names = append(names, n)
			}
			return names, nil
		}
		target := t.TempDir()
		report, e := specification.Assess038HistoricalComparisons(ctx, target, pr, cr, observePrior, cb, read, list)
		if !actual || e != nil {
			return report, e
		}
		if _, e = os.Stat(filepath.Join(target, "src")); !os.IsNotExist(e) {
			t.Fatal("preflight wrote History")
		}
		if _, _, e = specification.Prepare038PublishedHistory(ctx, target, pr, cr, observePrior, nil, read, list); e == nil {
			t.Fatal("missing current observer accepted")
		}
		bad := func(context.Context, string, string, string, string, string, string) ([]byte, error) {
			return nil, fmt.Errorf("actual publication absent")
		}
		if _, _, e = specification.Prepare038PublishedHistory(ctx, target, pr, cr, observePrior, bad, read, list); e == nil {
			t.Fatal("absent actual publication accepted")
		}
		if _, e = os.Stat(filepath.Join(target, "src")); !os.IsNotExist(e) {
			t.Fatal("failed observer created History")
		}
		good := func(context.Context, string, string, string, string, string, string) ([]byte, error) { return cb, nil }
		plan, result, e := specification.Prepare038PublishedHistory(ctx, target, pr, cr, observePrior, good, read, list)
		if e != nil {
			return result, e
		}
		if len(plan.Records()) != 2 {
			t.Fatal("only changed recoverable records should be prepared")
		}
		if e = plan.Materialize(ctx); e != nil {
			return result, e
		}
		if e = plan.Materialize(ctx); e != nil {
			t.Fatal("immutable identical repeat failed", e)
		}
		for _, rec := range plan.Records() {
			raw, e := os.ReadFile(filepath.Join(target, filepath.FromSlash(rec.ArchivePath)))
			if e != nil || fmt.Sprintf("%x", sha256.Sum256(raw)) != rec.ArchiveSHA {
				t.Fatal("actual observation Archive mismatch", e)
			}
		}
		return result, nil
	}
	r, err := run(old, currentFiles, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if !r.ComparisonReady || !r.HistoryReady || r.PublicationAuthorized || len(r.Items) != 12 || r.SourceInventorySHA == "" || r.ArtifactInventorySHA == "" {
		t.Fatalf("mixed comparison: %+v", r)
	}
	counts := map[string]int{}
	for _, item := range r.Items {
		counts[item.Status]++
		if item.Status == "UNRESOLVED" && !item.Deferred {
			t.Fatalf("unexpected blocked item: %+v", item)
		}
		if item.Deferred && item.PreviousSHA != "" {
			t.Fatalf("synthetic comparison %+v", item)
		}
	}
	if counts["CHANGED"] != 2 || counts["UNCHANGED"] != 5 || counts["UNRESOLVED"] != 5 {
		t.Fatalf("comparison counts: %v", counts)
	}
	var absent specification.PublishedResource
	for _, item := range resources {
		if item.Domain == "rbac" {
			absent = item
			break
		}
	}
	if absent.ID == "" {
		t.Fatal("rbac fixture absent")
	}
	old["src/ptsip/specdata/possible-predecessor.json"] = []byte(`{"$id":"` + absent.ID + `"}`)
	r, err = run(old, currentFiles, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if r.ComparisonReady {
		t.Fatal("potentially recoverable item was deferred")
	}
	delete(old, "src/ptsip/specdata/possible-predecessor.json")
	if _, err = run(old, currentFiles, true, false); err == nil {
		t.Fatal("wrong prior artifact accepted")
	}
	delete(currentFiles, absent.WheelPath)
	if _, err = run(old, currentFiles, false, false); err == nil {
		t.Fatal("missing current required evidence accepted")
	}
}
