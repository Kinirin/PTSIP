package pypi

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"slices"
	"strings"

	"github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/contractfile"
)

// WheelFile records the wheel and the compatibility identity declared by its
// producer. Package metadata and installed behavior require separate checks.
type WheelFile struct {
	Filename      string      `json:"filename"`
	Compatibility WheelTarget `json:"compatibility"`
	Revision      string      `json:"revision"`
	Version       string      `json:"version"`
	BytesSHA256   string      `json:"bytes_sha256"`
}

type WheelProduction struct {
	Project      string
	Release      string
	GitCommit    string
	RequestedTag WheelTarget
}

type WheelChecks struct {
	FilenameAndTagsMatch bool `json:"filename_and_tags_match"`
	BytesMatchDigest     bool `json:"bytes_match_digest"`
}

// WheelHandoff contains producer-validated wheel coordinates. It conveys no
// independent verification or upload decision.
type WheelHandoff struct {
	wheel  WheelFile
	checks WheelChecks
	size   int64
}

func (handoff WheelHandoff) Wheel() WheelFile    { return handoff.wheel }
func (handoff WheelHandoff) Checks() WheelChecks { return handoff.checks }
func (handoff WheelHandoff) Size() int64         { return handoff.size }

func ValidateWheelOutput(request WheelProduction, wheel WheelFile, source io.Reader) (WheelHandoff, error) {
	tag := request.RequestedTag
	if source == nil || request.Project == "" || request.Release == "" || !commitSHA(request.GitCommit) ||
		!validWheelTarget(tag) || wheel.Compatibility != tag || wheel.Revision != request.GitCommit ||
		wheel.Version != request.Release || !wheelFilename(wheel.Filename, request.Project, request.Release, tag) {
		return WheelHandoff{}, Issue{Kind: "wheel-identity-mismatch", Message: "filename and wheel declaration must agree with the requested build"}
	}
	calculated := sha256.New()
	size, err := io.Copy(calculated, source)
	if err != nil || size == 0 || hex.EncodeToString(calculated.Sum(nil)) != wheel.BytesSHA256 {
		return WheelHandoff{}, Issue{Kind: "wheel-bytes-mismatch", Message: "wheel bytes do not match the producer's digest"}
	}
	return WheelHandoff{wheel: wheel, checks: WheelChecks{true, true}, size: size}, nil
}

func commitSHA(value string) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == 20 && hex.EncodeToString(decoded) == value
}

func wheelFilename(name, project, version string, tag WheelTarget) bool {
	if !contractfile.RelativePath(name) || strings.Contains(name, "/") || !strings.HasSuffix(name, ".whl") {
		return false
	}
	parts := strings.Split(strings.TrimSuffix(name, ".whl"), "-")
	if len(parts) != 5 && len(parts) != 6 {
		return false
	}
	if len(parts) == 6 && (parts[2] == "" || parts[2][0] < '0' || parts[2][0] > '9') {
		return false
	}
	n := len(parts)
	return parts[0] == normalizedProject(project) && parts[1] == version &&
		parts[n-3] == tag.PythonTag && parts[n-2] == tag.ABITag && parts[n-1] == tag.PlatformTag
}

func normalizedProject(project string) string {
	fields := strings.FieldsFunc(strings.ToLower(project), func(ch rune) bool {
		return ch == '-' || ch == '_' || ch == '.'
	})
	return strings.Join(fields, "_")
}

type WheelVerificationInput struct {
	Wheel          WheelFile
	ProducerChecks WheelChecks
	InstallChecks  []string
}

func (c Config) VerificationInput(handoff WheelHandoff) (WheelVerificationInput, error) {
	wheel := handoff.Wheel()
	checks := handoff.Checks()
	if !checks.FilenameAndTagsMatch || !checks.BytesMatchDigest || !slices.Contains(c.document.Targets, wheel.Compatibility) {
		return WheelVerificationInput{}, Issue{Kind: "unverified-wheel-handoff", Message: "no producer-checked wheel matches configured PyPI targets"}
	}
	return WheelVerificationInput{wheel, checks, slices.Clone(c.document.Verification.InstallChecks)}, nil
}
