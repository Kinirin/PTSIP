package contracts_test

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	specification "github.com/Kinirin/PTSIP/src/ptsip/ptsip_specification"
)

const historyFixturePlanID = "urn:ptsip:contract:plan:unit"

func publishedHistoryContract(key, id, version, constraint string) specification.PublishedContract {
	raw := []byte(fmt.Sprintf(`{"$id":%q,"version":%q,"$anchor":"stable","type":%q}`, id, version, constraint))
	return specification.PublishedContract{
		Key: key, Domain: "plan", ID: id, Version: version, SourcePath: "src/ptsip/schemas/plan/" + key + ".schema.json",
		SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: raw,
	}
}

func TestSpecificationPublicationBoundHistory(t *testing.T) {
	root := t.TempDir()
	const dir = "src/ptsip/schemas/history/plan/"
	previous := specification.Publication{
		Platform: "github", Reference: "release-40", Version: "0.3.7", SourceSHA: strings.Repeat("a", 40),
		ArtifactName: "ptsip-0.3.7.whl", ArtifactSHA256: strings.Repeat("a", 64),
	}
	current := specification.Publication{
		Platform: "github", Reference: "release-41", Version: "0.3.8", SourceSHA: strings.Repeat("b", 40),
		ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: strings.Repeat("b", 64),
	}
	oldPlan := publishedHistoryContract("plan", historyFixturePlanID, "SCH.1.00", "string")
	newPlan := publishedHistoryContract("plan", historyFixturePlanID, "SCH.2.00", "integer")
	unchanged := publishedHistoryContract("unchanged", "urn:ptsip:plan:unchanged", "SCH.1.00", "string")
	firstPublication := publishedHistoryContract("first", "urn:ptsip:plan:first", "SCH.1.00", "string")
	after := []specification.PublishedContract{newPlan, unchanged, firstPublication}
	verify := func(_ context.Context, requested specification.Publication) ([]specification.PublishedContract, error) {
		switch requested {
		case previous:
			return []specification.PublishedContract{oldPlan, unchanged}, nil
		case current:
			return after, nil
		default:
			return nil, errors.New("fixture platform has no matching published artifact")
		}
	}
	target := specification.HistoryTarget{ArchivePath: dir + "unit.fixture.schema.json", EvidencePath: dir + "unit.fixture.evidence.json"}
	targets := map[string]specification.HistoryTarget{"plan": target}
	ctx := context.Background()
	archivePath := filepath.Join(root, filepath.FromSlash(target.ArchivePath))
	evidencePath := filepath.Join(root, filepath.FromSlash(target.EvidencePath))
	prepare := func(verifier specification.PublicationVerifier, mapping map[string]specification.HistoryTarget, refs specification.HistoryReferenceVerifier) (specification.HistoryPlan, error) {
		return specification.PrepareHistory(ctx, root, previous, current, verifier, mapping, refs)
	}
	if _, err := prepare(nil, targets, nil); err == nil {
		t.Fatal("unverified publication was accepted")
	}
	missing := current
	missing.Reference = "no-published-artifact"
	if _, err := specification.PrepareHistory(ctx, root, previous, missing, verify, targets, nil); err == nil {
		t.Fatal("absent platform publication was accepted")
	}
	if _, err := prepare(verify, nil, nil); err == nil || !strings.Contains(err.Error(), "paths unresolved") {
		t.Fatalf("missing exact resource paths: %v", err)
	}
	tampered := newPlan
	tampered.Bytes = bytes.Replace(tampered.Bytes, []byte("integer"), []byte("boolean"), 1)
	after[0] = tampered
	if _, err := prepare(verify, targets, nil); err == nil || !strings.Contains(err.Error(), "invalid published contract evidence") {
		t.Fatalf("artifact drift was admitted: %v", err)
	}
	after[0] = publishedHistoryContract("plan", historyFixturePlanID, "SCH.1.00", "boolean")
	if _, err := prepare(verify, targets, nil); err == nil || !strings.Contains(err.Error(), "without a version change") {
		t.Fatalf("same published version with different semantics was admitted: %v", err)
	}
	referenceBody := bytes.ReplaceAll(newPlan.Bytes, []byte(`"type":"integer"`), []byte(`"$ref":"../related.json#stable"`))
	after[0] = newPlan
	after[0].Bytes = referenceBody
	after[0].SHA256 = fmt.Sprintf("%x", sha256.Sum256(referenceBody))
	if _, err := prepare(verify, targets, nil); err == nil || !strings.Contains(err.Error(), "reference resolution is unverified") {
		t.Fatalf("relocated unresolved reference was admitted: %v", err)
	}
	if _, err := prepare(verify, targets, func(context.Context, specification.HistoryRecord, []byte, []byte) error {
		return errors.New("published file anchor resolves to a different target")
	}); err == nil || !strings.Contains(err.Error(), "reference resolution differs") {
		t.Fatalf("reference mismatch was admitted: %v", err)
	}
	after[0] = newPlan

	plan, err := prepare(verify, targets, nil)
	if err != nil || len(plan.Records()) != 1 || plan.Records()[0].ArchiveID != historyFixturePlanID+":2_00" {
		t.Fatalf("expected the one changed published contract: %v, %v", plan.Records(), err)
	}
	if _, err := os.Stat(filepath.Join(root, "src")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("preparing history created directories")
	}
	if err := plan.Materialize(ctx); err != nil {
		t.Fatal(err)
	}
	if err := plan.Materialize(ctx); err != nil {
		t.Fatalf("repeated verified publication was not idempotent: %v", err)
	}
	archive, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	var schema struct {
		ID      string `json:"$id"`
		Anchor  string `json:"$anchor"`
		Version string `json:"version"`
		Type    string `json:"type"`
	}
	if err := json.Unmarshal(archive, &schema); err != nil || schema.ID != historyFixturePlanID+":2_00" ||
		schema.Anchor != "stable" || schema.Version != "SCH.2.00" || schema.Type != "integer" {
		t.Fatalf("archive did not preserve version, anchor and content: %+v, %v", schema, err)
	}
	evidence, err := os.ReadFile(evidencePath)
	if err != nil {
		t.Fatal(err)
	}
	var record specification.HistoryRecord
	if err := json.Unmarshal(evidence, &record); err != nil || record.Publication != current ||
		record.OriginalID != historyFixturePlanID || record.OriginalSHA != newPlan.SHA256 ||
		record.ArchiveSHA != fmt.Sprintf("%x", sha256.Sum256(archive)) {
		t.Fatalf("publication provenance was not preserved: %+v, %v", record, err)
	}
	duplicate := filepath.Join(root, filepath.FromSlash(dir+"duplicate.fixture.json"))
	if err := os.WriteFile(duplicate, archive, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := prepare(verify, targets, nil); err == nil || !strings.Contains(err.Error(), "duplicate existing history ID") {
		t.Fatalf("duplicate archive identity was admitted: %v", err)
	}
	if err := os.Remove(duplicate); err != nil {
		t.Fatal(err)
	}
	changed := bytes.Replace(archive, []byte("integer"), []byte("boolean"), 1)
	if err := os.WriteFile(archivePath, changed, 0644); err != nil {
		t.Fatal(err)
	}
	if err := plan.Materialize(ctx); err == nil || !strings.Contains(err.Error(), "immutable history conflicts") {
		t.Fatalf("immutable history conflict was overwritten: %v", err)
	}
	got, err := os.ReadFile(archivePath)
	if err != nil || !bytes.Equal(got, changed) {
		t.Fatalf("the conflicting history was modified: %v", err)
	}
}

func TestSpecificationHistoryDomainMapping(t *testing.T) {
	const historyRoot = "src/ptsip/schemas/history/"
	fixtureTarget := func(directory string) specification.HistoryTarget {
		return specification.HistoryTarget{
			ArchivePath:  historyRoot + directory + "/archive.fixture.json",
			EvidencePath: historyRoot + directory + "/evidence.fixture.json",
		}
	}
	approved := []string{
		"profile", "policy", "plan", "rbac",
		"engines/context", "engines/storage", "engines/discovery",
		"engines/validation", "engines/execution", "engines/projection",
	}
	for _, domain := range approved {
		t.Run(domain, func(t *testing.T) {
			root := t.TempDir()
			target := fixtureTarget(domain)
			plan, err := prepareHistoryDomainFixture(root, domain, target)
			if err != nil {
				t.Fatal(err)
			}
			if len(plan.Records()) != 1 || plan.Records()[0].ArchivePath != target.ArchivePath {
				t.Fatalf("approved domain resolved to an unexpected target: %v", plan.Records())
			}
			if _, err := os.Stat(filepath.Join(root, "src")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("history preparation changed the filesystem: %v", err)
			}
			if err := plan.Materialize(context.Background()); err != nil {
				t.Fatal(err)
			}
			for _, relative := range []string{target.ArchivePath, target.EvidencePath} {
				if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(relative))); err != nil {
					t.Fatal(err)
				}
			}
		})
	}

	for _, tc := range []struct {
		name         string
		domain       string
		directory    string
		evidencePath string
	}{
		{name: "unmapped", domain: "engines/planning", directory: "engines/planning"},
		{name: "unmapped in approved directory", domain: "engines/planning", directory: "engines/context"},
		{name: "wrong domain directory", domain: "plan", directory: "policy"},
		{name: "nested leaf", domain: "plan", directory: "plan/nested"},
		{name: "traversal", domain: "plan", directory: "rbac/../plan"},
		{name: "path alias", domain: "plan", directory: "plan/."},
		{name: "directory case", domain: "plan", directory: "Plan"},
		{name: "different evidence directory", domain: "plan", directory: "plan", evidencePath: historyRoot + "policy/evidence.json"},
		{name: "non-JSON evidence", domain: "plan", directory: "plan", evidencePath: historyRoot + "plan/evidence.yaml"},
		{name: "absolute evidence", domain: "plan", directory: "plan", evidencePath: "/" + historyRoot + "plan/evidence.json"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			target := fixtureTarget(tc.directory)
			if tc.evidencePath != "" {
				target.EvidencePath = tc.evidencePath
			}
			root := t.TempDir()
			_, err := prepareHistoryDomainFixture(root, tc.domain, target)
			if err == nil || !strings.Contains(err.Error(), "paths unresolved") {
				t.Fatalf("invalid history target was not rejected: %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, "src")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("preparing an invalid target created directories")
			}
		})
	}

	t.Run("parent replaced with a file after preparation", func(t *testing.T) {
		root := t.TempDir()
		plan, err := prepareHistoryDomainFixture(root, "plan", fixtureTarget("plan"))
		if err != nil {
			t.Fatal(err)
		}
		conflict := filepath.Join(root, "src")
		if err := os.WriteFile(conflict, []byte("existing file"), 0644); err != nil {
			t.Fatal(err)
		}
		if err := plan.Materialize(context.Background()); err == nil {
			t.Fatal("materialization proceeded through a non-directory parent")
		}
		got, err := os.ReadFile(conflict)
		if err != nil || string(got) != "existing file" {
			t.Fatalf("conflicting parent changed: %q, %v", got, err)
		}
	})

	t.Run("aliased ancestor", func(t *testing.T) {
		root, outside := t.TempDir(), t.TempDir()
		target := fixtureTarget("plan")
		plan, err := prepareHistoryDomainFixture(root, "plan", target)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "src")); err != nil {
			t.Skipf("directory symlink unavailable: %v", err)
		}
		if _, err := prepareHistoryDomainFixture(root, "plan", target); err == nil {
			t.Fatal("preparation accepted an aliased ancestor")
		}
		if err := plan.Materialize(context.Background()); err == nil {
			t.Fatal("materialization proceeded through an aliased ancestor")
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatalf("materialization changed the alias target: %v, %v", entries, err)
		}
	})
}

