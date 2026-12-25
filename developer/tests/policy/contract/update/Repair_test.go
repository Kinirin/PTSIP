package update_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/policy/contract/check"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/policy/contract/update"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
	"go.yaml.in/yaml/v3"
)

func fileDigest(raw []byte) string {
	return fmt.Sprintf("%x", sha256.Sum256(raw))
}

func encodeDocument(t *testing.T, doc source.Document) []byte {
	t.Helper()
	var encoded bytes.Buffer
	encoder := yaml.NewEncoder(&encoded)
	encoder.SetIndent(2)
	if err := encoder.Encode(doc); err != nil {
		t.Fatal(err)
	}
	if err := encoder.Close(); err != nil {
		t.Fatal(err)
	}
	return encoded.Bytes()
}

// digestDrift changes only the recorded digest so the content is intact while
// the stored digest no longer matches the reconstructed canonical source.
func digestDrift(t *testing.T, raw []byte) ([]byte, string, string) {
	t.Helper()
	doc := document(t, raw)
	content := source.Object(doc["Policy_Content"])
	stored := source.String(source.Object(content["source_document"])["sha256"])
	canonical, err := source.ReconstructedDigest(doc)
	if err != nil {
		t.Fatal(err)
	}
	if canonical != stored {
		t.Fatal("fixture digest was already inconsistent")
	}
	prior := strings.Repeat("a", 64)
	drift := bytes.Replace(raw, []byte(stored), []byte(prior), 1)
	if bytes.Equal(drift, raw) {
		t.Fatal("digest drift fixture was unchanged")
	}
	return drift, prior, canonical
}

func TestAuthorizedRepairReconcilesOnlyCanonicalSourceDigest(t *testing.T) {
	ctx := context.Background()
	for _, plane := range []string{"developer", "support"} {
		t.Run(plane, func(t *testing.T) {
			root, target, raw := policyFixture(t, plane)
			drift, prior, canonical := digestDrift(t, raw)
			put(t, root, target, drift)
			baseline := fileDigest(drift)
			req := update.RepairRequest{Target: target, BaselineSHA256: baseline, ApprovalRef: "br16-g04-fixture",
				PriorSourceSHA256: prior, CanonicalSourceSHA256: canonical}
			canonicalRoot, err := filepath.EvalSymlinks(root)
			if err != nil {
				t.Fatal(err)
			}
			approved := false
			result, err := update.Repair(ctx, root, req, func(_ context.Context, actual update.Approval) error {
				approved = true
				if actual.Root != canonicalRoot || actual.Target != target || actual.Reference != req.ApprovalRef ||
					actual.BaselineSHA256 != baseline || actual.ProposedSHA256 == baseline ||
					actual.SourceBefore != prior || actual.SourceAfter != canonical ||
					len(actual.ChangedItems) != 0 || actual.RequestSHA256 == "" {
					t.Fatalf("approval not bound to exact repair: %+v", actual)
				}
				if !bytes.Equal(drift, read(t, root, target)) {
					t.Fatal("policy changed before authorization")
				}
				return nil
			})
			if err != nil || !approved || result.Status != "REPAIRED" ||
				result.DigestBefore != prior || result.DigestAfter != canonical ||
				len(result.ChangedFields) != 1 || result.ChangedFields[0] != "Policy_Content.source_document.sha256" {
				t.Fatalf("repair=%+v, err=%v", result, err)
			}
			repaired := read(t, root, target)
			if !bytes.Equal(bytes.Replace(repaired, []byte(canonical), []byte(prior), 1), drift) {
				t.Fatal("repair changed bytes outside the recorded digest")
			}
			if _, err := check.CheckUnifiedDocument(root, document(t, repaired)); err != nil {
				t.Fatal(err)
			}
			if _, err := source.Restore(document(t, repaired)); err != nil {
				t.Fatal(err)
			}
			_, err = update.Repair(ctx, root, req, allow)
			expectFailure(t, err, "STALE_POLICY_UPDATE_BASELINE")
			noOp := update.RepairRequest{Target: target, BaselineSHA256: fileDigest(repaired), ApprovalRef: "no-op",
				PriorSourceSHA256: canonical, CanonicalSourceSHA256: canonical}
			noOpResult, err := update.Repair(ctx, root, noOp, allow)
			if err != nil || noOpResult.Status != "UNCHANGED" || !bytes.Equal(repaired, read(t, root, target)) {
				t.Fatalf("already consistent repair=%+v err=%v", noOpResult, err)
			}
		})
	}
}

