module github.com/Kinirin/PTSIP/developer/tests/build

go 1.26

require (
	github.com/Kinirin/PTSIP/.ptsip/engine/developer v0.0.0
	github.com/Kinirin/PTSIP/developer/build v0.0.0
	github.com/Kinirin/PTSIP/developer/tests v0.0.0
	github.com/Kinirin/PTSIP/src/ptsip v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/Kinirin/PTSIP/src/ptsip/common_contract v0.0.0 // indirect
	github.com/dlclark/regexp2 v1.11.0 // indirect
	github.com/pelletier/go-toml/v2 v2.4.3 // indirect
	github.com/santhosh-tekuri/jsonschema/v6 v6.0.3 // indirect
	go.yaml.in/yaml/v3 v3.0.5 // indirect
	golang.org/x/text v0.14.0 // indirect
)

replace (
	github.com/Kinirin/PTSIP/.ptsip/engine/developer => ../../../.ptsip/engine/developer
	github.com/Kinirin/PTSIP/developer/build => ../../build
	github.com/Kinirin/PTSIP/developer/tests => ..
	github.com/Kinirin/PTSIP/src/ptsip => ../../../src/ptsip
	github.com/Kinirin/PTSIP/src/ptsip/common_contract => ../../../src/ptsip/common_contract
)
