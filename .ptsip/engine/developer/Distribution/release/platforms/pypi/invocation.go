package pypi

import "errors"

type Issue struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
}

func (i Issue) Error() string { return i.Kind + ": " + i.Message }

type DistributionCheck struct {
	Validation         string  `json:"validation"`
	OperationPerformed bool    `json:"operation_performed"`
	Issues             []Issue `json:"issues,omitempty"`
}

func (result DistributionCheck) ExitCode() int {
	if result.Validation == "accepted" && !result.OperationPerformed && len(result.Issues) == 0 {
		return 0
	}
	if result.Validation == "accepted" {
		return 4
	}
	return 2
}

func SupportsOperation(operation string) bool {
	switch operation {
	case "validate", "build", "verify", "publish", "api":
		return true
	default:
		return false
	}
}

// InspectDistribution validates the selected index's input contract without
// executing an upload, query, build, or verification.
func InspectDistribution(root, selectedFile, operation string) DistributionCheck {
	if !SupportsOperation(operation) {
		return DistributionCheck{Validation: "rejected", Issues: []Issue{{
			Kind: "unknown-distribution-operation", Message: "unrecognized PyPI contract action",
		}}}
	}
	if _, err := LoadConfig(root, selectedFile); err != nil {
		var issue Issue
		if !errors.As(err, &issue) {
			issue = Issue{Kind: "invalid-index-settings", Message: "PyPI settings validation failed"}
		}
		return DistributionCheck{Validation: "rejected", Issues: []Issue{issue}}
	}
	result := DistributionCheck{Validation: "accepted"}
	switch operation {
	case "publish":
		result.Issues = []Issue{pypiUploadDenied()}
	case "validate":
	default:
		result.Issues = []Issue{{Kind: "distribution-owner-not-invoked", Message: "the requested responsibility is outside settings validation"}}
	}
	return result
}
