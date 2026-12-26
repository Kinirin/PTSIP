package releasecontroller

import (
	"encoding/json"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/verification/releasenote"
	releaseversion "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/version"
)

type IndependentPresentation struct {
	Source                string `json:"source_sha"`
	Version               string `json:"version"`
	Title                 string `json:"title"`
	Body                  string `json:"body"`
	PublicationAuthorized bool   `json:"publication_authorized"`
}

// PrepareIndependentPresentation uses the registered source-composition and
// note routes. It does not construct a synthetic PublishedComponent/Snapshot,
// consult the legacy publication registry, or claim a published version.
func PrepareIndependentPresentation(root, source, version string) (IndependentPresentation, error) {
	out := IndependentPresentation{Source: source, Version: version}
	fail := func(err error) (IndependentPresentation, error) { return out, err }
	if !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(source) {
		return fail(fmt.Errorf("exact source required"))
	}
	dirty, e := Run(root, "git", "status", "--porcelain", "--untracked-files=all")
	if e != nil || len(dirty) > 0 {
		return fail(fmt.Errorf("clean exact source checkout required"))
	}
	s, e := ReleaseRequest(root, "PTSIP_PACKAGE", "", "")
	if e != nil || s.SourceSHA != source || s.PackageBase != version {
		return fail(fmt.Errorf("registered package selection differs: %v", e))
	}
	c, e := ReadContract(root)
	if e != nil {
		return fail(e)
	}
	read := func(ref string) ([]byte, error) {
		if _, err := SafePath(root, ref); err != nil {
			return nil, err
		}
		return Run(root, "git", "show", source+":"+ref)
	}
	raw, e := read(PresentationPath)
	if e != nil {
		return fail(e)
	}
	var contract Presentation
	if json.Unmarshal(raw, &contract) != nil || contract.Schema != "ptsip-release-presentation/v1" || contract.Title != "PTSIP_Package {package_version}" || strings.Join(contract.Sections, ",") != "PTSIP Release,PTSIP Tool,Project Profile,PTSIP Engine" || strings.Join(contract.IdentityOrder, ",") != "PTSIP_Package,PTSIP_Tool,Project Profile,Engine" {
		return fail(fmt.Errorf("registered presentation differs"))
	}
	noteBody := func(ref, kind, component, ver string) (string, error) {
		raw, e := read(ref)
		if e != nil {
			return "", e
		}
		n, body, e := releasenote.DecodeMetadata(raw)
		if e != nil || n.Schema != "ptsip-release-note/v1" || n.Language != "en" || n.Kind != kind || n.Change.Component != component || n.Change.Version != ver || n.Change.Previous == ver || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(n.Head) || !regexp.MustCompile("^[0-9a-f]{40}$").MatchString(n.Base) {
			return "", fmt.Errorf("registered note identity differs: %s", ref)
		}
		if _, e = Run(root, "git", "merge-base", "--is-ancestor", n.Base, n.Head); e != nil {
			return "", e
		}
		if _, e = Run(root, "git", "merge-base", "--is-ancestor", n.Head, source); e != nil {
			return "", e
		}
		exact, e := Run(root, "git", "show", n.Head+":src/VERSION")
		if e != nil || Digest(exact) != n.Digest {
			return "", fmt.Errorf("note version provenance differs: %s", ref)
		}
		prior, e := releaseversion.VersionsAtCommit(root, n.Base)
		if e != nil || prior[component] != n.Change.Previous {
			return "", fmt.Errorf("note previous version differs: %s", ref)
		}
		current, e := releaseversion.VersionsAtCommit(root, n.Head)
		if e != nil || current[component] != ver {
			return "", fmt.Errorf("note current version differs: %s", ref)
		}
		text := strings.ReplaceAll(string(body), "\r\n", "\n")
		// Archive-relative documentation links are not correct on the GitHub
		// release surface. Resolve only the note's typed registered links and
		// preserve their exact original source reference if no longer current.
		for _, link := range n.Documentation {
			if _, e = SafePath(root, link.Path); e != nil {
				return "", e
			}
			rev := source
			if _, e = read(link.Path); e != nil {
				rev = n.Head
				if _, e = Run(root, "git", "show", rev+":"+link.Path); e != nil {
					return "", fmt.Errorf("note reference unavailable: %s", link.Path)
				}
			}
			relative, e := filepath.Rel(filepath.Dir(filepath.FromSlash(ref)), filepath.FromSlash(link.Path))
			if e != nil {
				return "", e
			}
			from := "[" + link.Title + "](" + filepath.ToSlash(relative) + ")"
			if strings.Count(text, from) != 1 {
				return "", fmt.Errorf("note link does not match typed source: %s", ref)
			}
			parts := strings.Split(link.Path, "/")
			for i := range parts {
				parts[i] = url.PathEscape(parts[i])
			}
			to := "[" + link.Title + "](https://github.com/Kinirin/PTSIP/blob/" + rev + "/" + strings.Join(parts, "/") + ")"
			text = strings.Replace(text, from, to, 1)
		}
		if !strings.HasPrefix(text, "# ") {
			return "", fmt.Errorf("note body missing: %s", ref)
		}
		return strings.TrimSpace(strings.SplitN(text, "\n", 2)[1]), nil
	}
	component := map[string]Component{}
	for _, x := range s.Components {
		component[x.ID] = x
	}
	tool, profile := component["tool"], component["profiles"]
	if tool.ID == "" || profile.ID == "" {
		return fail(fmt.Errorf("complete selected identities missing"))
	}
	identity := fmt.Sprintf("PTSIP_Package: %s\nPTSIP_Tool: %s\nProject Profile: %s\nEngine:\n", version, tool.Version, profile.Version)
	for _, x := range s.Components {
		if x.Kind == "engine" {
			identity += fmt.Sprintf("  %s: %s\n", strings.ToUpper(x.ID[:1])+x.ID[1:], x.Version)
		}
	}
	packageRoute := strings.ReplaceAll(c.Notes["package"], "{version}", version)
	pkg, e := noteBody(packageRoute, "package", "package", version)
	if e != nil {
		return fail(e)
	}
	body := "# " + contract.Sections[0] + "\n\n```yaml\n" + identity + "```\n\n" + pkg + "\n\n"
	for _, x := range []Component{tool, profile} {
		section, kind := contract.Sections[1], "tool"
		if x.ID == "profiles" {
			section, kind = contract.Sections[2]+" "+x.Version, "profile"
		}
		note, e := noteBody(x.Note, kind, kind, x.Version)
		if e != nil {
			return fail(e)
		}
		body += "# " + section + "\n\n" + note + "\n\n"
	}
	raw, e = read("src/ptsip/engines/index.json")
	if e != nil {
		return fail(e)
	}
	var index struct {
		Entries []struct {
			Kind       string `json:"kind"`
			ID         string `json:"engine_id"`
			Capability string `json:"capability_id"`
			Version    string `json:"version"`
			Contract   string `json:"contract_ref"`
		} `json:"official_engine_entries"`
	}
	if json.Unmarshal(raw, &index) != nil {
		return fail(fmt.Errorf("engine index invalid"))
	}
	body += "# " + contract.Sections[3] + "\n\n"
	for _, x := range s.Components {
		if x.Kind != "engine" {
			continue
		}
		count := 0
		for _, entry := range index.Entries {
			if !strings.EqualFold(entry.Kind, x.ID) {
				continue
			}
			count++
			if entry.Version != x.Version || entry.ID == "" || entry.Capability == "" {
				return fail(fmt.Errorf("engine identity differs: %s", x.ID))
			}
			declaration, e := read(entry.Contract)
			if e != nil {
				return fail(e)
			}
			var engine struct {
				ID      string `json:"engine_id"`
				Version string `json:"version"`
				Owner   string `json:"semantic_owner"`
			}
			if json.Unmarshal(declaration, &engine) != nil || engine.ID != entry.ID || engine.Version != x.Version || engine.Owner == "" {
				return fail(fmt.Errorf("engine contract identity differs: %s", x.ID))
			}
			note, e := noteBody(x.Note, "engine", "engine."+x.ID, x.Version)
			if e != nil {
				return fail(e)
			}
			body += "## " + strings.ToUpper(x.ID[:1]) + x.ID[1:] + " " + x.Version + "\n\nEngine ID: `" + entry.ID + "`\nCapability: `" + entry.Capability + "`\n\n### Purpose\n\nRegistered semantic owner: " + engine.Owner + ".\n\n### Contract changes\n\n"
			for _, line := range strings.Split(note, "\n") {
				if strings.HasPrefix(line, "## ") {
					line = "##" + line
				}
				body += line + "\n"
			}
			body += "\n"
		}
		if count != 1 {
			return fail(fmt.Errorf("engine presentation owner absent or ambiguous: %s", x.ID))
		}
	}
	out.Title = strings.ReplaceAll(contract.Title, "{package_version}", version)
	out.Body = strings.TrimSpace(body) + "\n"
	return out, nil
}
