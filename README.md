<p align="right">English | <a href="docs/translated/README.ko.md">한국어</a></p>

# PTSIP — Primary Lifecycle Ownership and Responsibility Isolation Policy

**PTSIP is a policy-driven harness engineering system designed to establish and progressively optimize proactive coding-agent environments around user-defined project intent.**

It supports vibe coding by structuring design intent, functional objectives, architectural responsibilities, policies and authorization boundaries into machine-readable project information. These foundations support policy-conformant reasoning, planning, implementation and verification.

Contract-driven automation aims to reduce repetitive agent work, repeated reasoning, avoidable dependencies and unnecessary expansion of decisions or work scope. Project-specific context and reusable decisions help agents avoid reconstructing the same information or repeatedly requesting user intervention.

PTSIP separates deterministic operations from judgments that require AI reasoning. Its goal is to enable agents to work proactively within authorized boundaries while preserving user authority, project independence and freedom of technology and directory structure. Progressive optimization is a design objective, not a guarantee of unattended execution or measured cost savings.

> **Purpose precedes reuse.** Determine why a responsibility exists and which lifecycle owns it before optimizing how code is shared.

## Published release and component versions

PyPI provides the integrated PTSIP beta `0.3.8b6`. GitHub Releases lists the Package prerelease `0.3.8.b5` (composition `0.3.8.adee8b`). The two services do not publish the same beta version. Neither record establishes publication of the source version below.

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
<!-- ptsip:declared-versions:end -->

[Latest published GitHub Package release note](https://github.com/Kinirin/PTSIP/releases/tag/ptsip-release-912a2b4956e856bec709cadc322cbd68588cdd5b)

## Quick start

### PyPI Wheel

The `0.3.8b6` Wheels require Python 3.11 or later and are available for Windows x86-64 and Linux x86-64 with glibc 2.39 or later. From an active virtual environment:

```sh
python -m pip install --only-binary=:all: "PTSIP==0.3.8b6"
python -m pip show PTSIP
ptsip --version
```

The package version reported by pip and the CLI version identify different components. See [PyPI release files](https://pypi.org/project/PTSIP/0.3.8b6/#files) for the exact Wheel names and hashes. The beta also has a source archive; the commands above intentionally select a Wheel, not a source build.

### GitHub Releases

For the published GitHub Package prerelease, use the integrated `ptsip-0.3.8b5` Wheel for your platform (Windows x86-64 or Linux x86-64 with glibc 2.39 or later), not the separate component assets. With Python 3.11 or later, download the matching Wheel from the Package release linked above and install it with `python -m pip install <downloaded-wheel>`. Check the package with `python -m pip show PTSIP` and the CLI with `ptsip --version`. The Profile ZIP on that release is not a native PTSIP installer. This guide does not claim a published native PTSIP ZIP.

For version history and source change records, see the [PTSIP release notes](docs/releasenote/README.md).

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

Planning-related operations are registered in the applicable engines. The current engine index does not register a separate Planning Engine or prescribe a fixed execution pipeline.

Platform support and installation claims apply to the specific distribution service and published artifact documented in Quick start.

PTSIP conformance completes with `CONFORMANT` (exit `0`), `NON_CONFORMANT` (`5`), or `INCOMPLETE` (`6`). Missing required evidence is fail-closed. Product distribution verification inspects actual snapshot-bound built artifacts; the producer component owning a build step is not automatically the owner of the resulting Product artifact.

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
