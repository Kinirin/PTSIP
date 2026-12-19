package releasetest_test

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/developer/tests/internal/testrepo"
	"go.yaml.in/yaml/v3"
)

// This test-only check verifies the canonical manual trigger boundary, not
// workflow job semantics, operator identity, or publication admission.
func checkManualPublicationWorkflow(root string) error {
	dir := filepath.Join(root, ".github", "workflows")
	if _, err := os.Lstat(filepath.Join(dir, "release.yml")); !os.IsNotExist(err) {
		return fmt.Errorf("LEGACY_WORKFLOW_NOT_ABSENT: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "tooling-release.yml"))
	if err != nil {
		return fmt.Errorf("CANONICAL_WORKFLOW_READ: %w", err)
	}
	return checkManualPublicationTriggers(raw)
}

// A direct YAML alias is unambiguous if it resolves to a single node. Merge
// keys are not accepted as implicit trigger declarations.
func triggerNode(n *yaml.Node) *yaml.Node {
	seen := map[*yaml.Node]bool{}
	for n != nil && n.Kind == yaml.AliasNode {
		if seen[n] {
			return nil
		}
		seen[n] = true
		n = n.Alias
	}
	return n
}

func triggerMapping(n *yaml.Node) (map[string]*yaml.Node, error) {
	n = triggerNode(n)
	if n == nil || n.Kind != yaml.MappingNode || n.ShortTag() != "!!map" || len(n.Content)%2 != 0 {
		return nil, fmt.Errorf("TRIGGER_STRUCTURE: expected mapping")
	}
	fields := make(map[string]*yaml.Node, len(n.Content)/2)
	for i := 0; i < len(n.Content); i += 2 {
		key := triggerNode(n.Content[i])
		if key == nil || key.Kind != yaml.ScalarNode || key.ShortTag() != "!!str" || key.Value == "" || key.Value == "<<" {
			return nil, fmt.Errorf("TRIGGER_STRUCTURE: expected explicit string mapping key")
		}
		if _, exists := fields[key.Value]; exists {
			return nil, fmt.Errorf("TRIGGER_DUPLICATE: %s", key.Value)
		}
		fields[key.Value] = n.Content[i+1]
	}
	return fields, nil
}

// Walk only the trigger subtree and referenced nodes. An active revisit is
// a cycle; a completed revisit is legitimate sharing of an acyclic node.
func checkTriggerReferences(root *yaml.Node) error {
	const (
		active = iota + 1
		done
	)
	state := make(map[*yaml.Node]int)
	var visit func(*yaml.Node) error
	visit = func(n *yaml.Node) error {
		if n == nil {
			return fmt.Errorf("TRIGGER_STRUCTURE: unresolved trigger reference")
		}
		switch state[n] {
		case active:
			return fmt.Errorf("TRIGGER_STRUCTURE: recursive YAML reference")
		case done:
			return nil
		}
		state[n] = active
		if n.Kind == yaml.AliasNode {
			if err := visit(n.Alias); err != nil {
				return err
			}
		}
		for _, child := range n.Content {
			if err := visit(child); err != nil {
				return err
			}
		}
		state[n] = done
		return nil
	}
	return visit(root)
}

func checkManualPublicationTriggers(raw []byte) error {
	// Decode nodes rather than a Go map so duplicate keys cannot be hidden by
	// normalization. Require exactly one document and one top-level on field.
	decoder := yaml.NewDecoder(bytes.NewReader(raw))
	var doc, extra yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		return fmt.Errorf("WORKFLOW_YAML: %w", err)
	}
	if err := decoder.Decode(&extra); err != io.EOF {
		return fmt.Errorf("WORKFLOW_YAML: expected exactly one document: %v", err)
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) != 1 {
		return fmt.Errorf("TRIGGER_STRUCTURE: expected workflow document")
	}
	root, err := triggerMapping(doc.Content[0])
	if err != nil {
		return err
	}
	// Match case variants only for conflict detection. The required key remains
	// exactly "on"; unrelated YAML keys retain their original spelling.
	declarations := 0
	for key := range root {
		if strings.EqualFold(key, "on") {
			declarations++
		}
	}
	if declarations > 1 {
		return fmt.Errorf("TRIGGER_DUPLICATE: conflicting top-level trigger declarations")
	}
	rawOn, ok := root["on"]
	if !ok {
		return fmt.Errorf("TRIGGER_MANUAL_MISSING: no on field")
	}
	if err := checkTriggerReferences(rawOn); err != nil {
		return err
	}
	on := triggerNode(rawOn)
	if on == nil {
		return fmt.Errorf("TRIGGER_STRUCTURE: unresolved on node")
	}

	// GitHub accepts the single-event string, a sequence of events, or an
	// event mapping. All three must describe exactly one manual event.
	switch on.Kind {
	case yaml.ScalarNode:
		if on.ShortTag() != "!!str" || on.Value == "" {
			return fmt.Errorf("TRIGGER_STRUCTURE: expected event name")
		}
		if on.Value != "workflow_dispatch" {
			return fmt.Errorf("TRIGGER_NON_MANUAL: %s", on.Value)
		}
	case yaml.SequenceNode:
		if on.ShortTag() != "!!seq" {
			return fmt.Errorf("TRIGGER_STRUCTURE: expected event sequence")
		}
		seen := map[string]bool{}
		for _, item := range on.Content {
			item = triggerNode(item)
			if item == nil || item.Kind != yaml.ScalarNode || item.ShortTag() != "!!str" || item.Value == "" {
				return fmt.Errorf("TRIGGER_STRUCTURE: expected event name in sequence")
			}
			if seen[item.Value] {
				return fmt.Errorf("TRIGGER_DUPLICATE: %s", item.Value)
			}
			seen[item.Value] = true
		}
		if len(seen) == 0 {
			return fmt.Errorf("TRIGGER_MANUAL_MISSING: empty event sequence")
		}
		if len(seen) != 1 || !seen["workflow_dispatch"] {
			return fmt.Errorf("TRIGGER_NON_MANUAL: event sequence is not manual-only")
		}
	case yaml.MappingNode:
		events, err := triggerMapping(on)
		if err != nil {
			return err
		}
		if len(events) == 0 {
			return fmt.Errorf("TRIGGER_MANUAL_MISSING: empty event mapping")
		}
		manual, ok := events["workflow_dispatch"]
		if !ok || len(events) != 1 {
			return fmt.Errorf("TRIGGER_NON_MANUAL: event mapping is not manual-only")
		}
		manual = triggerNode(manual)
		if manual == nil {
			return fmt.Errorf("TRIGGER_STRUCTURE: unresolved manual event")
		}
		if manual.Kind == yaml.ScalarNode && manual.ShortTag() == "!!null" {
			// A Node preserves an explicit tag even when its scalar is invalid.
			// Accept the same null spellings recognized by the YAML resolver.
			switch manual.Value {
			case "", "~", "null", "Null", "NULL":
				return nil // workflow_dispatch: with no options
			default:
				return fmt.Errorf("TRIGGER_STRUCTURE: invalid null event options")
			}
		}
		config, err := triggerMapping(manual)
		if err != nil {
			return err
		}
		for key, input := range config {
			if key != "inputs" {
				return fmt.Errorf("TRIGGER_STRUCTURE: unknown manual option %s", key)
			}
			inputs, err := triggerMapping(input)
			if err != nil {
				return err
			}
			for _, definition := range inputs {
				if _, err := triggerMapping(definition); err != nil {
					return err
				}
			}
		}
	default:
		return fmt.Errorf("TRIGGER_STRUCTURE: unsupported on node")
	}
	return nil
}

func TestReleaseStructureManualPublicationWorkflowBoundary(t *testing.T) {
	t.Run("repository", func(t *testing.T) {
		if err := checkManualPublicationWorkflow(testrepo.Root(t)); err != nil {
			t.Fatal(err)
		}
		t.Log("manual-only trigger structure verified; publication authorization NOT_ASSERTED")
	})

	// Every case uses an isolated, otherwise valid workflow. Only the trigger
	// structure (or the canonical/retired file boundary) changes.
	const jobs = "\njobs:\n  fixture:\n    runs-on: ubuntu-latest\n    steps:\n      - run: echo fixture\n"
	const aliasKeyControl = "run-name: &second ON\non: workflow_dispatch"
	cases := []struct {
		name, trigger, want string
	}{
		{"scalar", "on: workflow_dispatch", ""},
		{"quoted", "'on': 'workflow_dispatch'", ""},
		{"flow_sequence", "on: [workflow_dispatch]", ""},
		{"block_sequence", "on:\n  - workflow_dispatch", ""},
		{"empty_mapping", "on: {workflow_dispatch: {}}", ""},
		{"null_mapping", "on:\n  workflow_dispatch:", ""},
		{"manual_inputs", "on:\n  workflow_dispatch:\n    inputs:\n      target:\n        type: choice\n        options: [github, pypi]", ""},
		{"alias_scalar", "on: *manual", ""},
		{"explicit_null_word", "on: {workflow_dispatch: !!null null}", ""},
		{"explicit_null_tilde", "on: {workflow_dispatch: !!null '~'}", ""},
		{"explicit_empty_null", "on:\n  workflow_dispatch: !!null", ""},
		{"alias_shared_input_definition", "x-input: &input {type: string}\non:\n  workflow_dispatch:\n    inputs: {first: *input, second: *input}", ""},
		{"alias_manual_config", "x-config: &cfg {inputs: {target: {type: string}}}\non: {workflow_dispatch: *cfg}", ""},
		{"unrelated_case_distinct_keys", "x-note: first\nX-note: second\non: workflow_dispatch", ""},
		{"duplicate_on_uppercase", "on: workflow_dispatch\nON: push", "TRIGGER_DUPLICATE"},
		{"duplicate_on_mixed_case_first", "On: {release: {types: [published]}}\non: workflow_dispatch", "TRIGGER_DUPLICATE"},
		{"alias_key_without_conflict", aliasKeyControl, ""},
		{"duplicate_on_alias_key", aliasKeyControl + "\n*second: push", "TRIGGER_DUPLICATE: conflicting top-level trigger declarations"},
		{"duplicate_on_quoted_case_variant", "on: workflow_dispatch\n'oN': workflow_dispatch", "TRIGGER_DUPLICATE"},
		{"noncanonical_on_alone", "On: workflow_dispatch", "TRIGGER_MANUAL_MISSING"},
		{"alias_reenters_on_mapping", "on: &events\n  workflow_dispatch:\n    inputs: *events", "TRIGGER_STRUCTURE"},
		{"alias_reenters_manual_mapping", "on:\n  workflow_dispatch: &cfg\n    inputs: *cfg", "TRIGGER_STRUCTURE"},
		{"alias_reenters_nested_sequence", "on:\n  workflow_dispatch:\n    inputs:\n      target:\n        options: &cycle [*cycle]", "TRIGGER_STRUCTURE"},
		{"invalid_explicit_null", "on:\n  workflow_dispatch: !!null push", "TRIGGER_STRUCTURE"},
		{"invalid_aliased_null", "x-options: &invalid !!null 0\non: {workflow_dispatch: *invalid}", "TRIGGER_STRUCTURE"},
		{"missing_on", "# no trigger", "TRIGGER_MANUAL_MISSING"},
		{"empty_sequence", "on: []", "TRIGGER_MANUAL_MISSING"},
		{"empty_event_mapping", "on: {}", "TRIGGER_MANUAL_MISSING"},
		{"release_published", "on:\n  workflow_dispatch:\n  release:\n    types: [published]", "TRIGGER_NON_MANUAL"},
		{"push", "on: [workflow_dispatch, push]", "TRIGGER_NON_MANUAL"},
		{"schedule", "on:\n  workflow_dispatch:\n  schedule:\n    - cron: '0 1 * * *'", "TRIGGER_NON_MANUAL"},
		{"workflow_call", "on: [workflow_dispatch, workflow_call]", "TRIGGER_NON_MANUAL"},
		{"workflow_run", "on: [workflow_dispatch, workflow_run]", "TRIGGER_NON_MANUAL"},
		{"repository_dispatch", "on: [workflow_dispatch, repository_dispatch]", "TRIGGER_NON_MANUAL"},
		{"pull_request_target", "on: [workflow_dispatch, pull_request_target]", "TRIGGER_NON_MANUAL"},
		{"automatic_only", "on: push", "TRIGGER_NON_MANUAL"},
		{"null_on", "on:", "TRIGGER_STRUCTURE"},
		{"boolean_on", "on: true", "TRIGGER_STRUCTURE"},
		{"mapping_in_sequence", "on: [{workflow_dispatch: {}}]", "TRIGGER_STRUCTURE"},
		{"bad_manual_options", "on: {workflow_dispatch: [push]}", "TRIGGER_STRUCTURE"},
		{"unknown_manual_option", "on: {workflow_dispatch: {push: {}}}", "TRIGGER_STRUCTURE"},
		{"bad_input_mapping", "on: {workflow_dispatch: {inputs: [target]}}", "TRIGGER_STRUCTURE"},
		{"duplicate_on", "on: workflow_dispatch\n'on': push", "TRIGGER_DUPLICATE"},
		{"duplicate_event", "on:\n  workflow_dispatch:\n  'workflow_dispatch': {}", "TRIGGER_DUPLICATE"},
		{"duplicate_sequence", "on: [workflow_dispatch, workflow_dispatch]", "TRIGGER_DUPLICATE"},
		{"duplicate_options", "on: {workflow_dispatch: {inputs: {}, inputs: {}}}", "TRIGGER_DUPLICATE"},
		{"duplicate_input", "on: {workflow_dispatch: {inputs: {target: {}, target: {}}}}", "TRIGGER_DUPLICATE"},
		{"implicit_merge", "on: {<<: {push: {}}, workflow_dispatch: {}}", "TRIGGER_STRUCTURE"},
		{"comment_only", "# on: workflow_dispatch", "TRIGGER_MANUAL_MISSING"},
		{"unrelated_value", "run-name: workflow_dispatch", "TRIGGER_MANUAL_MISSING"},
		{"unrelated_manual_with_push", "run-name: workflow_dispatch\non: push", "TRIGGER_NON_MANUAL"},
		{"invalid_yaml", "on: [workflow_dispatch", "WORKFLOW_YAML"},
		{"multiple_documents", "on: workflow_dispatch\n---\non: push", "WORKFLOW_YAML"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, ".github", "workflows")
			if err := os.MkdirAll(dir, 0755); err != nil {
				t.Fatal(err)
			}
			raw := []byte("name: &manual workflow_dispatch\n" + tc.trigger + jobs)
			if err := os.WriteFile(filepath.Join(dir, "tooling-release.yml"), raw, 0644); err != nil {
				t.Fatal(err)
			}
			err := checkManualPublicationWorkflow(root)
			if tc.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			// A full expected reason requires exact equality; category-only
			// expectations retain the existing prefix check.
			if strings.Contains(tc.want, ":") {
				if err == nil || err.Error() != tc.want {
					t.Fatalf("wanted exact reason %q, got %v", tc.want, err)
				}
			} else if err == nil || !strings.HasPrefix(err.Error(), tc.want+":") {
				t.Fatalf("wanted %s, got %v", tc.want, err)
			}
			t.Logf("rejected as intended: %v", err)
		})
	}

	t.Run("canonical_missing", func(t *testing.T) {
		if err := checkManualPublicationWorkflow(t.TempDir()); err == nil || !strings.HasPrefix(err.Error(), "CANONICAL_WORKFLOW_READ:") {
			t.Fatalf("missing canonical workflow: %v", err)
		}
	})
	t.Run("legacy_restored", func(t *testing.T) {
		root := t.TempDir()
		dir := filepath.Join(root, ".github", "workflows")
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		raw := []byte("name: fixture\non: workflow_dispatch" + jobs)
		for _, name := range []string{"tooling-release.yml", "release.yml"} {
			if err := os.WriteFile(filepath.Join(dir, name), raw, 0644); err != nil {
				t.Fatal(err)
			}
		}
		if err := checkManualPublicationWorkflow(root); err == nil || !strings.HasPrefix(err.Error(), "LEGACY_WORKFLOW_NOT_ABSENT:") {
			t.Fatalf("restored legacy workflow: %v", err)
		}
	})
}
