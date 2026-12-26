package history

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/src/ptsip/common_contract/jsondoc"
)

// producerReport is the existing Build Output.MarshalJSON projection.
// WheelPath is diagnostic only and is never opened.
type producerReport struct {
	WheelPath string           `json:"wheel_path"`
	Wheel     pypi.WheelFile   `json:"wheel"`
	Checks    pypi.WheelChecks `json:"production_checks"`
	Size      int64            `json:"size"`
}

func strictReport(raw []byte, result any) error {
	actual, err := jsondoc.Decode(raw)
	if err != nil {
		return fmt.Errorf("invalid or duplicate-key measurement report: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(result); err != nil {
		return fmt.Errorf("invalid measurement report structure: %w", err)
	}
	// Go's JSON decoder accepts case-insensitive aliases and null for some
	// scalar fields. Compare with the exact existing serialization shape
	// to reject missing/aliased fields or values that were silently coerced.
	canonical, err := json.Marshal(result)
	if err != nil {
		return err
	}
	expected, err := jsondoc.Decode(canonical)
	if err != nil || !reflect.DeepEqual(actual, expected) {
		return fmt.Errorf("measurement report differs from existing serialization")
	}
	return nil
}

func readReports(raw []byte) (producerReport, pypi.IndependentlyCheckedWheel, error) {
	var producer producerReport
	var independent pypi.IndependentlyCheckedWheel
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil || len(archive.File) != 2 {
		return producer, independent, fmt.Errorf("expected exactly two measurement archive members")
	}
	seen := map[string]bool{}
	for _, file := range archive.File {
		const maxReport = 1 << 20
		if (file.Name != "producer.json" && file.Name != "independent.json") || seen[file.Name] ||
			!file.Mode().IsRegular() || file.UncompressedSize64 > maxReport {
			return producer, independent, fmt.Errorf("unexpected, unsafe or duplicate measurement member")
		}
		seen[file.Name] = true
		stream, err := file.Open()
		if err != nil {
			return producer, independent, err
		}
		body, readErr := io.ReadAll(io.LimitReader(stream, maxReport+1))
		closeErr := stream.Close()
		if readErr != nil || closeErr != nil || len(body) > maxReport {
			return producer, independent, fmt.Errorf("unreadable measurement archive member")
		}
		switch file.Name {
		case "producer.json":
			err = strictReport(body, &producer)
		case "independent.json":
			err = strictReport(body, &independent)
		}
		if err != nil {
			return producer, independent, err
		}
	}
	return producer, independent, nil
}

// CheckReports validates consistency, not authenticity of the report supplier.
// Never promote these results to admitted History evidence without the
// independent provenance gate in the service consumer.
func CheckReports(config pypi.Config, project, version, revision, filename, digest string, target pypi.WheelTarget,
	raw, wheelBytes []byte,
) (pypi.WheelHandoff, pypi.IndependentlyCheckedWheel, error) {
	producer, independent, err := readReports(raw)
	if err != nil {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, err
	}
	wheel := producer.Wheel
	if wheel.Filename != filename || wheel.Version != version || wheel.Revision != revision ||
		wheel.BytesSHA256 != digest || wheel.Compatibility != target || producer.Size <= 0 {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, fmt.Errorf("producer coordinates differ from selected publication")
	}
	handoff, err := pypi.ValidateWheelOutput(pypi.WheelProduction{Project: project, Release: version, GitCommit: revision, RequestedTag: target},
		wheel, bytes.NewReader(wheelBytes))
	if err != nil {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, err
	}
	if handoff.Checks() != producer.Checks || handoff.Size() != producer.Size {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, fmt.Errorf("producer checks or measured size differs")
	}
	if err := config.CheckIndependentWheel(handoff, independent); err != nil {
		return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, err
	}
	for _, passed := range independent.InstallResults {
		if !passed {
			return pypi.WheelHandoff{}, pypi.IndependentlyCheckedWheel{}, fmt.Errorf("independent install report contains a failed check")
		}
	}
	return handoff, independent, nil
}
