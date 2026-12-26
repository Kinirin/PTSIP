package specification

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"path"
	"reflect"
	"regexp"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

// HistoricalComparison is a read-only item judgment. UNRESOLVED is not PASS,
// and only a proven irrecoverable comparison can be removed from 0.3.8's
// prerequisite. The selector and evidence digests remain part of the report.
type HistoricalComparison struct {
	Key, Domain, CurrentID, CurrentVersion, CurrentPath, CurrentSHA string
	PreviousID, PreviousVersion, PreviousPath, PreviousSHA          string
	Status, Reason                                                  string
	Deferred                                                        bool
	SourceMatches, ArtifactMatches                                  []string
	Lineage                                                         *HistoricalLineageEvidence
}
type HistoricalComparisonReport struct {
	Previous, Candidate                      Publication
	SourceInventorySHA, ArtifactInventorySHA string
	SourceFiles, ArtifactFiles               int
	Items                                    []HistoricalComparison
	ComparisonReady                          bool
	HistoryReady                             bool
	HistoryBlocker                           string
	prepared                                 HistoryPlan
	PublicationAuthorized                    bool
}

// HistoricalSourceInventory is owned by the authenticated exact-revision
// source reader. It enumerates the complete tracked source tree, not a working
// directory or a selective list of matching files.
type HistoricalSourceInventory func(context.Context, string) ([]string, error)

