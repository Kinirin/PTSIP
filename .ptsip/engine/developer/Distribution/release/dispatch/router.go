// Package dispatch selects and invokes the registered platform entrypoint.
package dispatch

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/contractfile"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"
	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

const RoutingPath = ".github/config-release.json"

type Selection struct {
	ConfigPath string
	Entrypoint string
}

func Select(root, platform, operation string) (Selection, error) {
	var expected Selection
	switch platform {
	case "github":
		if !github.SupportsOperation(operation) {
			return Selection{}, fmt.Errorf("unknown GitHub invocation target")
		}
		expected = Selection{github.ConfigPath, "github.CheckConfiguration"}
	case "pypi":
		if !pypi.SupportsOperation(operation) {
			return Selection{}, fmt.Errorf("unknown PyPI invocation target")
		}
		expected = Selection{pypi.ConfigPath, "pypi.InspectDistribution"}
	default:
		return Selection{}, fmt.Errorf("unregistered release platform %q", platform)
	}
	raw, err := contractfile.Read(root, RoutingPath)
	if err != nil {
		return Selection{}, err
	}
	value, err := jsondoc.Decode(raw)
	if err != nil {
		return Selection{}, err
	}
	document, _ := value.(map[string]any)
	platforms, _ := document["platforms"].(map[string]any)
	if len(document) != 1 || platforms == nil {
		return Selection{}, fmt.Errorf("release routing data must contain only the platform map")
	}
	route, _ := platforms[platform].(map[string]any)
	if len(route) != 2 || route["config_path"] != expected.ConfigPath || route["entrypoint"] != expected.Entrypoint {
		return Selection{}, fmt.Errorf("invalid configuration path or invocation entrypoint for %s", platform)
	}
	return expected, nil
}

// Invoke passes only the selected repository context, configuration path, and
// requested operation to the fixed owner. The owner's result and exit code are
// emitted without reinterpretation.
func Invoke(root, platform, operation string, output io.Writer) (int, error) {
	target, err := Select(root, platform, operation)
	if err != nil {
		return 2, err
	}
	encoder := json.NewEncoder(output)
	switch target.Entrypoint {
	case "github.CheckConfiguration":
		result := github.CheckConfiguration(root, target.ConfigPath, operation)
		if err := encoder.Encode(result); err != nil {
			return 2, err
		}
		return result.ExitCode(), nil
	case "pypi.InspectDistribution":
		result := pypi.InspectDistribution(root, target.ConfigPath, operation)
		if err := encoder.Encode(result); err != nil {
			return 2, err
		}
		return result.ExitCode(), nil
	default:
		return 2, fmt.Errorf("unregistered release entrypoint")
	}
}