func prepareHistoryDomainFixture(root, domain string, target specification.HistoryTarget) (specification.HistoryPlan, error) {
	previous := specification.Publication{
		Platform: "github", Reference: "release-40", Version: "0.3.7", SourceSHA: strings.Repeat("a", 40),
		ArtifactName: "ptsip-0.3.7.whl", ArtifactSHA256: strings.Repeat("a", 64),
	}
	current := specification.Publication{
		Platform: "github", Reference: "release-41", Version: "0.3.8", SourceSHA: strings.Repeat("b", 40),
		ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: strings.Repeat("b", 64),
	}
	verify := func(_ context.Context, requested specification.Publication) ([]specification.PublishedContract, error) {
		version, constraint := "1.0.0", "string"
		switch requested {
		case previous:
		case current:
			version, constraint = "2.0.0", "integer"
		default:
			return nil, errors.New("fixture platform has no matching published artifact")
		}
		const id = "urn:ptsip:history-fixture:contract"
		identity := "$id"
		if strings.HasPrefix(domain, "engines/") {
			identity = "contract_id"
		}
		versionField := fmt.Sprintf(`"version":%q`, version)
		if domain == "profile" {
			versionField = fmt.Sprintf(`"properties":{"ptsip":{"properties":{"version":{"const":%q}}}}`, version)
		}
		raw := []byte(fmt.Sprintf(`{%q:%q,%s,"type":%q}`, identity, id, versionField, constraint))
		return []specification.PublishedContract{{
			Key: "fixture", Domain: domain, ID: id, Version: version,
			SourcePath: "src/ptsip/fixture.json", SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: raw,
		}}, nil
	}
	return specification.PrepareHistory(context.Background(), root, previous, current, verify, map[string]specification.HistoryTarget{"fixture": target}, nil)
}