func TestRepairRejectsUnboundDigestAndSemanticDrift(t *testing.T) {
	ctx := context.Background()
	root, target, raw := policyFixture(t, "developer")
	drift, prior, canonical := digestDrift(t, raw)
	put(t, root, target, drift)
	baseline := fileDigest(drift)
	base := update.RepairRequest{Target: target, BaselineSHA256: baseline, ApprovalRef: "br16-g04-fixture",
		PriorSourceSHA256: prior, CanonicalSourceSHA256: canonical}
	for _, tc := range []struct {
		name, code string
		change     func(*update.RepairRequest)
	}{
		{"wrong canonical", "POLICY_REPAIR_CANONICAL_DIGEST_MISMATCH", func(r *update.RepairRequest) { r.CanonicalSourceSHA256 = strings.Repeat("f", 64) }},
		{"wrong prior", "POLICY_REPAIR_PRIOR_DIGEST_MISMATCH", func(r *update.RepairRequest) { r.PriorSourceSHA256 = strings.Repeat("f", 64) }},
		{"stale baseline", "STALE_POLICY_UPDATE_BASELINE", func(r *update.RepairRequest) { r.BaselineSHA256 = strings.Repeat("a", 64) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := base
			tc.change(&req)
			_, err := update.Repair(ctx, root, req, allow)
			expectFailure(t, err, tc.code)
			if !bytes.Equal(drift, read(t, root, target)) {
				t.Fatal("rejected repair changed the baseline")
			}
		})
	}
	t.Run("missing authorizer", func(t *testing.T) {
		_, err := update.Repair(ctx, root, base, nil)
		expectFailure(t, err, "POLICY_UPDATE_APPROVAL_REQUIRED")
	})
	t.Run("rejected authorization", func(t *testing.T) {
		_, err := update.Repair(ctx, root, base, func(context.Context, update.Approval) error {
			return fmt.Errorf("repair outside approval")
		})
		expectFailure(t, err, "POLICY_UPDATE_APPROVAL_REJECTED")
		if !bytes.Equal(drift, read(t, root, target)) {
			t.Fatal("unauthorized repair changed the baseline")
		}
	})
	t.Run("semantic drift rejected", func(t *testing.T) {
		doc := document(t, raw)
		source.Object(doc["Policy_Lifecycle"])["status"] = "APPROVED.Default"
		tampered := encodeDocument(t, doc)
		put(t, root, target, tampered)
		stored := source.String(source.Object(source.Object(doc["Policy_Content"])["source_document"])["sha256"])
		computed, err := source.ReconstructedDigest(document(t, tampered))
		if err != nil {
			t.Fatal(err)
		}
		req := update.RepairRequest{Target: target, BaselineSHA256: fileDigest(tampered), ApprovalRef: "tampered",
			PriorSourceSHA256: stored, CanonicalSourceSHA256: computed}
		_, err = update.Repair(ctx, root, req, allow)
		expectFailure(t, err, "POLICY_REPAIR_CANDIDATE_REJECTED")
		if !bytes.Equal(tampered, read(t, root, target)) {
			t.Fatal("rejected semantic drift was rewritten")
		}
	})
}

func runRepairCLI(t *testing.T, binary, root string, options ...string) (map[string]any, int) {
	t.Helper()
	args := append([]string{"--validator", "policy-rules", "--operation", "repair", "--root", root, "--input", "repair-request.json"}, options...)
	command := exec.Command(binary, args...)
	raw, err := command.Output()
	exit := 0
	if err != nil {
		failure, ok := err.(*exec.ExitError)
		if !ok {
			t.Fatal(err)
		}
		exit = failure.ExitCode()
	}
	var report map[string]any
	if err := json.Unmarshal(raw, &report); err != nil {
		t.Fatalf("decode repair CLI report (exit %d): %v\n%s", exit, err, raw)
	}
	return report, exit
}

