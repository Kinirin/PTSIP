<p align="right">English | <a href="docs/translated/README.ko.md">한국어</a></p>

# PTSIP — Primary Lifecycle Ownership and Responsibility Isolation Policy

**PTSIP is a policy-driven harness engineering system designed to establish and progressively optimize proactive coding-agent environments around user-defined project intent.**

It supports vibe coding by structuring design intent, functional objectives, architectural responsibilities, policies and authorization boundaries into machine-readable project information. These foundations support policy-conformant reasoning, planning, implementation and verification.

Contract-driven automation aims to reduce repetitive agent work, repeated reasoning, avoidable dependencies and unnecessary expansion of decisions or work scope. Project-specific context and reusable decisions help agents avoid reconstructing the same information or repeatedly requesting user intervention.

PTSIP separates deterministic operations from judgments that require AI reasoning. Its goal is to enable agents to work proactively within authorized boundaries while preserving user authority, project independence and freedom of technology and directory structure. Progressive optimization is a design objective, not a guarantee of unattended execution or measured cost savings.

> **Purpose precedes reuse.** Determine why a responsibility exists and which lifecycle owns it before optimizing how code is shared.

## Published release and component versions

The **published PTSIP beta is `0.3.8b5`** (October 18, 2026). This PyPI distribution installs the Tool, Project Profile and all seven registered native engines as one complete Package.

| Identity | Published `PTSIP==0.3.8b5` |
| --- | --- |
| PTSIP_Package composition | `0.3.8.adee8b` |
| PTSIP_Tool | `T.0.3.8.b5` |
| Project Profile | `pp.1.02` |
| Context / Projection engines | `0.2.1` |
| Storage / Discovery / Planning / Execution engines | `0.3.1` |
| Validation engine | `0.3.3` (capability contract `4.0.0`) |

**Formal release target versus published artifacts:** the intended formal Package release is `0.3.8`, with Tool `T.0.3.8`, Project Profile `pp.3.00` and six native engines. The current source still declares Tool `T.0.3.8.b3`; the formal target is not a publication claim. The published b5 artifacts were released from `dev/0.3.8b2` and remain historical. The Planning Engine is not included in the formal PTSIP 0.3.8 release configuration.

