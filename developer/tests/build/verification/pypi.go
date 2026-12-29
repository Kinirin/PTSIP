package verification

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/csv"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	platform "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/pypi"
	"github.com/Kinirin/PTSIP/developer/build"
	wheelbuild "github.com/Kinirin/PTSIP/developer/build/pypi"
)

var (
	manyLinuxX8664   = regexp.MustCompile(`^manylinux_[1-9][0-9]*_(0|[1-9][0-9]*)_x86_64$`)
	manyLinuxAArch64 = regexp.MustCompile(`^manylinux_[1-9][0-9]*_(0|[1-9][0-9]*)_aarch64$`)
)

// PyPI independently verifies the Wheel format, RECORD, source inputs, and
// the native ABI claim in a selected manylinux tag.
func PyPI(ctx context.Context, artifact string, requested platform.WheelVerificationInput, source *build.Source, selection build.Composition) (platform.IndependentlyCheckedWheel, error) {
	candidate := requested.Wheel
	if candidate.Revision != source.Revision || candidate.Version != source.Versions.DistributionVersion() {
		return platform.IndependentlyCheckedWheel{}, fmt.Errorf("Wheel coordinates differ from the selected source")
	}
	info, err := wheelbuild.ProjectMetadata(source)
	if err != nil {
		return platform.IndependentlyCheckedWheel{}, err
	}
	normalized := strings.Join(strings.FieldsFunc(strings.ToLower(info.Name), func(r rune) bool { return r == '-' || r == '_' || r == '.' }), "_")
	qualified := normalized + "-" + candidate.Version
	target := build.Target{OS: candidate.Compatibility.NativeTarget.OS, Architecture: candidate.Compatibility.NativeTarget.Architecture}
	platformTag := ""
	switch target {
	case build.Target{OS: "windows", Architecture: "amd64"}:
		platformTag = "win_amd64"
	case build.Target{OS: "linux", Architecture: "amd64"}:
		if manyLinuxX8664.MatchString(candidate.Compatibility.PlatformTag) {
			platformTag = candidate.Compatibility.PlatformTag
		}
	case build.Target{OS: "linux", Architecture: "arm64"}:
		if manyLinuxAArch64.MatchString(candidate.Compatibility.PlatformTag) {
			platformTag = candidate.Compatibility.PlatformTag
		}
	}
	tag := "py3-none-" + platformTag
	if platformTag == "" || candidate.Compatibility.PythonTag != "py3" || candidate.Compatibility.ABITag != "none" ||
		candidate.Compatibility.PlatformTag != platformTag || candidate.Filename != qualified+"-"+tag+".whl" {
		return platform.IndependentlyCheckedWheel{}, fmt.Errorf("Wheel filename or compatibility identity differs")
	}
	size, err := inspectZIP(artifact, candidate.Filename, candidate.BytesSHA256, func(contents files) error {
		dist := qualified + ".dist-info/"
		product, err := verifyProduct(contents, packageInputs{source, selection, target, "", qualified + ".data/scripts/", dist + "ptsip-engines.json", dist + "licenses/"})
		if err != nil {
			return err
		}
		metadata, err := contents.read(dist + "METADATA")
		if err != nil {
			return err
		}
		msg, err := mail.ReadMessage(bytes.NewReader(metadata))
		if err != nil {
			return err
		}
		for key, value := range map[string]string{"Metadata-Version": "2.4", "Name": info.Name, "Version": candidate.Version,
			"Requires-Python": info.RequiresPython, "Summary": info.Description, "License-Expression": info.License} {
			if value == "" {
				continue
			}
			values := msg.Header[key]
			if len(values) != 1 || values[0] != value {
				return fmt.Errorf("Wheel metadata differs in %s", key)
			}
		}
		description, err := io.ReadAll(msg.Body)
		if err != nil || !slices.Equal(msg.Header["Description-Content-Type"], []string{"text/markdown"}) || !bytes.Equal(description, []byte(info.Readme)) {
			return fmt.Errorf("Wheel project description differs from exact committed README")
		}
		if !slices.Equal(msg.Header["Requires-Dist"], info.Dependencies) {
			return fmt.Errorf("Wheel dependency metadata differs")
		}
		licenses, err := source.LicenseResources()
		if err != nil {
			return err
		}
		if len(msg.Header["License-File"]) != len(licenses) {
			return fmt.Errorf("Wheel license metadata differs")
		}
		for name := range licenses {
			if !slices.Contains(msg.Header["License-File"], name) {
				return fmt.Errorf("Wheel metadata lacks license %s", name)
			}
		}
		body, err := contents.read(dist + "WHEEL")
		if err != nil {
			return err
		}
		manifest, err := mail.ReadMessage(bytes.NewReader(append(body, '\n')))
		if err != nil {
			return err
		}
		if !slices.Equal(manifest.Header["Tag"], []string{tag}) || manifest.Header.Get("Wheel-Version") != "1.0" ||
			manifest.Header.Get("Root-Is-Purelib") != "false" {
			return fmt.Errorf("Wheel format metadata differs")
		}
		recordPath := dist + "RECORD"
		product[dist+"METADATA"] = true
		product[dist+"WHEEL"] = true
		product[recordPath] = true
		if err := verifyMembers(contents, product); err != nil {
			return err
		}
		record, err := contents.read(recordPath)
		if err != nil {
			return err
		}
		reader := csv.NewReader(bytes.NewReader(record))
		reader.FieldsPerRecord = 3
		rows, err := reader.ReadAll()
		if err != nil {
			return err
		}
		if len(rows) != len(product) {
			return fmt.Errorf("Wheel RECORD lacks exact archive coverage")
		}
		seen := map[string]bool{}
		for _, row := range rows {
			name := row[0]
			if !product[name] || seen[name] {
				return fmt.Errorf("unexpected or duplicated Wheel RECORD member %q", name)
			}
			seen[name] = true
			if name == recordPath {
				if row[1] != "" || row[2] != "" {
					return fmt.Errorf("Wheel RECORD self entry contains integrity fields")
				}
				continue
			}
			raw, err := contents.read(name)
			if err != nil {
				return err
			}
			digest := sha256.Sum256(raw)
			if row[1] != "sha256="+base64.RawURLEncoding.EncodeToString(digest[:]) || row[2] != strconv.Itoa(len(raw)) {
				return fmt.Errorf("Wheel RECORD integrity differs for %s", name)
			}
		}
		return nil
	})
	if err != nil {
		return platform.IndependentlyCheckedWheel{}, err
	}
	if target.OS == "linux" {
		if err := verifyLinuxABI(ctx, artifact, candidate); err != nil {
			return platform.IndependentlyCheckedWheel{}, err
		}
	}
	return platform.IndependentlyCheckedWheel{Wheel: candidate, MeasuredSize: size, ContentsPassed: true}, nil
}

func verifyLinuxABI(ctx context.Context, artifact string, candidate platform.WheelFile) error {
	dir, err := os.MkdirTemp("", "ptsip-wheel-verify-abi-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	verified := filepath.Join(dir, candidate.Filename)
	if err := copyFile(artifact, verified); err != nil {
		return err
	}
	if _, err := inspectZIP(verified, candidate.Filename, candidate.BytesSHA256, func(files) error { return nil }); err != nil {
		return err
	}
	return wheelbuild.AuditLinuxWheel(ctx, verified, candidate.Compatibility.PlatformTag)
}