func TestSpecificationPublishedWheelContractSourceBinding(t *testing.T) {
	contract := publishedHistoryContract("plan", historyFixturePlanID, "SCH.2.00", "integer")
	member := "ptsip/schemas/plan/plan.schema.json"
	var raw bytes.Buffer
	zipWriter := zip.NewWriter(&raw)
	entry, err := zipWriter.Create(member)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := entry.Write(contract.Bytes); err != nil {
		t.Fatal(err)
	}
	if err := zipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	publication := specification.Publication{
		Platform: "pypi", Reference: "PTSIP/0.3.8", Version: "0.3.8", SourceSHA: strings.Repeat("a", 40),
		ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes())),
	}
	resource := specification.PublishedResource{
		Key: contract.Key, Domain: contract.Domain, ID: contract.ID, Version: contract.Version,
		SourcePath: contract.SourcePath, WheelPath: member,
	}
	gitBytes := contract.Bytes
	registration := []specification.PublishedResource{resource}
	verify := specification.PublishedWheelVerifier(
		func(_ context.Context, platform, reference, version, sha, name, digest string) ([]byte, error) {
			if platform != publication.Platform || reference != publication.Reference || version != publication.Version ||
				sha != publication.SourceSHA || name != publication.ArtifactName || digest != publication.ArtifactSHA256 {
				return nil, errors.New("no publication matching the coordinates")
			}
			return raw.Bytes(), nil
		},
		func(_ context.Context, sha string) ([]specification.PublishedResource, error) {
			if sha != publication.SourceSHA {
				t.Fatalf("registration read from the wrong revision: %s", sha)
			}
			return registration, nil
		},
		func(_ context.Context, sha, path string) ([]byte, error) {
			if sha != publication.SourceSHA || path != contract.SourcePath {
				t.Fatalf("source bytes read from the wrong revision or path: %s %s", sha, path)
			}
			return gitBytes, nil
		},
	)
	resources, err := verify(context.Background(), publication)
	if err != nil || len(resources) != 1 || resources[0].SHA256 != contract.SHA256 {
		t.Fatalf("published resource was not verified against source: %v, %v", resources, err)
	}
	gitBytes = bytes.Replace(contract.Bytes, []byte("integer"), []byte("boolean"), 1)
	if _, err := verify(context.Background(), publication); err == nil || !strings.Contains(err.Error(), "differs from exact source") {
		t.Fatalf("wheel resource from another source revision was admitted: %v", err)
	}
	registration[0].WheelPath = "ptsip/schemas/plan/missing.schema.json"
	if _, err := verify(context.Background(), publication); err == nil || !strings.Contains(err.Error(), "missing from published wheel") {
		t.Fatalf("missing published resource was admitted: %v", err)
	}
	registration = nil
	if got, err := verify(context.Background(), publication); got != nil || err == nil || !strings.Contains(err.Error(), "inventory is empty") {
		t.Fatalf("empty registration was reported as a verified publication: %v, %v", got, err)
	}
}

