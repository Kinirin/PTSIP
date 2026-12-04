module github.com/Kinirin/PTSIP/developer/build

go 1.26

require github.com/Kinirin/PTSIP/src/ptsip/common_contract v0.0.0

require (
	github.com/Kinirin/PTSIP/.ptsip/engine/developer v0.0.0
	github.com/dlclark/regexp2 v1.11.0 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	golang.org/x/text v0.14.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
)

replace github.com/Kinirin/PTSIP/src/ptsip/common_contract => ../../src/ptsip/common_contract

replace github.com/Kinirin/PTSIP/.ptsip/engine/developer => ../../.ptsip/engine/developer