// Assess038HistoricalComparisons verifies the previous actual Wheel through
// the supplied trusted observation, and the current candidate bytes separately.
// It cannot create History or grant publication authority. The old legacy
// registry, engine index and current product catalog own comparison mapping.
func Assess038HistoricalComparisons(ctx context.Context, root string, previous, candidate Publication, observe wheelObservation,
	currentBytes []byte, readSource revisionReader, listSource HistoricalSourceInventory) (HistoricalComparisonReport, error) {
	report := HistoricalComparisonReport{Previous: previous, Candidate: candidate}
	if observe == nil || readSource == nil || listSource == nil ||
		!validPublication(previous) || !validPublication(candidate) || previous.Platform != candidate.Platform ||
		candidate.Version != "0.3.8" || !regexp.MustCompile(`^0\.3\.8b[0-9]+$`).MatchString(previous.Version) ||
		previous.SourceSHA == candidate.SourceSHA || !strings.HasSuffix(previous.ArtifactName, ".whl") {
		return report, fmt.Errorf("exact 0.3.8 candidate and prior actual prerelease Wheel required")
	}
	// Never infer deferral from a caller flag or from a missing VERSION alone.
	policy, err := readSource(ctx, candidate.SourceSHA, "src/policy/CNTR/SFP-CNTR-0009.yaml")
	if err != nil {
		return report, err
	}
	doc, err := source.Decode(policy)
	if err != nil {
		return report, err
	}
	var approved bool
	for _, raw := range source.Array(source.Object(doc["Policy_Content"])["items"]) {
		item := source.Object(raw)
		if item["id"] != "SRC-0006" {
			continue
		}
		v := source.Object(item["value"])
		d := source.Object(source.Object(v["schema_publication_history_20261124"])["limited_historical_comparison_deferral_20261227"])
		approved = v["id"] == "SFP-CNTR-0009/R-02" && d["package_version"] == "0.3.8" &&
			d["scope"] == "PROVEN_IRRECOVERABLE_PRE_0_3_8_PUBLISHED_CONTRACT_COMPARISON_ONLY" &&
			d["irrecoverability_evidence"] == "REQUIRED_AND_PRESERVED" &&
			d["affected_unresolved_comparison_as_release_prerequisite"] == false &&
			d["affected_comparison_and_history_generation_judgment"] == "UNRESOLVED" &&
			d["exact_recoverable_comparison"] == "REQUIRED" && d["current_required_verification"] == "PRESERVED"
	}
	if !approved || source.Object(doc["Policy_Identity"])["id"] != "SFP-CNTR-0009" ||
		source.Object(doc["Policy_Lifecycle"])["status"] != "APPROVED.Default" {
		return report, fmt.Errorf("effective bounded R05 approval not established")
	}
	priorBytes, err := observe(ctx, previous.Platform, previous.Reference, previous.Version, previous.SourceSHA, previous.ArtifactName, previous.ArtifactSHA256)
	if err != nil {
		return report, fmt.Errorf("prior actual publication: %w", err)
	}
	prior, err := historyArchive(previous, priorBytes)
	if err != nil {
		return report, err
	}
	current, err := historyArchive(candidate, currentBytes)
	if err != nil {
		return report, err
	}
	// Legacy composition is evidence only of the artifact's source coordinate,
	// not an operational release contract. It must match this actual Wheel.
	c, err := readWheelContract(prior["ptsip/package-composition.json"])
	if err != nil {
		return report, err
	}
	v, err := jsondoc.Decode(c)
	if err != nil || source.Object(v)["source_sha"] != previous.SourceSHA {
		return report, fmt.Errorf("prior Wheel source composition differs")
	}
	readPrior := func(name string) ([]byte, error) {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !source.Relative(name) || !strings.HasPrefix(name, "src/ptsip/") {
			return nil, fmt.Errorf("invalid historical source mapping")
		}
		b, err := readWheelContract(prior[strings.TrimPrefix(name, "src/")])
		if err != nil {
			return nil, err
		}
		exact, err := readSource(ctx, previous.SourceSHA, name)
		if err != nil || !bytes.Equal(b, exact) {
			return nil, fmt.Errorf("prior published resource differs from exact Git source: %s", name)
		}
		return b, nil
	}
	resources, err := RegisteredPublicationResources(ctx, candidate.SourceSHA, readSource)
	if err != nil {
		return report, err
	}
	currentContracts := make(map[string]PublishedContract, len(resources))
	for _, r := range resources {
		member := r.WheelPath
		if strings.HasSuffix(candidate.ArtifactName, ".zip") {
			member = strings.TrimSuffix(candidate.ArtifactName, ".zip") + "/" + member
		}
		body, err := readWheelContract(current[member])
		if err != nil {
			return report, fmt.Errorf("mandatory current resource %s: %w", r.Key, err)
		}
		exact, err := readSource(ctx, candidate.SourceSHA, r.SourcePath)
		if err != nil || !bytes.Equal(body, exact) {
			return report, fmt.Errorf("mandatory current resource differs: %s", r.Key)
		}
		c := PublishedContract{Key: r.Key, Domain: r.Domain, ID: r.ID, Version: r.Version, SourcePath: r.SourcePath, SHA256: digestHistory(body), Bytes: body}
		if _, err := validatePublishedContracts([]PublishedContract{c}); err != nil {
			return report, err
		}
		currentContracts[r.Key] = c
	}
	// Recover official engine registrations from the actual old index/manifest,
	// not from current layout, version metadata, or a matching file name.
	var oldIndex struct {
		Schema    string                   `json:"schema_version"`
		Authority string                   `json:"authority_role"`
		Entries   []publicationEngineEntry `json:"official_engine_entries"`
	}
	if err := readPublicationJSON(readPrior, "src/ptsip/engines/index.json", &oldIndex); err != nil {
		return report, err
	}
	if oldIndex.Schema != "ptsip-official-engine-index/v1" || oldIndex.Authority != "REGISTERED_OFFICIAL_ENGINE_CONTRACT_ROUTE" {
		return report, fmt.Errorf("prior engine index is not authoritative")
	}
	oldEngines := map[string]publicationEngineEntry{}
	for _, e := range oldIndex.Entries {
		key := "engines/" + strings.ToLower(e.Kind)
		if oldEngines[key].ID != "" {
			return report, fmt.Errorf("ambiguous prior engine registration")
		}
		oldEngines[key] = e
	}
	// The old profile registry has an explicit CURRENT registration. The current
	// catalog has named historical profile identities. Join both, never select
	// the highest file name or another release as a substitute.
	profileRegistry, err := readPrior("src/ptsip/specdata/project-profile-contracts.yaml")
	if err != nil {
		return report, err
	}
	profile, err := source.Decode(profileRegistry)
	if err != nil {
		return report, err
	}
	if profile["schema_version"] != "ptsip-project-profile-contract-registry/v1" || profile["authority"] != "PTSIP_PROJECT_PROFILE_CONTRACT_IDENTITY" {
		return report, fmt.Errorf("prior Profile registry not authoritative")
	}
	profileVersion := source.String(profile["current"])
	var profilePath string
	for _, x := range source.Array(profile["contracts"]) {
		q := source.Object(x)
		if q["lifecycle"] == "CURRENT" {
			if profilePath != "" || q["version"] != profileVersion {
				return report, fmt.Errorf("ambiguous prior current Profile")
			}
			s := source.String(q["schema"])
			if !source.Relative(s) || !strings.HasPrefix(s, "schemas/") {
				return report, fmt.Errorf("prior Profile route invalid")
			}
			profilePath = s
		}
	}
	if profilePath == "" {
		return report, fmt.Errorf("prior current Profile absent")
	}
	catalogBytes, err := readSource(ctx, candidate.SourceSHA, "src/ptsip/schemas/config.json")
	if err != nil {
		return report, err
	}
	catalogObj, err := jsondoc.Decode(catalogBytes)
	if err != nil {
		return report, err
	}
	profileCatalog := source.Object(source.Object(source.Object(source.Object(catalogObj)["storage"])["profile"]))
	// Exhaustive actual prior package and tracked source metadata identity
	// search supplies attributable absence evidence per specific current item.
	// Any matching identifier that is not resolved by an owner route blocks.
	paths, err := listSource(ctx, previous.SourceSHA)
	if err != nil {
		return report, err
	}
	if len(paths) == 0 || len(paths) > 20000 {
		return report, fmt.Errorf("prior source inventory unavailable")
	}
	sourceMatches, artifactMatches := map[string][]string{}, map[string][]string{}
	sourceDigests, artifactDigests := map[string]string{}, map[string]string{}
	slices.Sort(paths)
	sh := sha256.New()
	seen := map[string]bool{}
	scannable := func(n string) bool {
		return strings.HasSuffix(n, ".json") || strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, ".yml") || strings.HasSuffix(n, ".toml")
	}
	check := func(b []byte, n string, m map[string][]string) {
		// Include decoded strings, so JSON escape spelling cannot hide a
		// potential legacy identity. Unrelated non-JSON metadata is also
		// searched as original bytes.
		stringsFound := map[string]bool{}
		if strings.HasSuffix(n, ".json") {
			if v, e := jsondoc.Decode(b); e == nil {
				var walk func(any)
				walk = func(v any) {
					switch x := v.(type) {
					case string:
						stringsFound[x] = true
					case map[string]any:
						for k, y := range x {
							stringsFound[k] = true
							walk(y)
						}
					case []any:
						for _, y := range x {
							walk(y)
						}
					}
				}
				walk(v)
			}
		}
		if bytes.Contains(b, []byte(legacy038PlanID)) || stringsFound[legacy038PlanID] {
			m["legacy-plan-owner-identity"] = append(m["legacy-plan-owner-identity"], n)
		}
		for k, c := range currentContracts {
			if bytes.Contains(b, []byte(c.ID)) || stringsFound[c.ID] {
				m[k] = append(m[k], n)
			}
		}
	}
	for _, n := range paths {
		if err := ctx.Err(); err != nil {
			return report, err
		}
		if n == "" || path.IsAbs(n) || path.Clean(n) != n || strings.HasPrefix(n, "../") || strings.ContainsAny(n, "\\:\x00\r\n") || seen[n] {
			return report, fmt.Errorf("invalid prior tracked source inventory")
		}
		seen[n] = true
		if !scannable(n) {
			continue
		}
		b, err := readSource(ctx, previous.SourceSHA, n)
		if err != nil {
			return report, fmt.Errorf("incomplete prior source identity search: %s", n)
		}
		if len(b) > source.MaxBytes {
			return report, fmt.Errorf("prior source metadata exceeds bound: %s", n)
		}
		sourceDigests[n] = digestHistory(b)
		fmt.Fprintf(sh, "%s\x00%s\n", n, sourceDigests[n])
		report.SourceFiles++
		check(b, n, sourceMatches)
	}
	names := make([]string, 0, len(prior))
	for n := range prior {
		names = append(names, n)
	}
	slices.Sort(names)
	ah := sha256.New()
	for _, n := range names {
		if !scannable(n) {
			continue
		}
		b, err := readWheelContract(prior[n])
		if err != nil {
			return report, fmt.Errorf("incomplete prior artifact identity search: %s", n)
		}
		artifactDigests[n] = digestHistory(b)
		fmt.Fprintf(ah, "%s\x00%s\n", n, artifactDigests[n])
		report.ArtifactFiles++
		check(b, n, artifactMatches)
	}
	if report.SourceFiles == 0 || report.ArtifactFiles == 0 {
		return report, fmt.Errorf("empty prior metadata inventory")
	}
	report.SourceInventorySHA = fmt.Sprintf("%x", sh.Sum(nil))
	report.ArtifactInventorySHA = fmt.Sprintf("%x", ah.Sum(nil))
	report.ComparisonReady = true
	root, err = canonicalRoot(root)
	if err != nil {
		return report, err
	}
	targets, err := RegisteredHistoryTargets(resources)
	if err != nil {
		return report, err
	}
	plan := HistoryPlan{root: root}
	lineageOwner, lineageOwnerErr := read038Owner(ctx, candidate.SourceSHA, readSource)
	for _, r := range resources {
		c := currentContracts[r.Key]
		item := HistoricalComparison{Key: c.Key, Domain: c.Domain, CurrentID: c.ID, CurrentVersion: c.Version, CurrentPath: c.SourcePath, CurrentSHA: c.SHA256, SourceMatches: sourceMatches[c.Key], ArtifactMatches: artifactMatches[c.Key]}
		var oldRaw []byte
		var oldID, oldVersion, oldPath string
		switch {
		case strings.HasPrefix(c.Domain, "engines/"):
			e := oldEngines[c.Domain]
			if e.ID == "" || e.Capability != c.ID {
				return report, fmt.Errorf("prior registered engine mapping unresolved: %s", c.Key)
			}
			member, err := registeredPublicationCapability(c.Domain, e, readPrior)
			if err != nil {
				return report, err
			}
			oldRaw, err = readPrior(member.SourcePath)
			if err != nil {
				return report, err
			}
			oldID, oldVersion, oldPath = member.ID, member.Version, member.SourcePath
		case c.Domain == "profile":
			// The current catalog supplies the old identity; old CURRENT supplies
			// the actual version and old path. Verify both source and packaged mirror.
			registered := source.Object(profileCatalog["ptsip.project-profile."+profileVersion])
			oldID = source.String(registered["$id"])
			if oldID == "" || registered["version"] != profileVersion {
				return report, fmt.Errorf("exact prior Profile lineage unresolved")
			}
			oldVersion, oldPath = profileVersion, profilePath
			oldRaw, err = readSource(ctx, previous.SourceSHA, profilePath)
			if err != nil {
				return report, err
			}
			mirror, err := readPrior("src/ptsip/specdata/" + path.Base(profilePath))
			if err != nil || !bytes.Equal(oldRaw, mirror) {
				return report, fmt.Errorf("prior Profile source and published mirror differ")
			}
		default:
			item.Status = "UNRESOLVED"
			if lineageOwnerErr != nil {
				item.Reason = "historical lineage owner evidence unavailable: " + lineageOwnerErr.Error()
				report.ComparisonReady = false
			} else if (c.Domain != "plan" && c.Domain != "policy" && c.Domain != "rbac") || seen["src/VERSION"] || seen["src/ptsip/schemas/config.json"] || seen[c.SourcePath] || len(item.SourceMatches) > 0 || len(item.ArtifactMatches) > 0 || prior[r.WheelPath] != nil {
				item.Reason = "prior exact mapping may be recoverable; no deferral authorized"
				report.ComparisonReady = false
			} else {
				lineage, recovered, e := resolve038OwnerLineage(ctx, lineageOwner, c, previous, readSource, prior, seen, sourceDigests, artifactDigests, sourceMatches["legacy-plan-owner-identity"], artifactMatches["legacy-plan-owner-identity"])
				item.Lineage = &lineage
				if e != nil {
					item.Reason = "historical owner resolution incomplete: " + e.Error()
					report.ComparisonReady = false
				} else if recovered != nil {
					oldRaw, oldID, oldVersion, oldPath = recovered, lineage.MappedPredecessorID, lineage.MappedPredecessorVersion, lineage.MappedPredecessorPath
				} else {
					item.Deferred = true
					item.Reason = "exact registered predecessor unavailable after explicit owner lineage and prior published/source evidence resolution; future recovery retained"
				}
			}
			if oldRaw == nil {
				report.Items = append(report.Items, item)
				continue
			}
		}
		old := PublishedContract{Key: c.Key, Domain: c.Domain, ID: oldID, Version: oldVersion, SourcePath: oldPath, SHA256: digestHistory(oldRaw), Bytes: oldRaw}
		if _, err := validatePublishedContracts([]PublishedContract{old}); err != nil {
			return report, err
		}
		item.PreviousID, item.PreviousVersion, item.PreviousPath, item.PreviousSHA = old.ID, old.Version, old.SourcePath, old.SHA256
		a, _ := jsondoc.Decode(old.Bytes)
		b, _ := jsondoc.Decode(c.Bytes)
		if reflect.DeepEqual(a, b) {
			item.Status = "UNCHANGED"
		} else if old.Version == c.Version {
			item.Status = "UNRESOLVED"
			item.Reason = "same published version has changed semantics"
			report.ComparisonReady = false
		} else {
			item.Status = "CHANGED"
			// Candidate-only archive/reference and immutable-path preflight.
			// No archive record escapes this read-only readiness report.
			entry, e := prepareArchive(ctx, candidate, c, targets[c.Key], source.Object(b), FileAnchorHistoryVerifier(nil, nil, nil))
			if e != nil {
				report.HistoryBlocker = e.Error()
			} else {
				plan.entries = append(plan.entries, entry)
			}
		}
		report.Items = append(report.Items, item)
	}
	if report.ComparisonReady && report.HistoryBlocker == "" {
		if _, e := plan.preflight(); e != nil {
			report.HistoryBlocker = e.Error()
		} else {
			report.HistoryReady = true
			report.prepared = plan
		}
	}
	return report, nil
}