Package composition, Tool, each engine and Project Profile retain independent identities. See the [b5 Package release note](docs/releasenote/PTSIP_Package/0.3.8.adee8b.md), [b5 Tool release note](docs/releasenote/tool/T.0.3.8.b5.md), [immutable GitHub Release](https://github.com/Kinirin/PTSIP/releases/tag/ptsip-release-912a2b4956e856bec709cadc322cbd68588cdd5b) and [Tool release history](docs/releasenote/tool/README.md). Release verification and publication remain governed by the existing [release workflow](.github/workflows/tooling-release.yml); documentation updates do not constitute new publication evidence.

<!-- ptsip:declared-versions:start -->
### Current source declarations

These are source declarations; publication evidence is recorded separately above.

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

English change records:

- [docs/releasenote/PTSIP_Package/0.3.8.md](docs/releasenote/PTSIP_Package/0.3.8.md)
- [docs/releasenote/project-profile/pp.3.00.md](docs/releasenote/project-profile/pp.3.00.md)
- [docs/releasenote/tool/T.0.3.8-b3.md](docs/releasenote/tool/T.0.3.8-b3.md)
<!-- ptsip:declared-versions:end -->

## Quick start

Requires Python **3.11 or newer**. These commands use PowerShell; the basic CLI commands also work in other shells.

Install the **published `0.3.8b5` prerelease explicitly** (an unpinned pip command can prefer a stable release):

```powershell
python -m pip install --upgrade "PTSIP==0.3.8b5"
ptsip --version
ptsip spec
python -m pip show PTSIP
```

For the normally selected stable release instead, use `python -m pip install --upgrade PTSIP`. The pinned command above is required when you specifically want b5; `pip show` reports the installed PyPI version, while Tool and engine identities remain independent.

To develop this repository directly:

```powershell
git clone https://github.com/Kinirin/PTSIP.git
cd PTSIP
python -m pip install -e ".[dev]"
```

Start with read-only or diagnostic operations before changing a Project Profile:

```powershell
ptsip doctor .
ptsip inspect .
ptsip pilot .
ptsip validate .
ptsip conform .
```

`validate` checks declarations. `conform` evaluates applicable architecture requirements against observed evidence. A valid profile is not proof of conformance; consult the installed CLI help for exact supported options.

## Classification technology

### Policy-driven reasoning and controlled autonomy

PTSIP retains the authority order of policy, plan and implementation while supporting reasoning about policy applicability, logical relationships, dependencies and the reasoning process itself. Coding agents can use project context and registered contracts to derive policy-conformant plans and implement within authorized scope. Deterministic checks and reusable decisions reduce repeated reasoning; unresolved semantic judgments remain with the agent or the user according to authority. This is a supported design approach, not a claim that a native engine independently performs all AI reasoning or grants approval.

### What the system keeps separate

| Authority/evidence plane | Responsibility |
| --- | --- |
| Specification | Normative requirements and their immutable revision |
| Decision Authority | Explicit approved architectural answers and their coordination |
| Source Project Profile / Responsibility Map | Project-owned architecture declarations |
| Observations and conformance | Actual repository/artifact behavior and rule evaluation |

**Evidence is not architecture authority.** File paths, packages, heuristics, templates, AI confidence and observed imports can inform review; none may silently create lifecycle ownership. The tool never treats an `INCOMPLETE` result as a pass.

### Primary lifecycle ownership

Canonical Tool `0.3.8a5` classifications remain exactly:

| Classification | Meaning |
| --- | --- |
| `PRODUCT` | Responsibility primarily owned by the Product lifecycle. |
| `DEVELOPMENT_TOOLING` | Development-lifecycle responsibility used to create, inspect, validate, transform, generate, migrate, analyze, test, or otherwise support development. |
| `DELIVERY` | Responsibility for release preparation, packaging, publication, promotion, distribution, or deployment to the delivery destination. |
| `OPERATIONS` | Ongoing post-delivery responsibility for health, recovery, reconciliation, maintenance, and operation. |
| `NEUTRAL_CONTRACT` | Deliberately non-executable, non-owning contract responsibility with lifecycle-independent governance. |

`UNKNOWN`, `CONFLICT`, `INCOMPLETE`, `PENDING`, confidence values, and migration states are workflow/evaluation states, not additional classifications.

#### Tool 0.3.5 compatibility boundary

Tool `0.3.5` historically used:

```text
PRODUCT
TOOLCHAIN
NEUTRAL_CONTRACT
```

Tool `0.3.8a5` preserves the five-classification model established by Tool `0.3.6`. `TOOLCHAIN` is therefore **legacy Tool `0.3.5` input**, not a current canonical alias. A legacy Toolchain responsibility may become `DEVELOPMENT_TOOLING`, `DELIVERY`, `OPERATIONS`, or require a split depending on its actual lifecycle ownership. Blind `TOOLCHAIN -> DEVELOPMENT_TOOLING` rewriting is prohibited.

Tool `0.3.8a5` provides evidence-bound direct current-target migration for explicitly supported historical sources. Migration capability remains separate from repository adoption authority and never turns inference into project intent.

### Classification is not path or technology

Classification follows the governing lifecycle obligation, not filename, directory, language, framework, executable status, workflow provider, compilation behavior, runtime duration, test status, or confidence score.

Examples:

```text
Product-specific verification responsibility       -> PRODUCT
Reusable verification framework / test SDK         -> DEVELOPMENT_TOOLING
Product runtime implementation                      -> PRODUCT
Release-unit assembly / publication automation      -> DELIVERY
Post-deployment health or recovery automation       -> OPERATIONS
Independent non-executable shared contract          -> NEUTRAL_CONTRACT
```

Paths such as `tests/`, `tools/`, `deploy/`, `ops/`, or `.github/workflows/` are evidence context only. They do not become architecture authority.

### Responsibility Map v2

Tool `0.3.8a5` uses Responsibility Map v2 as the project-owned architecture declaration model. It keeps several axes independent:

```text
classification
    = primary lifecycle ownership

roles
    = coarse responsibility characteristics

relationships
    = project-owned typed directed semantics

source/derived provenance
    = where declaration/materialized architecture came from

```

Canonical roles are:

```text
IMPLEMENTATION
VERIFICATION
AUTOMATION
CONFIGURATION
DOCUMENTATION
GOVERNANCE
```

Canonical typed relationships are:

```text
IMPORTS
LINKS
LOADS
INVOKES
READS
GENERATES
BUILDS
PACKAGES
PUBLISHES
DEPLOYS
VERIFIES
MANAGES
DOCUMENTS
SPECIFIES
GOVERNS
```

An associated artifact is a project-owned non-component support surface subordinate to one classified anchor component. It must not be used to hide independently governable executable or lifecycle responsibility.

### Explicit, template, and hybrid declarations

Canonical source modes are:

```text
explicit
    repository directly declares the complete map

template
    repository explicitly selects one immutable revision-bound template

hybrid
    repository explicitly selects a template and adds project-owned
    overrides, extensions, or removals
```

The initial template catalog contains:

```text
python-package-library
python-cli-application
mixed-product-development-delivery
```

Template selection is explicit. PTSIP does not automatically select a template from repository layout, language, framework detection, manifests, or confidence.

### Source declaration and Effective Responsibility Map

All source modes resolve through deterministic, non-authoritative materialization:

```text
Source Project Profile
        |
        v
explicit / template / hybrid
        |
        v
deterministic materialization
        |
        v
Canonical Effective Responsibility Map
        |
        +--> validation / conformance
        +--> clarification / adoption
```

The Source Project Profile remains project-owned architecture authority. Materialization must not select templates, infer ownership, repair invalid architecture, or silently rewrite the source declaration.

The resolved view retains declaration provenance such as:

```text
PROJECT_EXPLICIT
TEMPLATE
PROJECT_OVERRIDE
PROJECT_EXTENSION
PROJECT_REMOVAL
```

and has deterministic digest identity for reproducibility. Neither provenance nor digest becomes a replacement architecture authority.

## Profile selection and adoption

### Project-specific Profile and contract management

Project Profile `pp.3.00` provides the current registered Profile structure. Profile automation supports candidate discovery, structured generation and validation, identity and transition checks, and migration from `pp.2.00`. Generation does not itself authorize adoption or overwrite user intent.

The centralized [schema registry](src/ptsip/schemas/config.json) registers public policy and plan structures, Profile schemas and responsibility-authority contracts (`RA_list`, `RAC_list`, `AEC_list`). Common Contract registry revision `v2` and RBAC version `ver.1.0` are declared independently in [src/VERSION](src/VERSION). Registered contracts provide machine-readable foundations for consistent operations and project-specific context management without treating registration as execution authorization.

When repository-local PTSIP configuration is persisted, [`.ptsip/index.json`](.ptsip/index.json) routes the canonical `.ptsip/` namespaces and [`.ptsip/profiles/index.json`](.ptsip/profiles/index.json) selects the active `*.ptsip.yaml` Project Profile through `default_profile`. Repository-root `ptsip.yaml` is a historical migration/compatibility input, not a second active declaration authority.

`explicit`, `template`, and `hybrid` declarations all materialize to a Canonical Effective Responsibility Map. The materializer may resolve registered structures and provenance; it must **not** auto-select a template, invent a component owner, or fix conflicting project intent.

For an existing component, inspect the declaration change without applying it:

```powershell
ptsip adopt . `
  --component tools `
  --classification DEVELOPMENT_TOOLING `
  --purpose "Repository-local generation tooling" `
  --shipped no `
  --runtime-required no `
  --executable yes `
  --json
```

Apply only an owner-reviewed change by adding `--apply`. This is an illustrative command, not a rule classifying every directory named `tools`. Canonical ownership is `classification`; the historical `lifecycle_owner` field is migration evidence only.

Optional GitHub-coordinated decision authority uses `refs/heads/ptsip-policy` **when configured**. It relies on fresh authority reads and conditional mutations to reject stale writers. Coordination failures block new architecture-authority writes rather than silently falling back to an unrelated local decision store; GitHub is not a universal Specification dependency.

## Native foundation Engine

Six independently built **Rust engines** have versioned, language-neutral contracts and registered entrypoint bindings under [`src/ptsip/engines/`](src/ptsip/engines/). See the [official engine index](src/ptsip/engines/index.json) for registered operations.

| Engine | Version | Registered responsibility |
| --- | --- | --- |
| Context | `2.2.0` | Context and repository snapshots, loading and dependency ordering |
| Storage | `3.0.0` | Contract-bound provider mediation and invocation without taking provider ownership |
| Validation | `4.5.0` | Schema, contract, typed I/O and Case checks; planning impact and preparation; policy, RBAC and Profile validation |
| Discovery | `3.6.0` | Contract resolution, registry and invocation verification, environment checks, planning and Profile discovery |
| Execution | `3.0.0` | Bounded invocation, attempt assessment and stop assessment |
| Projection | `2.5.0` | Output selection and rendering, Profile metadata and pp.2.00-to-pp.3.00 migration |

The Planning Engine is not part of the formal 0.3.8 configuration. Planning-related operations remain registered in the applicable engines; this does not establish a separate Planning Engine or a fixed execution pipeline.

GitHub native ZIP packages and PyPI wheels are separate distribution formats. Platform support and installation claims depend on exact-source verification for each distribution service and target; historical beta verification is not proof of formal-release artifacts.

PTSIP conformance completes with `CONFORMANT` (exit `0`), `NON_CONFORMANT` (`5`), or `INCOMPLETE` (`6`). Missing required evidence is fail-closed. Product distribution verification inspects actual snapshot-bound built artifacts; the producer component owning a build step is not automatically the owner of the resulting Product artifact.

## Developer workflow and repository map

| Path | Responsibility |
| --- | --- |
| [`.ptsip/`](.ptsip/) | Consumer-repository indexes, profiles, Context; Task/runtime are reserved |
| [`src/policy/index.yaml`](src/policy/index.yaml) | Current Support Feature policy registry (`ACTIVE`/`DRAFT`/`RETIRED`) |
| [`developer/policy/`](developer/policy/) | Developer machine policy and bindings |
| [`developer/planning/`](developer/planning/) and [`planning/`](planning/) | Policy-derived execution plans, work units and historical records |
| [`developer/build/`](developer/build/) | Developer build and native package assembly |
| [`.ptsip/engine/developer/`](.ptsip/engine/developer/) | Repository-local developer tooling and contract-bound document processing |
| [`.ptsip/contracts/`](.ptsip/contracts/) | Repository-local developer and release contracts |
| [`src/ptsip/`](src/ptsip/) | Python Consumer Tool, conformance, profile materialization and engines contracts |
| [`src/ptsip/engines/`](src/ptsip/engines/) | Six independently owned native engine implementations/contracts |
| [`src/tests/`](src/tests/) and [`developer/tests/`](developer/tests/) | Consumer, developer and native verification |
| [`registry/`](registry/) and [`schemas/`](schemas/) | Specification registries and schemas |
| [`.github/workflows/`](.github/workflows/) | Test, release and README translation workflows |
| [`docs/releasenote/`](docs/releasenote/) | Tool, Project Profile and Specification release records |

For coding agents, [`AGENTS.md`](AGENTS.md) is an entry projection **not** an alternative policy authority. Policies govern plans, plans govern implementation; lower levels must not silently change an authoritative decision. See [CONTRIBUTING.md](CONTRIBUTING.md).

Bounded dependency analysis and validation planning are advisory and do not replace current architecture declarations or exact-source release validation:

```powershell
ptsip dependency analyze .
ptsip dependency review-pack . --max-items 8 --max-context-bytes 12000
ptsip dependency validation-plan . --changed src/ptsip/dependency_analysis.py --json
```

Release preparation, verification and publication admission remain distinct responsibilities in [`.github/workflows/tooling-release.yml`](.github/workflows/tooling-release.yml). Documentation, tests, workflow or Tool-only changes do not themselves change the immutable Specification revision.

### Release notes and background

- [Published `0.3.8b5` Package](docs/releasenote/PTSIP_Package/0.3.8.adee8b.md): composition `0.3.8.adee8b`, Tool `T.0.3.8.b5`, Profile `pp.1.02` and seven engines.
- [Tool `T.0.3.8.b5` changes](docs/releasenote/tool/T.0.3.8.b5.md): Validation `0.3.3` / capability `4.0.0`, recursive `$ref` and `$dynamicRef` support.
- [Published b5 GitHub Release](https://github.com/Kinirin/PTSIP/releases/tag/ptsip-release-912a2b4956e856bec709cadc322cbd68588cdd5b): original publication and artifact record.
- [Historical Tool notes](docs/releasenote/tool/README.md): earlier releases and source-only candidates.
- [Package, Specification and Project Profile release records](docs/releasenote/README.md): independently versioned histories.

### Detailed technical documentation

Release summaries and detailed technical documents are recorded separately.

- [Engine interfaces and capabilities](src/ptsip/engines/index.json)
- [Registered Project Profile contracts](src/ptsip/schemas/config.json)
- [Schema reference validation](docs/validation-schema-references.md)
- [Documentation formatting and archive contract](.ptsip/contracts/release/Platform/Common/releasenote.json)

## License authority

PTSIP licensing authority is contained exclusively under [`License-Authority/`](License-Authority/). The machine-readable entry point is [`License-Authority/license-authority.yaml`](License-Authority/license-authority.yaml), and the controlling legal text is [`License-Authority/LICENSE.md`](License-Authority/LICENSE.md).

The canonical effective time currently declared by the License Authority is `2026-09-15T00:00:00Z` (UTC).

License-related wording elsewhere in this repository is informational or contextual only. It does not become part of the License, modify it, or become incorporated by reference.

Normal Tool releases, Specification validation, Tool version changes, documentation mentions, keyword matches, and AI semantic guesses do not authorize License Authority entry. Entry uses only the triggers declared by `License-Authority/license-authority.yaml`.

### Language and project status

This English README is the canonical project overview. [Localized documentation](docs/translated/) is regenerated on `main` using the registered Argos Translate workflow; translations do not override the English overview or machine-readable policy. PTSIP remains experimental and release claims are bounded to their exact source and verification evidence.
