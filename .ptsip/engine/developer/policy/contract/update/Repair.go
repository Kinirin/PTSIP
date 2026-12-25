package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/policy/contract/authoring"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/policy/contract/check"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/policy/contract/entry"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
	"gopkg.in/yaml.v3"
)

// RepairRequest reconciles only the recorded canonical source digest of an
// already approved policy whose content is otherwise intact. Both the stale
// recorded digest and the independently computed canonical digest are pinned
// by the separately authorized request; a repair never accepts a body change.
type RepairRequest struct {
	Target                string `json:"target"`
	BaselineSHA256        string `json:"baseline_file_sha256"`
	ApprovalRef           string `json:"approval_ref"`
	PriorSourceSHA256     string `json:"prior_source_sha256"`
	CanonicalSourceSHA256 string `json:"canonical_source_sha256"`
}

type RepairResult struct {
	Status        string   `json:"status"`
	Target        string   `json:"target"`
	ChangedFields []string `json:"changed_fields"`
	DigestBefore  string   `json:"source_sha256_before"`
	DigestAfter   string   `json:"source_sha256_after"`
}

type preparedRepair struct {
	approval Approval
	result   RepairResult
	name     string
	prior    fileSnapshot
	proposed []byte
	document source.Document
}

// Repair materializes a separately authorized canonical source digest for an
// already approved policy. Ordinary Apply remains fail-closed for any baseline
// whose stored digest does not match its reconstructed source.
func Repair(ctx context.Context, root string, request RepairRequest, authorize Authorizer) (RepairResult, error) {
	if authorize == nil {
		return RepairResult{}, fmt.Errorf("POLICY_UPDATE_APPROVAL_REQUIRED")
	}
	prepared, err := prepareRepair(root, request)
	if err != nil {
		return RepairResult{}, err
	}
	if err := authorize(ctx, prepared.approval); err != nil {
		return RepairResult{}, fmt.Errorf("POLICY_UPDATE_APPROVAL_REJECTED: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return RepairResult{}, err
	}
	root = prepared.approval.Root
	result := prepared.result
	if result.Status == "UNCHANGED" {
		if err := confirmBaseline(root, request.Target, prepared.prior); err != nil {
			return RepairResult{}, err
		}
		return result, nil
	}
	if err := persist(root, request.Target, prepared.name, prepared.prior, prepared.proposed, prepared.document); err != nil {
		return RepairResult{}, err
	}
	result.Status = "REPAIRED"
	return result, nil
}

func prepareRepair(root string, request RepairRequest) (preparedRepair, error) {
	if strings.TrimSpace(request.ApprovalRef) == "" {
		return preparedRepair{}, fmt.Errorf("POLICY_UPDATE_APPROVAL_REQUIRED")
	}
	if !sha256Pattern.MatchString(request.BaselineSHA256) ||
		!sha256Pattern.MatchString(request.PriorSourceSHA256) ||
		!sha256Pattern.MatchString(request.CanonicalSourceSHA256) {
		return preparedRepair{}, fmt.Errorf("POLICY_REPAIR_REQUIRES_BASELINE_AND_DIGESTS")
	}
	root, err := canonicalRepositoryRoot(root)
	if err != nil {
		return preparedRepair{}, err
	}
	name, err := authoring.LocalFile(root, request.Target)
	if err != nil {
		return preparedRepair{}, err
	}
	prior, err := readSnapshot(name)
	if err != nil {
		return preparedRepair{}, err
	}
	if bytesDigest(prior.data) != request.BaselineSHA256 {
		return preparedRepair{}, fmt.Errorf("STALE_POLICY_UPDATE_BASELINE")
	}
	document, err := source.Decode(prior.data)
	if err != nil {
		return preparedRepair{}, err
	}
	selection, err := entry.SelectPolicyDocument(root, document)
	if err != nil {
		return preparedRepair{}, err
	}
	if !entry.IsUnifiedPolicy(document) || selection.SchemaIDs["public"] != entry.UnifiedPolicySchemaID {
		return preparedRepair{}, fmt.Errorf("POLICY_UPDATE_REQUIRES_REGISTERED_UNIFIED_POLICY")
	}
	identity := source.Object(document["Policy_Identity"])
	content := source.Object(document["Policy_Content"])
	sourceDocument := source.Object(content["source_document"])
	id := source.String(identity["id"])
	extension := filepath.Ext(request.Target)
	if !strings.HasPrefix(request.Target, selection.OutputRoot+"/") {
		return preparedRepair{}, fmt.Errorf("POLICY_TARGET_OUTSIDE_REGISTERED_ROUTE")
	}
	if filepath.Base(id) != id || (extension != ".yaml" && extension != ".yml") ||
		identity["policy_kind"] != selection.PolicyKind || identity["root_family"] != selection.RootFamily ||
		sourceDocument["path"] != request.Target ||
		request.Target != selection.OutputRoot+"/"+selection.RootFamily+"/"+id+extension {
		return preparedRepair{}, fmt.Errorf("POLICY_UPDATE_TARGET_IDENTITY_MISMATCH")
	}
	stored := source.String(sourceDocument["sha256"])
	if stored != request.PriorSourceSHA256 {
		return preparedRepair{}, fmt.Errorf("POLICY_REPAIR_PRIOR_DIGEST_MISMATCH")
	}
	canonical, err := source.ReconstructedDigest(document)
	if err != nil {
		return preparedRepair{}, fmt.Errorf("POLICY_REPAIR_CANONICAL_DIGEST_UNAVAILABLE: %w", err)
	}
	if canonical != request.CanonicalSourceSHA256 {
		return preparedRepair{}, fmt.Errorf("POLICY_REPAIR_CANONICAL_DIGEST_MISMATCH")
	}
	result := RepairResult{Target: request.Target, ChangedFields: []string{"Policy_Content.source_document.sha256"},
		DigestBefore: stored, DigestAfter: canonical}
	if stored == canonical {
		if _, err := check.CheckUnifiedDocument(root, document); err != nil {
			return preparedRepair{}, fmt.Errorf("POLICY_REPAIR_CANDIDATE_REJECTED: %w", err)
		}
		result.Status = "UNCHANGED"
		result.ChangedFields = []string{}
		approval := repairApproval(root, request, selection, id, prior.data, prior.data, result)
		return preparedRepair{approval: approval, result: result, name: name, prior: prior, document: document}, nil
	}
	// The complete independent policy verification must accept the repaired
	// document before any write; only the stored digest differs from the prior.
	sourceDocument["sha256"] = canonical
	if _, err := check.CheckUnifiedDocument(root, document); err != nil {
		return preparedRepair{}, fmt.Errorf("POLICY_REPAIR_CANDIDATE_REJECTED: %w", err)
	}
	proposed, err := replaceSourceDigest(prior.data, stored, canonical)
	if err != nil {
		return preparedRepair{}, err
	}
	observed, err := source.Decode(proposed)
	if err != nil {
		return preparedRepair{}, err
	}
	if !reflect.DeepEqual(observed, document) {
		return preparedRepair{}, fmt.Errorf("POLICY_UPDATE_MATERIALIZATION_MISMATCH")
	}
	if _, err := source.Restore(observed); err != nil {
		return preparedRepair{}, err
	}
	approval := repairApproval(root, request, selection, id, prior.data, proposed, result)
	return preparedRepair{approval: approval, result: result, name: name, prior: prior, proposed: proposed, document: document}, nil
}

func repairApproval(root string, request RepairRequest, selection entry.PolicySelection, id string, prior, proposed []byte, result RepairResult) Approval {
	requestBytes, _ := json.Marshal(request)
	return Approval{
		Reference:      request.ApprovalRef,
		Root:           root,
		Target:         request.Target,
		PolicyID:       id,
		PolicyKind:     selection.PolicyKind,
		RootFamily:     selection.RootFamily,
		BaselineSHA256: request.BaselineSHA256,
		ProposedSHA256: bytesDigest(proposed),
		SourceBefore:   result.DigestBefore,
		SourceAfter:    result.DigestAfter,
		RequestSHA256:  bytesDigest(requestBytes),
	}
}

// replaceSourceDigest changes only the quoted or plain scalar value at
// Policy_Content.source_document.sha256. All other bytes stay untouched.
func replaceSourceDigest(raw []byte, prior, canonical string) ([]byte, error) {
	var tree yaml.Node
	if err := yaml.Unmarshal(raw, &tree); err != nil {
		return nil, err
	}
	root := &tree
	if root.Kind == yaml.DocumentNode {
		if len(root.Content) != 1 {
			return nil, fmt.Errorf("UNSUPPORTED_POLICY_DIGEST_SERIALIZATION")
		}
		root = root.Content[0]
	}
	node := member(member(member(root, "Policy_Content"), "source_document"), "sha256")
	if node == nil || node.Kind != yaml.ScalarNode || node.Value != prior {
		return nil, fmt.Errorf("UNSUPPORTED_POLICY_DIGEST_SERIALIZATION")
	}
	if bytes.Count(raw, []byte(prior)) != 1 {
		return nil, fmt.Errorf("AMBIGUOUS_POLICY_SOURCE_DIGEST_SERIALIZATION")
	}
	lines := bytes.SplitAfter(raw, []byte("\n"))
	index := node.Line - 1
	if index < 0 || index >= len(lines) || bytes.Count(lines[index], []byte(prior)) != 1 {
		return nil, fmt.Errorf("UNSUPPORTED_POLICY_DIGEST_SERIALIZATION")
	}
	lines[index] = bytes.Replace(lines[index], []byte(prior), []byte(canonical), 1)
	proposed := bytes.Join(lines, nil)
	placeholder := bytes.Repeat([]byte("0"), len(canonical))
	if !bytes.Equal(bytes.ReplaceAll(raw, []byte(prior), placeholder), bytes.ReplaceAll(proposed, []byte(canonical), placeholder)) {
		return nil, fmt.Errorf("POLICY_REPAIR_DIGEST_ONLY_WRITE_VIOLATED")
	}
	return proposed, nil
}

func readRepairRequest(root, input string) (RepairRequest, error) {
	if input == "" {
		return RepairRequest{}, fmt.Errorf("POLICY_UPDATE_REQUIRES_EXPLICIT_JSON_INPUT")
	}
	var raw []byte
	var err error
	if input == "-" {
		raw, err = io.ReadAll(io.LimitReader(os.Stdin, source.MaxBytes+1))
	} else {
		name, pathErr := authoring.LocalFile(root, input)
		if pathErr != nil {
			return RepairRequest{}, pathErr
		}
		snapshot, fileErr := readSnapshot(name)
		raw, err = snapshot.data, fileErr
	}
	if err != nil {
		return RepairRequest{}, err
	}
	if len(raw) > source.MaxBytes {
		return RepairRequest{}, fmt.Errorf("POLICY_UPDATE_INPUT_TOO_LARGE")
	}
	if _, err := jsondoc.Decode(raw); err != nil {
		return RepairRequest{}, err
	}
	var repair RepairRequest
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&repair); err != nil {
		return RepairRequest{}, err
	}
	return repair, nil
}

func RunRepair(ctx context.Context, root, input string, authorize Authorizer) (any, int) {
	if input == "" {
		return reject(fmt.Errorf("POLICY_UPDATE_REQUIRES_EXPLICIT_JSON_INPUT"))
	}
	if authorize == nil {
		return reject(fmt.Errorf("POLICY_UPDATE_APPROVAL_PROVIDER_UNAVAILABLE"))
	}
	request, err := readRepairRequest(root, input)
	if err != nil {
		return reject(err)
	}
	result, err := Repair(ctx, root, request, authorize)
	if err != nil {
		return reject(err)
	}
	return map[string]any{"status": result.Status, "result": result,
		"execution_authorized": false, "lifecycle_transition_authorized": false, "normative_approval": false}, 0
}

func PreviewRepair(root, input string) (any, int) {
	request, err := readRepairRequest(root, input)
	if err != nil {
		return reject(err)
	}
	prepared, err := prepareRepair(root, request)
	if err != nil {
		return reject(err)
	}
	return map[string]any{"status": "PREPARED_NOT_AUTHORIZED", "approval": prepared.approval, "result": prepared.result,
		"execution_authorized": false, "lifecycle_transition_authorized": false, "normative_approval": false}, 0
}
