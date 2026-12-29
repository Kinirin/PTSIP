<p align="right">English | <a href="docs/translated/README.ko.md">한국어</a></p>

# PTSIP — Primary Lifecycle Ownership and Responsibility Isolation Policy

**PTSIP is a policy-driven harness engineering system for proactive coding-agent environments built around user-defined project intent.**

PTSIP supports vibe coding and software engineering by representing design intent, functional objectives, architectural responsibilities, policies, plans and authorization boundaries as machine-readable project information. It separates deterministic processing from judgments requiring AI reasoning, so agents can reuse established decisions rather than repeatedly reconstructing context.

Users retain ownership of their projects, technology choices, directory structures, policies and data. Progressive automation is a design objective, not a guarantee of unattended execution or measured cost savings.

> **Purpose precedes reuse.** Determine why a responsibility exists and which lifecycle owns it before optimizing how code is shared.

## Published release and component versions

Published Package 0.3.9 is a corrective maintenance release of the 0.3.8 product generation. It targets the unintended distribution of internal policy documents without changing the official engine or Tool versions. See [GitHub Releases](https://github.com/Kinirin/PTSIP/releases) and [PyPI](https://pypi.org/project/PTSIP/) for actual publication status and available artifacts.

<!-- ptsip:declared-versions:start -->
### Current source declarations

These are source declarations; publication evidence is recorded separately above. The 1.0.0 development branch retains its pre-existing source version declarations until version synchronization is separately approved.

| Component | Declared version |
| --- | --- |
| `engine.context` | `2.2.0` |
| `engine.discovery` | `3.6.0` |
| `engine.execution` | `3.0.0` |
| `engine.projection` | `2.5.0` |
| `engine.storage` | `3.0.0` |
| `engine.validation` | `4.5.0` |
| `package` | `0.3.8` |
| `profile` | `pp.3.00` |
| `tool` | `T.0.3.8.b3` |
<!-- ptsip:declared-versions:end -->

[Latest published GitHub Package release note](https://github.com/Kinirin/PTSIP/releases/tag/ptsip-release-3b9b0952ab559b1234abe3fd8cde97a867750437)

## Quick start

Python 3.11 or later is required. Select a compatible Wheel from the published release files for your platform. For the published 0.3.9 release, install it in an active virtual environment:

```sh
python -m pip install --only-binary=:all: "PTSIP==0.3.9"
python -m pip show PTSIP
ptsip --version
```

The package and Tool versions identify different components. Consult the [PyPI files](https://pypi.org/project/PTSIP/#files) or [GitHub Releases](https://github.com/Kinirin/PTSIP/releases) for actual platform tags and hashes. A downloaded compatible Wheel can also be installed with `python -m pip install <downloaded-wheel>`. A Profile archive is not a native installer.

The 0.3.8 release has Windows amd64, Linux amd64 and Linux arm64 native artifacts. The 0.3.9 release also provides these three native Wheel targets; consult the published artifacts for exact compatibility. For native ZIP packages, extract the matching OS/CPU release archive and follow its documented executable layout.

## Classification technology

PTSIP separates specification, approved decision authority, project-owned architecture declarations and observed conformance evidence. Evidence is not architecture authority. Policy, plan and implementation remain distinct responsibilities.

The five-classification model documented for the 0.3.8 Tool generation is:

| Classification | Meaning |
| --- | --- |
| `PRODUCT` | Product lifecycle responsibility |
| `DEVELOPMENT_TOOLING` | Development lifecycle support |
| `DELIVERY` | Release, packaging, publication and deployment |
| `OPERATIONS` | Ongoing post-delivery operation and maintenance |
| `NEUTRAL_CONTRACT` | Non-executable, non-owning contract responsibility with independent governance |

Classification follows lifecycle obligations, not filenames, directories, languages or frameworks. `UNKNOWN`, `CONFLICT`, `INCOMPLETE` and `PENDING` are not additional classifications. Historical `TOOLCHAIN` input must not be blindly rewritten as `DEVELOPMENT_TOOLING`.

Responsibility Map v2 separates classification, roles, typed relationships and provenance. Its documented roles are `IMPLEMENTATION`, `VERIFICATION`, `AUTOMATION`, `CONFIGURATION`, `DOCUMENTATION` and `GOVERNANCE`. Relationships include `IMPORTS`, `LINKS`, `LOADS`, `INVOKES`, `READS`, `GENERATES`, `BUILDS`, `PACKAGES`, `PUBLISHES`, `DEPLOYS`, `VERIFIES`, `MANAGES`, `DOCUMENTS`, `SPECIFIES` and `GOVERNS`.

The documented source modes are `explicit`, `template` and `hybrid`. Materialization produces a derived Effective Responsibility Map without transferring architecture authority. Template selection and project overrides remain explicit; provenance and digests do not establish ownership.

## Profile selection and adoption

When repository-local configuration is persisted, [`.ptsip/index.json`](.ptsip/index.json) routes canonical namespaces and [`.ptsip/profiles/index.json`](.ptsip/profiles/index.json) selects the active Profile through `default_profile`. Repository-root `ptsip.yaml` is historical migration/compatibility input, not a second active declaration authority.

Inspect registered engine compatibility using the documented CLI route:

```sh
ptsip engines compatibility --json
```

Profile generation, validation and migration do not authorize adoption or overwrite user intent. Optional GitHub-coordinated decision authority uses `refs/heads/ptsip-policy` only when configured. Coordination failure must not silently transfer authority to an unrelated store.

### Machine-readable project contracts

The [schema registry](src/ptsip/schemas/config.json) registers public Policy and Plan structures, Project Profile schemas and responsibility-authority contracts (`RA_list`, `RAC_list`, `AEC_list`). Common Contract registry revision `v2` and RBAC version `ver.1.0` are independently declared in [src/VERSION](src/VERSION).

- Policy contracts represent identity, lifecycle, content and rules.
- Plan contracts represent identity, lifecycle and work units.
- Project Profile pp.3.00 represents project-owned architecture information and supports discovery, validation, transition checks and registered migration from pp.2.00.
- RA, RAC and AEC contracts support structured responsibility and authority information and reference validation.

Use the applicable registered request and response contracts when invoking operations. Semantic decisions, unsupported migrations and project adoption remain subject to user authority. Internal PTSIP development policies are not consumer project policies.

## Native foundation Engine

The Go-based Tool provides a common entry point for registered native operations. Six independently built Rust engines implement distinct responsibilities using language-neutral contracts, manifests, execution bindings and transport definitions. Common Contract provides registered contract lookup, structural validation and compatibility assessment. Registration and structural validity do not grant execution authority.

| Engine | Registered responsibility | Representative operations |
| --- | --- | --- |
| Context | Context acquisition, loading, dependency ordering, repository snapshots | `context.load`, `context.order-dependencies`, `context.repository.snapshot` |
| Discovery | Contract resolution, registry and invocation checks, environment and Profile discovery | `discovery.resolve`, `discovery.check-environment`, `discovery.profile.catalog` |
| Execution | Bounded invocation, attempt and stop assessment | `execution.invoke`, `execution.assess-attempt`, `execution.assess-stop` |
| Projection | Selection, rendering, Profile metadata and registered migration | `projection.select`, `projection.render`, `projection.migration.pp200-to-pp300` |
| Storage | Contract-bound provider mediation and invocation | `storage.mediate`, `storage.invoke` |
| Validation | Schema, contract, typed I/O, planning, policy, RBAC and Profile checks | `validation.schema`, `validation.policy.rules`, `validation.rbac.references` |

The [official engine index](src/ptsip/engines/index.json) declares 51 operations across these engines. Planning operations belong to the applicable engines; there is no separately registered Planning Engine. Registered capabilities are not a claim that every possible input or integration is supported.

### Validation and limitations

The native Validation engine supports contract-specific checks in addition to structural schema validation. For example, `validation.policy.identity`, `validation.policy.rules` and `validation.rbac.references` address separate responsibilities. A valid schema result does not prove semantic correctness, authorization or complete project conformance. Missing required evidence is not a pass.

PTSIP remains experimental. Support claims are bounded by registered contracts, actual artifacts and verified execution conditions. External providers and project-specific semantic migration may require additional integration or AI assistance.

Internal Support Feature Policy documents are not supplied by 0.3.9. Installed validation that requires those policy references reports unresolved rather than treating missing evidence as valid.

### Detailed technical documentation

- [Release history](docs/releasenote/README.md)
- [Official engine index](src/ptsip/engines/index.json)
- [Schema registry](src/ptsip/schemas/config.json)
- [Schema reference validation](docs/validation-schema-references.md)
- [Documentation formatting and archive contract](.ptsip/contracts/release/Platform/Common/releasenote.json)

## License authority

PTSIP licensing authority is contained exclusively under [`License-Authority/`](License-Authority/). The machine-readable entry point is [`License-Authority/license-authority.yaml`](License-Authority/license-authority.yaml), and the controlling legal text is [`License-Authority/LICENSE.md`](License-Authority/LICENSE.md).

The canonical effective time currently declared by the License Authority is `2026-09-15T00:00:00Z` (UTC).

License-related wording elsewhere is informational and does not modify or become incorporated into the License. Entry uses only the triggers declared by `License-Authority/license-authority.yaml`.

### Language and project status

This English README is the canonical project overview. [Localized documentation](docs/translated/) is regenerated on `main` using the registered Argos Translate workflow; translations do not override the English overview or machine-readable policy.
