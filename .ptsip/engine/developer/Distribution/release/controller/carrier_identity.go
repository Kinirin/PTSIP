package releasecontroller

import (
	"fmt"
	"strings"
)

// CheckPackageCarrierIdentity prevents a new source-tag carrier for an already
// occupied package identity. Same-source retry is left to ResolveCarrier and
// its immutable asset validation; a different revision is never silently
// accepted as the original source. The registered presentation version note
// is also checked in case a release title has been edited.
func CheckPackageCarrierIdentity(rows []Carrier, tag, version, title string) error {
	if !strings.HasPrefix(tag, "ptsip-release-") || version == "" || title != "PTSIP_Package "+version {
		return fmt.Errorf("invalid package carrier identity")
	}
	same := 0
	for _, row := range rows {
		if row.Tag == tag {
			same++
			if same > 1 || row.ID <= 0 {
				return fmt.Errorf("ambiguous existing source carrier")
			}
			continue
		}
		if !strings.HasPrefix(row.Tag, "ptsip-release-") {
			continue
		}
		match := row.Name == title
		for _, asset := range row.Assets {
			match = match || asset.Name == version+".md"
		}
		if match {
			return fmt.Errorf("package version already has a different source carrier: %s", row.Tag)
		}
	}
	return nil
}
