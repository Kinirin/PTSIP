# Profile verification after Draft source retirement

- `agent_id` `engine_analysis`
- Definition `.codex/agents/engine_analysis.toml`
- Work unit `WU-14`, R02 and R03 with the Validation and registration portions of R04
- Examined revision `fa0d4b6f001a8e0d411bd147a2752793299f78c6`
- Approved plan `src/planning/0.3.8/ptsip-schema-centralization.plan.json`, `legacy_source_profile_retirement`
- Effective policy `src/policy/CHANGE/SFP-CHANGE-0001.yaml`, `SUP_COMPATIBILITY_ORDER_AND_RETIREMENT`, `SRC-0009`

`discovery.profile.candidates` observes the raw content digest and declared Profile identity. `discovery.profile.contract` selects the registered Profile contract. `validation.profile.verify-observation` independently resolves the owner-relative path, reads and decodes the same bounded bytes, checks the observed identity and SHA-256, and re-resolves and verifies the selected contract against the pinned registered resource. Validation checks the current registration, Profile support and source files for changes during the operation.

The owner-local result contract is `src/ptsip/engines/validation/src/schemas/profile-observation.schema.json`. A successful result binds the validated Profile data and `REGISTERED_PROFILE_CONFORMANCE` scope to both input roots, the Discovery observation and the selected contract ID, version, resource and SHA-256. The existing Go Pilot checks those fields and uses the result within the same run. An invalid result has diagnostics and a null evidence field. The native result gives no execution permission.

The shared engine index and capability owner map register the Verification operation and omit the three retired Draft-only Projection operations. The Validation catalog omits the two retired Draft bridges. Supplying those Draft labels through explicit Profile transition and convergence inputs does not restore support. Discovery retains Profile selection. Projection retains official `pp.2.00` to `pp.3.00` transformation. Context retains repository snapshots. Execution retains its own authorization and effect responsibilities. Storage retains its existing responsibilities.

Validation and Projection manifest bindings, the derived snapshot and the dependency graph match the updated contract bytes. The operation entrypoint does not change engine versions, capability versions or execution bindings.

The registered transport embeds an inline expansion of the owner-local input and output definitions. This preserves the native Schema pin and satisfies Discovery's closed-schema verification for installed engines.

## Verification

- `cargo test --locked --manifest-path src/ptsip/engines/validation/Cargo.toml` passed all 29 Rust tests.
- `go -C src/tests/ptsip test -mod=readonly -count=1 -run '^Test(NativeProfileObservationVerification|NativeProfileIdentityRewriteVerification|ValidationProfileNative|NativeEngineSchemaOwnershipAndImmutableSources)$' .` passed with the Go router and native engine binaries. Tests exercise the four retained Profile versions, exact observation and registered schema identity, malformed input, owner-root escape and stale-file rejection. They preserve the existing read-only identity rewrite verification.
- `go -C developer/tests test -mod=readonly -count=1 -run '^TestSourceBoundDiscoveryRejectsStalenessAndPreservesIndependentSelection$' ./engines` verified the closed transport and current source bindings through Discovery's native all-engine registry operation.
- Actual distribution, clean installation and final GitHub Actions are tracked by the product and developer plans with the tested commit.
