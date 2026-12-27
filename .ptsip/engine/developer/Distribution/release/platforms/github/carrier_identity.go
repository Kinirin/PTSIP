package github

import (
	"fmt"
	"strings"
)

// CarrierIdentity is the observed release identity and immutable asset names.
// Keep this shared by the existing caller and independent Publisher.
type CarrierIdentity struct {
	ID         int64
	Tag, Title string
	AssetNames []string
}

// CheckPackageCarrierIdentity guards one package version against another
// source carrier. A native ZIP name or canonical version-note can identify
// the same package version even if mutable release presentation changes.
func CheckPackageCarrierIdentity(rows []CarrierIdentity, tag, version, title string) error {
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
		match := row.Title == title
		for _, name := range row.AssetNames {
			match = match || name == version+".md" ||
				(strings.HasPrefix(name, "ptsip-"+version+"-") && strings.HasSuffix(name, ".zip"))
		}
		if match {
			return fmt.Errorf("package version already has a different source carrier: %s", row.Tag)
		}
	}
	return nil
}
