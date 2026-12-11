# ADR-06: The edition boundary and the private Enterprise repository

- Status: Accepted, 5 December 2026. Section 10 lists what is still open.
- Decisions: DEC1 to DEC5, DEC20, DEC54 (decisions workbook v9)
- Plan: sections 3.1, 6.1 and 6.4; Phases 0 and 9
- Supersedes: ADR-01 item 6 (the `ee/` folder behind the `ee` build tag)

## Context

The first layout kept Enterprise code in an `ee/` folder of this repository, compiled only with `-tags ee`, behind an `internal/enterprise` bridge. It caused four problems:

1. Proprietary code sat in a public MIT repository, under a second licence file, where it was easy to misread as open source.
2. Contributions arrive under MIT with a DCO sign-off (`CONTRIBUTING.md` section 2). Neither grants a right to relicense, so contributed code cannot be moved into a proprietary folder.
3. Files behind a build tag are invisible to a default build, test and analysis, so every tool had to run twice.
4. The tag was not a licence. Anyone could build with `-tags ee`, and the bridge had to say so.

Plan v4.1 moves the Enterprise edition to a private repository (section 6.4).

## Decision

### 1. This repository is the whole Community edition

- Everything here is MIT. It builds, tests and runs without any private code.
- There is no `ee/` folder and no build tag that selects an edition. `make boundary-check` fails if `ee/` exists.
- The Community edition manages one department. The schema allows many, and nothing in Community offers a second.

### 2. The Enterprise edition imports this module

- The Enterprise edition is built in a private repository. It requires this module in its `go.mod` like any other MIT dependency, and its `main` calls `app.Main`.
- This module never depends on the Enterprise module. `make boundary-check` fails if any module of the MILE organisation other than this one appears in the dependency graph, whatever the private repository is called.
- The Enterprise EULA lives in the private repository. The former `ee/EULA.md` is removed from this one; the git history keeps it.

### 3. The contract is two exported packages

The plan named these packages as placeholders. This ADR fixes the names.

| Package | Holds |
| --- | --- |
| `app` | `Main(Options)`, which a `main` function calls; `Run`, which tests call; `Options` (version and bridge); `Name`, the command name. Every edition starts, validates configuration and shuts down through this code. |
| `extension` | The `Bridge` interface and `Community()`, the Community edition's bridge, which adds nothing. |

Everything else stays under `internal/`, which the Go toolchain refuses to let another module import. An edition can therefore change MILE only through these two packages.

### 4. What the bridge offers today

- `Edition()` names the edition. It is printed by `version` and is the `edition` label of `mile_build_info`, so it must be 1 to 32 characters from `a-z`, `0-9` and `-`. `app` refuses to start otherwise.
- `Enabled(feature)` reports whether a paid feature is on. Community enables none.
- `RegisterRoutes(mux)` adds HTTP routes. They are registered before the core routes, and a conflicting pattern, such as a second `/healthz`, is a start-up error, not a panic.

### 5. How the contract grows

A registration point is added when the subsystem it extends exists, not before:

| Registration point | Arrives with |
| --- | --- |
| Migrations, with their own history separate from the Community migrations | Phase 2 |
| Settings, and entitlements read from the licence | Phases 3 and 9 |
| Job handlers | Phase 5 |
| The Enterprise UI bundle | Phases 4 and 9 |

Every Enterprise table follows plan section 6.6 and declares its `data_inventory` row through the bridge, so Community retention and erasure cover it.

### 6. Versioning the contract

`app` and `extension` are this module's public API. A breaking change to either is a breaking change for the Enterprise edition, so it ships as a coordinated release and is listed in `docs/CHANGELOG.md`. After version 1.0 it follows semantic versioning.

### 7. Licence checks stay in Enterprise code

The Community edition never verifies a licence and never limits anything. The Enterprise edition verifies its licence file offline with an Ed25519 public key (ADR-08), and a 14-day grace period after expiry turns paid features read-only. Data, exports and administrator recovery are never locked (plan section 3.1).

### 8. Downgrade

A Community binary started on a database that holds Enterprise data must start, keep every existing record readable and exportable, and hide nothing silently. Its retention still covers the Enterprise tables. Phase 9 tests this.

### 9. Proof that the contract works from outside

CI copies `test/extension-module` to a directory outside this repository, points it at the checkout and runs its test (`make extension-test`). The module registers a stub bridge with its own route and starts the server through `app.Run`. The test checks the edition name in `version` and in the metrics, the extension's route and a core route, and a clean shutdown. If a change to `app` or `extension` would break the private repository, this test breaks first.

### 10. Open

- The private repository's name and module path. Nothing here depends on them.
- `MILE_LICENSE_FILE` is still read by the Community configuration, because the bridge has no settings point yet. It moves behind the bridge when settings registration arrives (section 5).

## Consequences

- The public repository holds only MIT code, so contributions never need relicensing and nobody can mistake Enterprise code for open source.
- Every tool runs once over all the code: no build tag hides a file from tests, vet or static analysis.
- The Enterprise edition must follow Community releases, and the contract must be changed with care. The out-of-module test and the changelog make that visible.
- The private repository needs its own CI, including the dependency licence checks, because its binary also ships every Community dependency.