func TestSpecificationHistoryRequiresVerifierForScopedReferences(t *testing.T) {
	previous := specification.Publication{
		Platform: "pypi", Reference: "PTSIP/0.3.7", Version: "0.3.7", SourceSHA: strings.Repeat("a", 40),
		ArtifactName: "ptsip-0.3.7.whl", ArtifactSHA256: strings.Repeat("a", 64),
	}
	current := specification.Publication{
		Platform: "pypi", Reference: "PTSIP/0.3.8", Version: "0.3.8", SourceSHA: strings.Repeat("b", 40),
		ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: strings.Repeat("b", 64),
	}
	prior := publishedHistoryContract("plan", historyFixturePlanID, "SCH.1.00", "string")
	next := publishedHistoryContract("plan", historyFixturePlanID, "SCH.2.00", "integer")
	targets, err := specification.RegisteredHistoryTargets([]specification.PublishedResource{{
		Key: next.Key, Domain: next.Domain, ID: next.ID, Version: next.Version,
		SourcePath: next.SourcePath, WheelPath: strings.TrimPrefix(next.SourcePath, "src/"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, schema  string
		requiresOwner bool
	}{
		{"root fragment", `"$ref":"#/$defs/local","$defs":{"local":{"type":"integer"}}`, false},
		{"dynamic fragment", `"$dynamicRef":"#stable","$dynamicAnchor":"stable"`, true},
		{"recursive fragment", `"$recursiveRef":"#","$recursiveAnchor":true`, true},
		{"scoped fragment", `"$defs":{"scope":{"$id":"urn:fixture:scope","$ref":"#target","$anchor":"target"}}`, true},
		{"invalid reference value", `"$ref":null`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			contract := next
			contract.Bytes = []byte(fmt.Sprintf(`{"$id":%q,"version":%q,%s}`, next.ID, next.Version, tc.schema))
			contract.SHA256 = fmt.Sprintf("%x", sha256.Sum256(contract.Bytes))
			verify := func(_ context.Context, p specification.Publication) ([]specification.PublishedContract, error) {
				if p == previous {
					return []specification.PublishedContract{prior}, nil
				}
				return []specification.PublishedContract{contract}, nil
			}
			plan, err := specification.PrepareHistory(context.Background(), t.TempDir(), previous, current, verify, targets, nil)
			if tc.requiresOwner {
				if err == nil || !strings.Contains(err.Error(), "reference resolution is unverified") || len(plan.Records()) != 0 {
					t.Fatalf("scoped reference was admitted without its verifier: %v, %v", plan.Records(), err)
				}
			} else if err != nil || len(plan.Records()) != 1 {
				t.Fatalf("root internal reference was rejected: %v, %v", plan.Records(), err)
			}
		})
	}
}

func TestSpecificationRegisteredPublicationHistoryTargets(t *testing.T) {
	ctx := context.Background()
	root := repositoryRoot(t)
	git := func(args ...string) *exec.Cmd {
		return exec.CommandContext(ctx, "git", append([]string{"-C", root}, args...)...)
	}
	head, err := git("rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	revision := strings.TrimSpace(string(head))
	read := func(_ context.Context, actual, name string) ([]byte, error) {
		if actual != revision {
			t.Fatalf("publication source read at %s, expected %s", actual, revision)
		}
		return git("show", actual+":"+name).Output()
	}
	inventory, err := specification.RegisteredPublicationResources(ctx, revision, read)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory) != 12 {
		t.Fatalf("registered publication inventory has %d resources, expected 12", len(inventory))
	}
	targets, err := specification.RegisteredHistoryTargets(inventory)
	if err != nil {
		t.Fatal(err)
	}
	profile := targets["ptsip.project-profile"]
	if profile.ArchivePath != "src/ptsip/schemas/history/profile/project-profile-pp.3.00.schema.json" ||
		profile.EvidencePath != "src/ptsip/schemas/history/profile/project-profile-pp.3.00.evidence.json" {
		t.Fatalf("unexpected exact profile history mapping: %+v", profile)
	}
	contextContract := targets["engines/context"]
	if !strings.HasPrefix(contextContract.ArchivePath, "src/ptsip/schemas/history/engines/context/") || contextContract.ArchivePath == contextContract.EvidencePath {
		t.Fatalf("unexpected exact Context history mapping: %+v", contextContract)
	}
	for left, right := 0, len(inventory)-1; left < right; left, right = left+1, right-1 {
		inventory[left], inventory[right] = inventory[right], inventory[left]
	}
	if reversed, err := specification.RegisteredHistoryTargets(inventory); err != nil || !reflect.DeepEqual(reversed, targets) {
		t.Fatalf("resource order changed exact targets: %v, %v", reversed, err)
	}
	duplicate := inventory[0]
	duplicate.ID += ":another"
	duplicate.Key += "-another"
	duplicate.SourcePath = "src/ptsip/other/" + filepath.Base(duplicate.SourcePath)
	duplicate.WheelPath = strings.TrimPrefix(duplicate.SourcePath, "src/")
	if _, err := specification.RegisteredHistoryTargets(append(inventory, duplicate)); err == nil || !strings.Contains(err.Error(), "ambiguous history leaves") {
		t.Fatalf("duplicate history leaf was admitted: %v", err)
	}
	if _, err := specification.RegisteredPublicationResources(ctx, "main", read); err == nil {
		t.Fatal("movable publication revision admitted")
	}
	if _, err := specification.RegisteredPublicationResources(ctx, revision, func(ctx context.Context, revision, name string) ([]byte, error) {
		body, err := read(ctx, revision, name)
		if name == "src/ptsip/engines/context/contract.json" {
			body = append(body, '\n')
		}
		return body, err
	}); err == nil || !strings.Contains(err.Error(), "capability differs from registered evidence") {
		t.Fatalf("drift in the registered capability digest was admitted: %v", err)
	}

	// Use source-backed fixture archive bytes to exercise the verifier handoff.
	var raw bytes.Buffer
	wheel := zip.NewWriter(&raw)
	for _, resource := range inventory {
		entry, err := wheel.Create(resource.WheelPath)
		if err != nil {
			t.Fatal(err)
		}
		body, err := read(ctx, revision, resource.SourcePath)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(body); err != nil {
			t.Fatal(err)
		}
	}
	if err := wheel.Close(); err != nil {
		t.Fatal(err)
	}
	verify := specification.PublishedWheelVerifier(
		func(context.Context, string, string, string, string, string, string) ([]byte, error) {
			return raw.Bytes(), nil
		},
		func(ctx context.Context, revision string) ([]specification.PublishedResource, error) {
			return specification.RegisteredPublicationResources(ctx, revision, read)
		}, read,
	)
	fixturePublication := specification.Publication{
		Platform: "github", Reference: "fixture", Version: "0.3.8", SourceSHA: revision,
		ArtifactName: "ptsip-fixture.whl", ArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes())),
	}
	plan, err := specification.PrepareHistory(ctx, t.TempDir(), fixturePublication, fixturePublication, verify, targets, nil)
	if err != nil || len(plan.Records()) != 0 {
		t.Fatalf("unchanged registered source publication generated history: %+v, %v", plan.Records(), err)
	}
}

