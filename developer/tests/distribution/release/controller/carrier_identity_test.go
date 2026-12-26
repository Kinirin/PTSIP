package releasecontroller_test

import (
	"testing"

	. "github.com/Kinirin/PTSIP/.ptsip/engine/developer/Distribution/release/controller"
)

func TestPackageCarrierIdentityAcrossRevisions(t *testing.T) {
	const tag = "ptsip-release-aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	const other = "ptsip-release-bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	const version = "0.3.8.abcdef"
	const title = "PTSIP_Package " + version
	cases := []struct {
		name string
		rows []Carrier
		fail bool
	}{
		{name: "new version"},
		{name: "same source draft retry", rows: []Carrier{{ID: 1, Tag: tag, Name: title, Draft: true}}},
		{name: "same source published retry", rows: []Carrier{{ID: 1, Tag: tag, Name: title}}},
		{name: "different source same version", rows: []Carrier{{ID: 1, Tag: other, Name: title}}, fail: true},
		{name: "different source same version draft", rows: []Carrier{{ID: 1, Tag: other, Name: title, Draft: true}}, fail: true},
		{name: "renamed existing release same version note", rows: []Carrier{{ID: 1, Tag: other, Name: "renamed", Assets: []Asset{{Name: version + ".md"}}}}, fail: true},
		{name: "other version", rows: []Carrier{{ID: 1, Tag: other, Name: "PTSIP_Package 0.3.8.123456"}}},
		{name: "duplicate source carriers", rows: []Carrier{{ID: 1, Tag: tag}, {ID: 2, Tag: tag}}, fail: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := CheckPackageCarrierIdentity(tc.rows, tag, version, title); (err != nil) != tc.fail {
				t.Fatalf("want fail=%v got=%v", tc.fail, err)
			}
		})
	}
}
