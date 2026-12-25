package update

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/source"
)

// The repository owner controls the committed plan and the execution checkout.
// Git is the existing authority boundary, not a new authentication service.
// Uncommitted plan edits and request-supplied approval files are not authority.
const DelegatedPlanPath = "developer/planning/0.3.8/go-policy-source-digest-sync.plan.json"

type delegatedPlan struct {
	PlanID                   string `json:"plan_id"`
	Status                   string `json:"status"`
	ImplementationAuthorized bool   `json:"implementation_authorized"`
	Approval                 struct {
		Status                   string            `json:"status"`
		PolicyMutationAuthorized bool              `json:"policy_mutation_authorized"`
		AuthorizedRequests       []json.RawMessage `json:"authorized_update_requests"`
		AuthorizedRepairRequests []json.RawMessage `json:"authorized_repair_requests"`
	} `json:"approval"`
}

// DelegatedAuthorizer consumes exact requests recorded under the existing
// owner's WU-15 delegation in the committed plan. The agent may record those
// requests within its approved scope; no repeated owner approval is required.
// A plan flag or an approval_ref alone never authorizes a delta.
func DelegatedAuthorizer(root string) (Authorizer, error) {
	root, plan, err := openDelegatedPlan(root)
	if err != nil {
		return nil, err
	}
	requests := make(map[string]Request, len(plan.Approval.AuthorizedRequests))
	for _, raw := range plan.Approval.AuthorizedRequests {
		var request Request
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&request); err != nil || strings.TrimSpace(request.ApprovalRef) == "" ||
			!sha256Pattern.MatchString(request.BaselineSHA256) || len(request.Values) == 0 ||
			!source.Relative(request.Target) ||
			(!strings.HasPrefix(request.Target, "developer/policy/") && !strings.HasPrefix(request.Target, "src/policy/")) {
			return nil, fmt.Errorf("POLICY_UPDATE_APPROVAL_REQUEST_INVALID")
		}
		if _, exists := requests[request.ApprovalRef]; exists {
			return nil, fmt.Errorf("POLICY_UPDATE_APPROVAL_REFERENCE_AMBIGUOUS")
		}
		requests[request.ApprovalRef] = request
	}
	return func(ctx context.Context, actual Approval) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		request, exists := requests[actual.Reference]
		if !exists {
			return fmt.Errorf("POLICY_UPDATE_APPROVAL_EVIDENCE_REQUIRED")
		}
		if actual.Root != root || actual.Target != request.Target || actual.BaselineSHA256 != request.BaselineSHA256 {
			return fmt.Errorf("POLICY_UPDATE_APPROVAL_BINDING_MISMATCH")
		}
		// Apply has already derived and validated the exact target, identity,
		// baseline, proposal and source digests. Bind the independently
		// recorded full request without repeating that validation.
		encoded, err := json.Marshal(request)
		if err != nil || bytesDigest(encoded) != actual.RequestSHA256 {
			return fmt.Errorf("POLICY_UPDATE_APPROVAL_BINDING_MISMATCH")
		}
		return nil
	}, nil
}