func TestSpecificationHistoryFileAnchorVerifier(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	previous := specification.Publication{
		Platform: "github", Reference: "fixture-previous", Version: "0.3.7", SourceSHA: strings.Repeat("a", 40),
		ArtifactName: "ptsip-previous.whl", ArtifactSHA256: strings.Repeat("a", 64),
	}
	current := specification.Publication{
		Platform: "github", Reference: "fixture-current", Version: "0.3.8", SourceSHA: strings.Repeat("b", 40),
		ArtifactName: "ptsip-current.whl", ArtifactSHA256: strings.Repeat("b", 64),
	}
	prior := publishedHistoryContract("plan", historyFixturePlanID, "SCH.1.00", "string")
	prior.SourcePath = "src/ptsip/schemas/plan/current/plan.schema.json"
	target := specification.PublishedResource{
		Key: prior.Key, Domain: prior.Domain, ID: prior.ID, Version: "SCH.2.00",
		SourcePath: prior.SourcePath, WheelPath: strings.TrimPrefix(prior.SourcePath, "src/"),
	}
	targets, err := specification.RegisteredHistoryTargets([]specification.PublishedResource{target})
	if err != nil {
		t.Fatal(err)
	}
	const unchangedPath = "src/ptsip/schemas/shared/rule.schema.json"
	const fileRef = "../../shared/rule.schema.json#stable"
	anchor := []byte(`{"$id":"urn:ptsip:test:reference","$defs":{"rule":{"$anchor":"stable","type":"string"}}}`)
	fixtureReader := func(raw []byte) specification.HistoryResourceReader {
		return func(_ context.Context, actual specification.Publication, name string) ([]byte, error) {
			if actual != current || name != unchangedPath {
				return nil, fmt.Errorf("unexpected resource coordinate %s at %s", name, actual.SourceSHA)
			}
			return raw, nil
		}
	}
	prepare := func(reference string, readHistorical specification.HistoryResourceReader, legacy specification.HistoryReferenceVerifier) (specification.HistoryPlan, error) {
		after := prior
		after.Version = target.Version
		after.Bytes = []byte(fmt.Sprintf(`{"$id":%q,"version":%q,"$ref":%q}`, after.ID, after.Version, reference))
		after.SHA256 = fmt.Sprintf("%x", sha256.Sum256(after.Bytes))
		return specification.PrepareHistory(ctx, root, previous, current,
			func(_ context.Context, p specification.Publication) ([]specification.PublishedContract, error) {
				if p == previous {
					return []specification.PublishedContract{prior}, nil
				}
				return []specification.PublishedContract{after}, nil
			}, targets, specification.FileAnchorHistoryVerifier(fixtureReader(anchor), readHistorical, legacy))
	}
	plan, err := prepare(fileRef, fixtureReader(anchor), nil)
	if err != nil || len(plan.Records()) != 1 || plan.Records()[0].ArchivePath != targets["plan"].ArchivePath {
		t.Fatalf("same exact historical file and anchor were rejected: %v, %v", plan.Records(), err)
	}
	if _, err := os.Stat(filepath.Join(root, "src")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("reference verification wrote official history during preparation")
	}
	for _, tc := range []struct {
		name, ref, diagnostic string
		reader                specification.HistoryResourceReader
	}{
		{"different file", "./rule.schema.json#stable", "resolves to different files", fixtureReader(anchor)},
		{"missing anchor", "../../shared/rule.schema.json#missing", "resolve exact anchor", fixtureReader(anchor)},
		{"different target bytes", fileRef, "changed between publication and history", fixtureReader(bytes.Replace(anchor, []byte(`"string"`), []byte(`"integer"`), 1))},
		{"missing history target", fileRef, "read historical reference target", func(context.Context, specification.Publication, string) ([]byte, error) {
			return nil, os.ErrNotExist
		}},
		{"outside repository", "../../../../../../outside.schema.json#stable", "escapes the repository view", fixtureReader(anchor)},
		{"unresolved owner route", "urn:ptsip:test:reference#stable", "requiring an owner resolver", fixtureReader(anchor)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := prepare(tc.ref, tc.reader, nil); err == nil || !strings.Contains(err.Error(), tc.diagnostic) {
				t.Fatalf("expected %q: %v", tc.diagnostic, err)
			}
		})
	}
	legacyChecked := false
	if _, err := prepare("urn:ptsip:test:reference#stable", fixtureReader(anchor), func(_ context.Context, record specification.HistoryRecord, _, _ []byte) error {
		legacyChecked = record.Publication == current && record.OriginalID == target.ID
		return nil
	}); err != nil || !legacyChecked {
		t.Fatalf("registered owner resolution was not exercised: %v", err)
	}
}

