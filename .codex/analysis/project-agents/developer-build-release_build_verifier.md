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

## Open conditions at the original baseline

- The Go Profile reader in `src/ptsip/source_compat/reader.go` still needs `specdata/ptsip-source-profile-0.3.4.schema.json` and `specdata/ptsip-source-profile-0.3.6.schema.json`. Release composition requires their approved supply or an approved change to the installed reader.
- Current installed native diagnostics recognize `windows/amd64` and `linux/amd64`. The remaining compiler-advertised architectures lack verified product runtime support. The Linux PyPI path needs public Linux ABI compatibility evidence. The generic `linux_x86_64` tag describes a local platform and is insufficient for public distribution. [PyPA platform compatibility tags](https://packaging.python.org/en/latest/specifications/platform-compatibility-tags/)
- Operational platform configurations and a runnable artifact are required for installed verification. No publication was performed.

## Source Profile retirement follow-up

- `agent_id` `release_build_verifier`
- Definition `.codex/agents/release_build_verifier.toml`
- Baseline `fa0d4b6f001a8e0d411bd147a2752793299f78c6`, verified implementation `5b833be8e37f85652f0149019cdcf62421875d46`
- At the baseline, independent Windows amd64 GitHub ZIP and PyPI Wheel Build calls both failed before producing any artifact. The actual `go list -deps` output contained `github.com/Kinirin/PTSIP/src/ptsip/source_compat`. No string guard or legacy verifier was used.
- Initial exact packages from `b8e755725e3463dcb3c934e6aed9dcbe2ef4849c` exposed missing installed resources. The caller follows the execution registry reference from the official engine index. Discovery follows both registered federation references, and Discovery and Validation read the supported Profile operation data. The corrected composition supplies those exact resources and verifies the owner and full manifest and binding coverage. The installed engine check subsequently exposed a reference in the inline Validation operation contract, which was flattened in `72f51a85434837a643408ac48cbd52fd75768d77` while preserving the owner-local schema.
- `go -C developer/tests/build test -mod=readonly -count=1 -v ./...` passed across seven packages on a detached checkout of `5b833be8e37f85652f0149019cdcf62421875d46` and checked 142 committed product resource members.
- On Linux amd64, native PyPI production audits the provisional Wheel bytes and compares the emitted digest. The independent verifier audits a private exact-digest copy, and the isolated installer rechecks its own copy. PyPA auditwheel 6.8.1 reported `manylinux_2_34_x86_64` for the Linux probe Wheel. Its verbose output inspected all nine program files under `.data/scripts` and the embedded Common Contract executable. The same Wheel was rejected for the older `manylinux_2_17_x86_64` label. [PyPA auditwheel](https://github.com/pypa/auditwheel/releases/tag/6.8.1) · [PEP 600](https://peps.python.org/pep-0600/)
- Actual lane verification uses `go -C developer/tests/build test -mod=readonly -count=1 -timeout=35m -v -run '^Test(GitHub|PyPI)NativeBuildAndInstall$' ./verification` with explicit lane and full source SHA. It verifies archive composition, native installed version, all six official engines, Common Contract lookup, four official Profile versions, two retired Draft refusals, exact conformance evidence and stale Profile rejection. [Exact-source Actions run](https://github.com/Kinirin/PTSIP/actions/runs/47531973458)
- All four Actions artifact jobs passed at the verified revision. The measured artifact digests are listed by lane.
  - GitHub Windows amd64, 34,813,987 bytes, `8608ae9dfd98891515957b5ff030c395576b8effadc4a2d889d70d5e70c5d897`. [GitHub Windows job](https://github.com/Kinirin/PTSIP/actions/runs/47531973458/job/145710967871)
  - GitHub Linux amd64 on Ubuntu 24.04, 36,701,332 bytes, `869b359d50dfd0e28512dae1b7bf9f335c991baafc47a7d4b9d0e59e5f870f1a`. [GitHub Linux job](https://github.com/Kinirin/PTSIP/actions/runs/47531973458/job/145710967842)
  - PyPI Windows amd64 Wheel with `win_amd64`, 34,806,022 bytes, `d16c4e1940f34e43387673302de0e0722eeeee4af3c572040e119540409628ec`. [PyPI Windows job](https://github.com/Kinirin/PTSIP/actions/runs/47531973458/job/145710967942)
  - PyPI Linux amd64 Wheel with `manylinux_2_34_x86_64` on Debian Bookworm, 36,698,028 bytes, `735913e0470f587e068f4836b3d6289cd5b502879fa43953fa28d2c45ab879b6`. [PyPI Linux job](https://github.com/Kinirin/PTSIP/actions/runs/47531973458/job/145710967649)
- The verified target scope is Windows amd64 and Linux amd64. Other enumerated architectures lack native build and installed evidence. The platform tasks used isolated Build settings. Operational publisher configuration and G04–G06 dependencies remain independent of this evidence.
- Local Windows amd64 builds from the same detached revision also passed all composition and installed checks. The ZIP SHA-256 was `a8f354ddc00072f47a192fa28fc5c220ba33b1f54ede6a786122d1e189259793` at 34,763,173 bytes. The Wheel SHA-256 was `62e4fa7bda7d84680dfa883078f1641881b151574866681e855b44d3fc100649` at 34,755,208 bytes.
- Local Debian Bookworm amd64 containers passed the same checks for both platforms. The ZIP SHA-256 was `0e525fbc18cc40012af2ad8b118703dd53354dc5027dbebd784e65aea154ff0b` at 36,705,329 bytes. The `manylinux_2_34_x86_64` Wheel matched the CI digest and size above.