// DelegatedRepairAuthorizer consumes exact historical digest repair requests
// recorded under the same committed plan delegation. It neither authorizes a
// policy body change nor substitutes for the ordinary update path.
func DelegatedRepairAuthorizer(root string) (Authorizer, error) {
	root, plan, err := openDelegatedPlan(root)
	if err != nil {
		return nil, err
	}
	requests := make(map[string]RepairRequest, len(plan.Approval.AuthorizedRepairRequests))
	for _, raw := range plan.Approval.AuthorizedRepairRequests {
		var request RepairRequest
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&request); err != nil || strings.TrimSpace(request.ApprovalRef) == "" ||
			!sha256Pattern.MatchString(request.BaselineSHA256) ||
			!sha256Pattern.MatchString(request.PriorSourceSHA256) ||
			!sha256Pattern.MatchString(request.CanonicalSourceSHA256) ||
			!source.Relative(request.Target) ||
			(!strings.HasPrefix(request.Target, "developer/policy/") && !strings.HasPrefix(request.Target, "src/policy/")) {
			return nil, fmt.Errorf("POLICY_UPDATE_APPROVAL_REQUEST_INVALID")
		}
		if _, exists := requests[request.ApprovalRef]; exists {
			return nil, fmt.Errorf("POLICY_UPDATE_APPROVAL_REFERENCE_AMBIGUOUS")
		}
		requests[request.ApprovalRef] = request
	}
	return func(ctx context.Context, actual Approval) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		request, exists := requests[actual.Reference]
		if !exists {
			return fmt.Errorf("POLICY_UPDATE_APPROVAL_EVIDENCE_REQUIRED")
		}
		if actual.Root != root || actual.Target != request.Target ||
			actual.BaselineSHA256 != request.BaselineSHA256 ||
			actual.SourceBefore != request.PriorSourceSHA256 ||
			actual.SourceAfter != request.CanonicalSourceSHA256 ||
			len(actual.ChangedItems) != 0 {
			return fmt.Errorf("POLICY_UPDATE_APPROVAL_BINDING_MISMATCH")
		}
		encoded, err := json.Marshal(request)
		if err != nil || bytesDigest(encoded) != actual.RequestSHA256 {
			return fmt.Errorf("POLICY_UPDATE_APPROVAL_BINDING_MISMATCH")
		}
		return nil
	}, nil
}

func openDelegatedPlan(root string) (string, delegatedPlan, error) {
	var plan delegatedPlan
	root, err := canonicalRepositoryRoot(root)
	if err != nil {
		return "", plan, err
	}
	top, err := gitApproval(root, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", plan, err
	}
	canonical, err := canonicalRepositoryRoot(strings.TrimSpace(string(top)))
	if err != nil {
		return "", plan, err
	}
	relative, err := filepath.Rel(root, canonical)
	if err != nil || relative != "." {
		return "", plan, fmt.Errorf("POLICY_UPDATE_APPROVAL_REPOSITORY_MISMATCH")
	}
	raw, err := gitApproval(root, "show", "--no-textconv", "HEAD:"+DelegatedPlanPath)
	if err != nil {
		return "", plan, err
	}
	if _, err := jsondoc.Decode(raw); err != nil {
		return "", plan, fmt.Errorf("POLICY_UPDATE_APPROVAL_PLAN_INVALID: %w", err)
	}
	if err := json.Unmarshal(raw, &plan); err != nil {
		return "", plan, fmt.Errorf("POLICY_UPDATE_APPROVAL_PLAN_INVALID: %w", err)
	}
	// Implementation_complete records a plan whose implementation was verified
	// but whose committed delegated requests remain the owner-controlled route
	// for later authorized updates and separately authorized digest repairs.
	statusAllowed := plan.Status == "Approval.Scheduled_implementation" ||
		plan.Status == "Approval.In_progress" || plan.Status == "Approval.Implementation_complete"
	if plan.PlanID != "DEV-038-GO-UNIFIED-POLICY-SOURCE-DIGEST-SYNC" || !statusAllowed ||
		!plan.ImplementationAuthorized || plan.Approval.Status != "APPROVED" || !plan.Approval.PolicyMutationAuthorized {
		return "", plan, fmt.Errorf("POLICY_UPDATE_APPROVAL_DELEGATION_UNAVAILABLE")
	}
	return root, plan, nil
}

func gitApproval(root string, args ...string) ([]byte, error) {
	cmd := exec.Command("git", append([]string{"--no-replace-objects", "-C", root}, args...)...)
	raw, err := cmd.Output()
	if err != nil || len(raw) > source.MaxBytes {
		return nil, fmt.Errorf("POLICY_UPDATE_APPROVAL_PLAN_UNAVAILABLE")
	}
	return raw, nil
}