func TestSpecificationPublishedWheelContractSourceBindingInventory(t *testing.T) {
	type fixture struct {
		resource specification.PublishedResource
		body     []byte
	}
	schema := func(key, id string) fixture {
		c := publishedHistoryContract(key, id, "SCH.2.00", "integer")
		return fixture{specification.PublishedResource{Key: c.Key, Domain: c.Domain, ID: c.ID, Version: c.Version, SourcePath: c.SourcePath, WheelPath: strings.TrimPrefix(c.SourcePath, "src/")}, c.Bytes}
	}
	primary := schema("plan", historyFixturePlanID)
	other := schema("other", "urn:ptsip:contract:plan:other")
	profile := fixture{specification.PublishedResource{Key: "profile", Domain: "profile", ID: "urn:ptsip:fixture:profile", Version: "pp.3.00", SourcePath: "src/ptsip/schemas/storage/profile/fixture.schema.json", WheelPath: "ptsip/schemas/storage/profile/fixture.schema.json"}, []byte(`{"$id":"urn:ptsip:fixture:profile","properties":{"ptsip":{"properties":{"version":{"const":"pp.3.00"}}}}}`)}
	engine := fixture{specification.PublishedResource{Key: "engines/validation", Domain: "engines/validation", ID: "urn:ptsip:fixture:validation", Version: "4.5.0", SourcePath: "src/ptsip/engines/validation/contract.json", WheelPath: "ptsip/engines/validation/contract.json"}, []byte(`{"contract_id":"urn:ptsip:fixture:validation","version":"4.5.0"}`)}
	badID := primary
	badID.resource.ID = "urn:ptsip:contract:plan:wrong"
	badVersion := primary
	badVersion.resource.Version = "SCH.1.00"
	malformed := primary
	malformed.body = []byte(`{"$id":`)
	duplicateKey := other
	duplicateKey.resource.Key = primary.resource.Key
	duplicateID := schema("other", primary.resource.ID)
	badProfile := profile
	badProfile.resource.Version = "pp.2.00"
	badEngine := engine
	badEngine.resource.ID = "urn:ptsip:fixture:other-engine"
	emptyEngine := engine
	emptyEngine.resource.Version = ""
	emptyEngine.body = []byte(`{"contract_id":"urn:ptsip:fixture:validation","version":""}`)
	cases := []struct {
		name     string
		fixtures []fixture
		reject   bool
	}{
		{"valid_schema_profile_engine", []fixture{primary, other, profile, engine}, false},
		{"wrong_registered_id", []fixture{badID}, true},
		{"wrong_registered_version", []fixture{badVersion}, true},
		{"malformed_matching_json", []fixture{malformed}, true},
		{"duplicate_key_distinct_members", []fixture{primary, duplicateKey}, true},
		{"duplicate_identity_distinct_members", []fixture{primary, duplicateID}, true},
		{"wrong_profile_version", []fixture{badProfile}, true},
		{"wrong_engine_identity", []fixture{badEngine}, true},
		{"valid_engine_version", []fixture{engine}, false},
		{"empty_engine_version", []fixture{emptyEngine}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var raw bytes.Buffer
			zw := zip.NewWriter(&raw)
			sourceBytes := map[string][]byte{}
			resources := make([]specification.PublishedResource, 0, len(tc.fixtures))
			for _, f := range tc.fixtures {
				if _, exists := sourceBytes[f.resource.SourcePath]; exists {
					t.Fatal("fixture source paths must be distinct")
				}
				sourceBytes[f.resource.SourcePath] = f.body
				resources = append(resources, f.resource)
				w, err := zw.Create(f.resource.WheelPath)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = w.Write(f.body); err != nil {
					t.Fatal(err)
				}
			}
			if err := zw.Close(); err != nil {
				t.Fatal(err)
			}
			p := specification.Publication{Platform: "pypi", Reference: "PTSIP/0.3.8", Version: "0.3.8", SourceSHA: strings.Repeat("a", 40), ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: fmt.Sprintf("%x", sha256.Sum256(raw.Bytes()))}
			verify := specification.PublishedWheelVerifier(
				func(_ context.Context, platform, reference, version, sha, name, digest string) ([]byte, error) {
					if platform != p.Platform || reference != p.Reference || version != p.Version || sha != p.SourceSHA || name != p.ArtifactName || digest != p.ArtifactSHA256 {
						return nil, errors.New("wrong publication coordinates")
					}
					return raw.Bytes(), nil
				},
				func(_ context.Context, sha string) ([]specification.PublishedResource, error) {
					if sha != p.SourceSHA {
						t.Fatalf("wrong registration revision: %s", sha)
					}
					return resources, nil
				},
				func(_ context.Context, sha, path string) ([]byte, error) {
					if sha != p.SourceSHA {
						t.Fatalf("wrong source revision: %s", sha)
					}
					body, ok := sourceBytes[path]
					if !ok {
						return nil, fmt.Errorf("unexpected source path: %s", path)
					}
					return body, nil
				},
			)
			got, err := verify(context.Background(), p)
			if tc.reject {
				if err == nil || got != nil {
					t.Fatalf("invalid published inventory admitted: count=%d error=%v", len(got), err)
				}
				if tc.name == "empty_engine_version" && err.Error() != "invalid published contract evidence for "+emptyEngine.resource.Key {
					t.Fatalf("empty engine version rejected for an unrelated reason: %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("valid inventory rejected: %v", err)
			}
			want := make([]specification.PublishedContract, 0, len(tc.fixtures))
			for _, f := range tc.fixtures {
				r := f.resource
				want = append(want, specification.PublishedContract{Key: r.Key, Domain: r.Domain, ID: r.ID, Version: r.Version, SourcePath: r.SourcePath, SHA256: fmt.Sprintf("%x", sha256.Sum256(f.body)), Bytes: f.body})
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("verified inventory differs: got=%+v want=%+v", got, want)
			}
		})
	}
}

func TestSpecificationHistoryEngineVersionInventory(t *testing.T) {
	previous := specification.Publication{
		Platform: "github", Reference: "release-40", Version: "0.3.7", SourceSHA: strings.Repeat("a", 40),
		ArtifactName: "ptsip-0.3.7.whl", ArtifactSHA256: strings.Repeat("a", 64),
	}
	current := specification.Publication{
		Platform: "github", Reference: "release-41", Version: "0.3.8", SourceSHA: strings.Repeat("b", 40),
		ArtifactName: "ptsip-0.3.8.whl", ArtifactSHA256: strings.Repeat("b", 64),
	}
	engine := func(version string) specification.PublishedContract {
		const id = "urn:ptsip:fixture:validation"
		raw := []byte(fmt.Sprintf(`{"contract_id":%q,"version":%q}`, id, version))
		return specification.PublishedContract{
			Key: "engines/validation", Domain: "engines/validation", ID: id, Version: version,
			SourcePath: "src/ptsip/engines/validation/contract.json",
			SHA256:     fmt.Sprintf("%x", sha256.Sum256(raw)), Bytes: raw,
		}
	}
	baseline := publishedHistoryContract("plan", historyFixturePlanID, "SCH.2.00", "integer")
	valid, empty := engine("4.5.0"), engine("")
	targets, err := specification.RegisteredHistoryTargets([]specification.PublishedResource{{
		Key: valid.Key, Domain: valid.Domain, ID: valid.ID, Version: valid.Version,
		SourcePath: valid.SourcePath, WheelPath: strings.TrimPrefix(valid.SourcePath, "src/"),
	}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name           string
		prior, current []specification.PublishedContract
		reject         bool
		records        int
	}{
		{"empty_current_new_key", []specification.PublishedContract{baseline}, []specification.PublishedContract{baseline, empty}, true, 0},
		{"empty_prior_removed_key", []specification.PublishedContract{baseline, empty}, []specification.PublishedContract{baseline}, true, 0},
		{"valid_current_new_key", []specification.PublishedContract{baseline}, []specification.PublishedContract{baseline, valid}, false, 0},
		{"valid_prior_removed_key", []specification.PublishedContract{baseline, valid}, []specification.PublishedContract{baseline}, false, 0},
		{"valid_changed_engine", []specification.PublishedContract{baseline, engine("4.4.0")}, []specification.PublishedContract{baseline, valid}, false, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			verify := func(_ context.Context, requested specification.Publication) ([]specification.PublishedContract, error) {
				switch requested {
				case previous:
					return tc.prior, nil
				case current:
					return tc.current, nil
				default:
					return nil, errors.New("unexpected publication")
				}
			}
			plan, err := specification.PrepareHistory(context.Background(), root, previous, current, verify, targets, nil)
			records := plan.Records()
			if tc.reject {
				if err == nil || err.Error() != "invalid published contract evidence for "+empty.Key || len(records) != 0 {
					t.Fatalf("empty engine inventory not rejected at validation boundary: records=%v error=%v", records, err)
				}
			} else {
				if err != nil || len(records) != tc.records {
					t.Fatalf("valid engine inventory rejected: records=%v error=%v", records, err)
				}
				if tc.records == 1 && (records[0].OriginalID != valid.ID || records[0].Version != valid.Version || records[0].OriginalSHA != valid.SHA256) {
					t.Fatalf("engine archive provenance differs: %+v", records[0])
				}
			}
			if _, err := os.Stat(filepath.Join(root, "src")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("History preparation was not read-only: %v", err)
			}
		})
	}
}