func TestDelegatedRepairThroughDeveloperCLI(t *testing.T) {
	binary := buildDeveloperCLI(t)
	root, target, raw := policyFixture(t, "developer")
	drift, prior, canonical := digestDrift(t, raw)
	put(t, root, target, drift)
	baseline := fileDigest(drift)
	req := update.RepairRequest{Target: target, BaselineSHA256: baseline, ApprovalRef: "br16-g04-delegated",
		PriorSourceSHA256: prior, CanonicalSourceSHA256: canonical}
	put(t, root, "repair-request.json", marshal(t, req))
	gitFixture(t, root, "init", "-q")
	gitFixture(t, root, "config", "user.name", "PTSIP fixture")
	gitFixture(t, root, "config", "user.email", "fixture@example.invalid")
	gitFixture(t, root, "config", "commit.gpgsign", "false")
	writePlan := func(status string, allowed bool, requests ...update.RepairRequest) {
		put(t, root, update.DelegatedPlanPath, marshal(t, map[string]any{
			"plan_id":                   "DEV-038-GO-UNIFIED-POLICY-SOURCE-DIGEST-SYNC",
			"status":                    status,
			"implementation_authorized": true,
			"approval": map[string]any{"status": "APPROVED", "policy_mutation_authorized": allowed,
				"authorized_update_requests": []any{}, "authorized_repair_requests": requests},
		}))
	}
	commitPlan := func() {
		gitFixture(t, root, "add", "--", update.DelegatedPlanPath)
		gitFixture(t, root, "commit", "-qm", "fixture owner repair approval")
	}
	requireReject := func(problem string) {
		t.Helper()
		report, code := runRepairCLI(t, binary, root)
		if code != 2 || !strings.Contains(report["problem"].(string), problem) || !bytes.Equal(drift, read(t, root, target)) {
			t.Fatalf("expected %s and original bytes, got %d: %+v", problem, code, report)
		}
	}
	writePlan("Approval.Implementation_complete", true)
	commitPlan()
	requireReject("POLICY_UPDATE_APPROVAL_EVIDENCE_REQUIRED")
	writePlan("Approval.Implementation_complete", false, req)
	commitPlan()
	requireReject("POLICY_UPDATE_APPROVAL_DELEGATION_UNAVAILABLE")
	writePlan("Approval.Draft", true, req)
	commitPlan()
	requireReject("POLICY_UPDATE_APPROVAL_DELEGATION_UNAVAILABLE")
	wrong := req
	wrong.CanonicalSourceSHA256 = strings.Repeat("b", 64)
	writePlan("Approval.Implementation_complete", true, wrong)
	commitPlan()
	requireReject("POLICY_UPDATE_APPROVAL_BINDING_MISMATCH")
	unrecorded := req
	unrecorded.ApprovalRef = "unrecorded"
	put(t, root, "repair-request.json", marshal(t, unrecorded))
	writePlan("Approval.Implementation_complete", true, req)
	commitPlan()
	requireReject("POLICY_UPDATE_APPROVAL_EVIDENCE_REQUIRED")
	put(t, root, "repair-request.json", marshal(t, req))
	preview, code := runRepairCLI(t, binary, root, "--dry-run")
	if code != 0 || preview["status"] != "PREPARED_NOT_AUTHORIZED" || !bytes.Equal(drift, read(t, root, target)) {
		t.Fatalf("non-mutating repair preview failed: %+v", preview)
	}
	report, code := runRepairCLI(t, binary, root)
	repaired := read(t, root, target)
	if code != 0 || report["status"] != "REPAIRED" || bytes.Equal(drift, repaired) {
		t.Fatalf("delegated repair failed: %+v", report)
	}
	if _, err := check.CheckUnifiedDocument(root, document(t, repaired)); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(bytes.Replace(repaired, []byte(canonical), []byte(prior), 1), drift) {
		t.Fatal("delegated repair changed bytes outside the recorded digest")
	}
}