// Prepare038PublishedHistory re-observes actual current publication before
// yielding the existing immutable HistoryPlan. Dry-run evidence can never
// invoke Materialize through Assess038HistoricalComparisons.
func Prepare038PublishedHistory(ctx context.Context, root string, previous, current Publication, observePrevious, observeCurrent wheelObservation, readSource revisionReader, listSource HistoricalSourceInventory) (HistoryPlan, HistoricalComparisonReport, error) {
	if observeCurrent == nil {
		return HistoryPlan{}, HistoricalComparisonReport{}, fmt.Errorf("actual current publication observer required")
	}
	raw, err := observeCurrent(ctx, current.Platform, current.Reference, current.Version, current.SourceSHA, current.ArtifactName, current.ArtifactSHA256)
	if err != nil {
		return HistoryPlan{}, HistoricalComparisonReport{}, err
	}
	report, err := Assess038HistoricalComparisons(ctx, root, previous, current, observePrevious, raw, readSource, listSource)
	if err != nil {
		return HistoryPlan{}, report, err
	}
	if !report.HistoryReady {
		return HistoryPlan{}, report, fmt.Errorf("current History preparation unresolved: %s", report.HistoryBlocker)
	}
	return report.prepared, report, nil
}

func historyArchive(p Publication, raw []byte) (map[string]*zip.File, error) {
	if len(raw) == 0 || len(raw) > 128<<20 || digestHistory(raw) != p.ArtifactSHA256 {
		return nil, fmt.Errorf("exact artifact bytes differ")
	}
	z, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return nil, err
	}
	m := map[string]*zip.File{}
	for _, f := range z.File {
		n := strings.TrimSuffix(f.Name, "/")
		if !source.Relative(n) || path.Clean(n) != n || strings.Contains(n, "\\") || m[f.Name] != nil {
			return nil, fmt.Errorf("invalid or duplicate archive member: %s", f.Name)
		}
		m[f.Name] = f
	}
	return m, nil
}
