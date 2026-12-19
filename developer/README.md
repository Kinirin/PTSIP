# PTSIP developer workflow and repository map

| Path | Responsibility |
| --- | --- |
| [`.ptsip/`](../.ptsip/) | Consumer-repository indexes, profiles, Context; Task/runtime are reserved |
| [`src/policy/index.yaml`](../src/policy/index.yaml) | Current Support Feature policy registry (`ACTIVE`/`DRAFT`/`RETIRED`) |
| [`developer/policy/`](../developer/policy/) | Developer machine policy and bindings |
| [`developer/planning/`](../developer/planning/) and [`planning/`](../planning/) | Policy-derived execution plans, work units and historical records |
| [`developer/build/`](../developer/build/) | Developer build and native package assembly |
| [`.ptsip/engine/developer/`](../.ptsip/engine/developer/) | Repository-local developer tooling and contract-bound document processing |
| [`.ptsip/contracts/`](../.ptsip/contracts/) | Repository-local developer and release contracts |
| [`src/ptsip/`](../src/ptsip/) | Python Consumer Tool, conformance, profile materialization and engines contracts |
| [`src/ptsip/engines/`](../src/ptsip/engines/) | Six independently owned native engine implementations/contracts |
| [`src/tests/`](../src/tests/) and [`developer/tests/`](../developer/tests/) | Consumer, developer and native verification |
| [`registry/`](../registry/) and [`schemas/`](../schemas/) | Specification registries and schemas |
| [`.github/workflows/`](../.github/workflows/) | Test, release and README translation workflows |
| [`docs/releasenote/`](../docs/releasenote/) | Tool, Project Profile and Specification release records |

For coding agents, [`AGENTS.md`](../AGENTS.md) is an entry projection **not** an alternative policy authority. Policies govern plans, plans govern implementation; lower levels must not silently change an authoritative decision. See [CONTRIBUTING.md](../CONTRIBUTING.md).

Bounded dependency analysis and validation planning are advisory and do not replace current architecture declarations or exact-source release validation:

```powershell
ptsip dependency analyze .
ptsip dependency review-pack . --max-items 8 --max-context-bytes 12000
ptsip dependency validation-plan . --changed src/ptsip/dependency_analysis.py --json
```

Release preparation, verification and publication admission remain distinct responsibilities in [`.github/workflows/tooling-release.yml`](../.github/workflows/tooling-release.yml). Documentation, tests, workflow or Tool-only changes do not themselves change the immutable Specification revision.

See the [release record index](../docs/releasenote/README.md) for historical records.
