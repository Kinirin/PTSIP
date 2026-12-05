# Source Profile retirement and Pilot handoff

- `agent_id` `go_retirement`
- Definition `.codex/agents/go_retirement.toml`
- Task WU-14 R01 through R04, coordinated with WU-08
- Baseline `fa0d4b6f001a8e0d411bd147a2752793299f78c6`
- Authority `src/policy/CHANGE/SFP-CHANGE-0001.yaml`, SRC-0009, `SUP_COMPATIBILITY_ORDER_AND_RETIREMENT`, `/legacy_source_profile_retirement`

`src/ptsip/pilot/runner.go` was the single production Go consumer of the four-file `src/ptsip/source_compat/` package. Its generic read opened Profile content after invoking Validation's path-only operation. The replaced Draft path loaded the two private schemas and called Draft Projection coverage. Historical families, pinned schema loading, source-specific field mapping and integrity checks were exclusive to that path. Generic Go contract decoding and the registered non-Draft Profile operations remain available under their existing owners.

Pilot now passes the Discovery observation and exact selected registration to `validation.profile.verify-observation`. It uses one Validation result in the current report after comparing the repository root, package root, full observation, registration and verification scope. Context's before/after snapshot and actual CLI report persistence retain separate responsibilities. The runtime module, both Draft schema inputs, old MANIFEST selections, and exact related Project Profile components and relationships were removed.

## Verification

- `go -C src/ptsip list -mod=readonly -deps . ./app/cmd/ptsip-app` produced no `github.com/Kinirin/PTSIP/src/ptsip/source_compat` import.
- `go -C src/tests/ptsip test -mod=readonly -count=1 -v -run '^(TestNativeProfileObservationVerification|TestGoPilotReportsObservedStateBeforeAnExplicitWrite|TestNativeProfileIdentityRewriteVerification|TestRepositoryNativeProfileBindings)$' .` passed on Windows using the real Go CLI router and native binaries. Verification covers official pp.1.01, pp.1.02, pp.2.00 and pp.3.00, exact result binding, both unsupported Drafts, retained dependency evidence and explicit Pilot report writing. The symlink subcase skipped because the local Windows user lacked symlink privilege.
- The running scope is product source and installed-layout fixtures. Real distribution artifacts and platform installation evidence belong to independent Build verification.
