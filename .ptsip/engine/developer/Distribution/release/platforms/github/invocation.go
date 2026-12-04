package github

import "errors"

type Failure struct {
	Code   string `json:"code"`
	Detail string `json:"detail"`
}

func (f Failure) Error() string { return f.Code + ": " + f.Detail }

type ContractResult struct {
	ConfigurationValid bool     `json:"configuration_valid"`
	ReleaseAction      string   `json:"release_action"`
	Failure            *Failure `json:"failure,omitempty"`
}

func (result ContractResult) ExitCode() int {
	if result.ConfigurationValid && result.ReleaseAction == "not_executed" && result.Failure == nil {
		return 0
	}
	if result.ConfigurationValid {
		return 3
	}
	return 1
}

func SupportsOperation(operation string) bool {
	switch operation {
	case "validate", "build", "verify", "publish", "api":
		return true
	default:
		return false
	}
}

// CheckConfiguration is the G01 entrypoint. Each later responsibility invokes
// its own owner with the required projection of the validated configuration.
func CheckConfiguration(root, selectedFile, operation string) ContractResult {
	if !SupportsOperation(operation) {
		return ContractResult{ReleaseAction: "not_executed", Failure: &Failure{
			Code: "GITHUB_OPERATION_UNKNOWN", Detail: "unrecognized GitHub contract action",
		}}
	}
	if _, err := LoadConfig(root, selectedFile); err != nil {
		var failure Failure
		if !errors.As(err, &failure) {
			failure = Failure{Code: "GITHUB_CONFIG_INVALID", Detail: "GitHub configuration validation failed"}
		}
		return ContractResult{ReleaseAction: "not_executed", Failure: &failure}
	}
	result := ContractResult{ConfigurationValid: true, ReleaseAction: "not_executed"}
	switch operation {
	case "publish":
		admission := githubPublicationDenied()
		result.Failure = &admission
	case "validate":
	default:
		result.Failure = &Failure{Code: "GITHUB_RESPONSIBILITY_NOT_INVOKED", Detail: "the requested owner is outside configuration validation"}
	}
	return result
}
