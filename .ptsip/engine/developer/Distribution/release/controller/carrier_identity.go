package releasecontroller

import "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/platforms/github"

// Delegate the same duplicate guard to the independent GitHub owner rather
// than maintain competing release identity rules.
func CheckPackageCarrierIdentity(rows []Carrier, tag, version, title string) error {
	observed := make([]github.CarrierIdentity, 0, len(rows))
	for _, row := range rows {
		item := github.CarrierIdentity{ID: row.ID, Tag: row.Tag, Title: row.Name}
		for _, asset := range row.Assets {
			item.AssetNames = append(item.AssetNames, asset.Name)
		}
		observed = append(observed, item)
	}
	return github.CheckPackageCarrierIdentity(observed, tag, version, title)
}
