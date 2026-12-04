# Independent developer Build and verification

- `agent_id` `release_build_verifier`
- Definition `.codex/agents/release_build_verifier.toml`
- Work unit `WU-BR-016`, steps `S03` through `S06`
- Implementation baseline `d97d2949378a7c3019853e3d96b5471f803d49a3`
- Exact product revision used for both Build probes `7c2b25ee8f9fe9a1cb1e9f6bfffccfca73f1f6a2`

`developer/build` binds the local Build command to a selected platform configuration and an exact Git commit. It obtains the canonical package and native engine versions, checks registered product resources, and selects the Go and Rust toolchains. GitHub owns its native ZIP layout. PyPI owns its Wheel metadata, script placement, and RECORD. Each producer checks its own output before returning its platform handoff.

`developer/tests/build/verification` reopens artifact bytes for digest, size, target, committed resource, engine origin, executable format and member coverage checks. GitHub checks its JSON inventory. PyPI checks METADATA, WHEEL and RECORD. Each has a separate installed check that uses a fresh temporary extraction or Python environment and reports results only for checks it ran.

## Verified

- `go -C developer/build test -mod=readonly ./...` compiled all four developer Build packages.
- `go -C developer/tests/build test -mod=readonly -count=1 -v ./pipeline/... ./verification/...` passed the exact-source and platform fixture suites. The baseline resource test validated 139 registered resource members. Tests cover modified digests and Wheel RECORD bytes, mismatched coordinates, a missing application binary and an unexpected developer resource. The executable headers in these fixtures establish structure only.
- `go -C developer/build run ./cmd/ptsip-build --list-targets` enumerated 27 Linux and five Windows architecture rows. On this Windows host, 31 rows lacked a product runtime or installed toolchain pair. The remaining `windows/amd64` row had `x86_64-pc-windows-msvc` installed and remains unverified for actual artifact execution.
- The GitHub ZIP and Windows PyPI Wheel Build entrypoints each rejected exact source `7c2b25ee8f9fe9a1cb1e9f6bfffccfca73f1f6a2` with both unavailable installed Profile assets. The probe supplied scoped Build inputs and produced zero artifact files.

## Open conditions

- The Go Profile reader in `src/ptsip/source_compat/reader.go` still needs `specdata/ptsip-source-profile-0.3.4.schema.json` and `specdata/ptsip-source-profile-0.3.6.schema.json`. Release composition requires their approved supply or an approved change to the installed reader.
- Current installed native diagnostics recognize `windows/amd64` and `linux/amd64`. The remaining compiler-advertised architectures lack verified product runtime support. The Linux PyPI path needs public Linux ABI compatibility evidence. The generic `linux_x86_64` tag describes a local platform and is insufficient for public distribution. [PyPA platform compatibility tags](https://packaging.python.org/en/latest/specifications/platform-compatibility-tags/)
- Operational platform configurations and a runnable artifact are required for installed verification. No publication was performed.
