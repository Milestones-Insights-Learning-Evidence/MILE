# Third-Party Dependency License Inventory & Policy (`DEPENDENCY_LICENSES.md`)

**Document Reference:** `IMS-BRD-1.0` (`NFR-03`), `IMS-GOV-01` §5.4 & §6, `docs/IMPLEMENTATION_PLAN.md` Appendix A (`D1`–`D3`), §7 (Phase 0) and §8  
**Status:** Active & Enforced via `make license-check` and `.github/workflows/ci-license-gate.yml`

---

## 1. Foundational Decisions (`D1`, `D2`, `D3`)

Per `docs/IMPLEMENTATION_PLAN.md` Appendix A and §7 (Phase 0), the following foundational naming, module, toolchain, and infrastructure licensing decisions are recorded:

| Decision ID | Resolution | Rationale & Compliance Impact |
| :--- | :--- | :--- |
| **`D1`** (Project Name & Module Path) | Official Name: **MILE - Milestones, Insight, Learning & Evidence** (`cmd/mile`, `bin/mile`, `MILE_*` env vars, `/etc/mile/mile_enterprise.lic`, `mile_*` metrics); Go Module Path: **`github.com/Milestones-Insights-Learning-Evidence/MILE`** | Establishes the official product identity **MILE (Milestones, Insight, Learning & Evidence)** and aligns `go.mod` with the canonical GitHub organization repository `https://github.com/Milestones-Insights-Learning-Evidence/MILE.git` (only `MILE_*` variables and their `_FILE` variants are read). |
| **`D2`** (Go Toolchain & CI Policy) | **`go 1.26.0` in `go.mod` as a minimum, with no `toolchain` line**; CI selects the toolchain with `go-version: 1.26.x` and `check-latest: true` on Linux with `-race` enabled | Local environment reports `go1.27.2 windows/amd64`, which is treated as machine evidence rather than upstream support policy. The `go` directive is a language/API floor, not a build pin: resolving it verbatim via `go-version-file` would install exactly `1.26.0` and inherit standard-library advisories fixed in later patches, which `govulncheck` would then report. CI therefore pins the minor series and takes the latest patch. |
| **`D3`** (In-Memory Queue Broker) | **Withdrawn.** No Redis-family dependency: background jobs, scheduling and the notification outbox run in PostgreSQL inside the server process (DEC25; ADR-05). | Redis 7.4+ moved to `RSALv2`/`SSPLv1` (and Redis 8 added `AGPLv3`), which `NFR-03` forbids. Removing the separate broker meets `NFR-03` without depending on any Redis-compatible fork, and leaves PostgreSQL as the one service to run, back up and secure. The earlier broker choice is recorded as superseded in ADR-01 and `docs/CHANGELOG.md`. |

---

## 2. Distributed Dependencies vs. Non-Distributed Build/CI Tools

Because `docs/IMPLEMENTATION_PLAN.md` §8 requires the shipped dependency licences to be checked for each release, MILE strictly distinguishes between two categories of third-party software:

### 2.1 Distributed Runtime Dependencies (Strict Permissive Gate)
- **Definition:** Any Go module (`go.mod`), JavaScript/TypeScript package (`ui/package.json`), CSS/font asset, or embedded binary artifact that is compiled into, linked with, or bundled inside the shipped `mile` single binary (`bin/mile`) or container image. The Enterprise binary, built in the private repository (ADR-06), contains every one of these dependencies too.
- **Legal Impact:** The same code ships under the MIT License in the Community binary and inside the proprietary Enterprise binary under its EULA. Every distributed runtime dependency **must** therefore carry an approved permissive license with zero reciprocal/copyleft obligations. The private repository runs the same check on its own additional dependencies.

### 2.2 Non-Distributed Build, Code-Generation, and CI Tools
- **Definition:** Standalone developer and CI executables invoked during build, code generation, linting, or testing whose own source code is **not** linked into the compiled `mile` binary (unless a runtime library package is separately imported in `go.mod`).
- **Examples:**
  - `sqlc` (`MIT`) — generates pure Go source code in `internal/db/` from SQL queries. Run from the pinned image `sqlc/sqlc:1.32.0`, with no network.
  - `staticcheck` (`MIT`) — static analysis CLI run in CI.
  - `govulncheck` (`BSD-3-Clause`) — Go vulnerability scanner CLI run in CI.
  - `google/go-licenses` (`Apache-2.0`) — license verification CLI run in CI.
  - `goose` (`MIT`) — when imported as a library for embedded migrations in Phase 2, `github.com/pressly/goose/v3` (`MIT`) becomes a distributed runtime dependency and will be added to the table in Section 4.

---

## 3. License Classification Policy (`IMS-GOV-01` §5.4 & §6)

### 3.1 Approved Permissive Licenses (Allowlisted for Distributed Dependencies)
Distributed Go modules and UI packages may only use the following SPDX license categories:
- `MIT`
- `BSD-2-Clause`
- `BSD-3-Clause`
- `Apache-2.0`
- `ISC`
- `PostgreSQL`
- `0BSD` / `Unlicense` / `CC0-1.0`

### 3.2 Prohibited Copyleft & Source-Available Licenses (Build-Breaking)
Any pull request introducing a distributed dependency under any of the following licenses **fails the CI build immediately**:
- **Strong Reciprocal Copyleft:** `GPL-2.0`, `GPL-2.0-only`, `GPL-2.0-or-later`, `GPL-3.0`, `GPL-3.0-only`, `GPL-3.0-or-later`, `AGPL-3.0`, `AGPL-3.0-only`, `AGPL-3.0-or-later`
- **Weak / Library Copyleft (unless explicitly reviewed and exempted for dynamic-only use, which does not apply to static Go binaries):** `LGPL-2.1`, `LGPL-3.0`, `MPL-2.0`, `EPL-2.0`, `EUPL-1.2`
- **Restrictive Source-Available / Non-Compete:** `SSPL-1.0`, `RSALv2`, `BUSL-1.1`

---

## 4. Current Distributed Go Module Inventory (`go.mod` — Phases 0 to 3)

Every direct and indirect module present in `go.mod` as of Phase 3 has been audited and verified against upstream repository `LICENSE` files:

| Module Path | Version | Dependency Type | SPDX License | Upstream Repository / Notes |
| :--- | :--- | :--- | :--- | :--- |
| `github.com/prometheus/client_golang` | `v1.25.0` | Direct | `Apache-2.0` | Prometheus Go client library (`internal/observability`, `internal/api`, `internal/database`). |
| `github.com/jackc/pgx/v5` | `v5.13.0` | Direct | `MIT` | PostgreSQL driver and connection pool (`internal/database`, Phase 2). |
| `golang.org/x/crypto` | `v0.62.0` | Direct | `BSD-3-Clause` | Argon2id password hashes (`internal/auth`, Phase 3). |
| `golang.org/x/text` | `v0.45.0` | Direct | `BSD-3-Clause` | Unicode normalisation of passwords (`internal/auth`), and used by pgx. |
| `github.com/jackc/pgpassfile` | `v1.0.0` | Indirect | `MIT` | Reads `.pgpass` files for pgx. |
| `github.com/jackc/pgservicefile` | `v0.0.0-20240606120523-5a60cdf6a761` | Indirect | `MIT` | Reads PostgreSQL service files for pgx. |
| `github.com/jackc/puddle/v2` | `v2.2.3` | Indirect | `MIT` | Generic resource pool under `pgxpool`. |
| `golang.org/x/sync` | `v0.25.0` | Indirect | `BSD-3-Clause` | Go supplementary concurrency packages, used by `puddle`. |
| `github.com/beorn7/perks` | `v1.0.1` | Indirect | `MIT` | Effective computation of quantile histograms for Prometheus. |
| `github.com/cespare/xxhash/v2` | `v2.3.0` | Indirect | `MIT` | Fast 64-bit `xxHash` implementation used by Prometheus metrics registry. |
| `github.com/munnerz/goautoneg` | `v0.0.0-20191010083416-a7dc8b61c822` | Indirect | `BSD-3-Clause` | HTTP `Accept` header content negotiation for Prometheus scrape handlers. |
| `github.com/prometheus/client_model` | `v0.6.3` | Indirect | `Apache-2.0` | Data model artifacts for Prometheus metrics. |
| `github.com/prometheus/common` | `v0.72.0` | Indirect | `Apache-2.0` | Shared Prometheus Go utilities and exposition format support. |
| `github.com/prometheus/procfs` | `v0.22.0` | Indirect | `Apache-2.0` | `/proc` filesystem collector for process CPU/memory/FD telemetry. |
| `golang.org/x/sys` | `v0.51.0` | Indirect | `BSD-3-Clause` | Go supplementary low-level OS syscall packages. |
| `google.golang.org/protobuf` | `v1.36.12` | Indirect | `BSD-3-Clause` | Go support for Protocol Buffers used by `prometheus/client_model`. |

### Core Infrastructure Stack Licenses (`NFR-03`)

| Component | Planned / Active Version | SPDX License | Role in MILE |
| :--- | :--- | :--- | :--- |
| **Go Standard Library & Runtime** | `1.26+` | `BSD-3-Clause` | Single-binary HTTP server (`mile`), `log/slog`, `crypto/*`, `embed`. |
| **PostgreSQL** | `16`, `17`, `18`, `19` (O62) | `PostgreSQL` | Primary ACID relational store, `JSONB` rubrics, `LISTEN/NOTIFY`, and the background job queue (`FOR UPDATE SKIP LOCKED`). The only service MILE depends on. |
| **SvelteKit (`@sveltejs/kit`, `@sveltejs/adapter-static`)** | `2.x` (Phase 4) | `MIT` | Static single-page frontend (`mile-ui`) embedded into the Go binary. |

---

## 5. Verification Procedure

1. **Deterministic Allowlist Check (`make license-check`):**
   - Queries the modules that are actually **linked into the shipped binaries** - `go list -deps -f '{{with .Module}}{{.Path}}{{end}}' ./cmd/mile`, pinned to the distributed `GOOS=linux GOARCH=amd64` - and verifies that each one appears in the approved permissive inventory in Section 4. Any unreviewed module fails the gate with instructions to verify its SPDX license and update this document.
   - `go list -m all` is deliberately **not** used: even with module-graph pruning it reports test-only dependencies of dependencies (`stretchr/testify`, `alecthomas/kingpin`, `json-iterator/go`, `golang.org/x/net`, and ~20 more pulled in by `prometheus/common`'s own test suite) that are never compiled into `bin/mile`. Gating on that set contradicts the Section 2.2 distinction between distributed artifacts and build/test tooling, and would fail the build on software MILE does not distribute.
   - The `GOOS` pin matters: `github.com/prometheus/procfs` is linked only on Linux, so a developer running the gate on Windows or macOS would otherwise exercise a different module set than CI and the container image.
2. **Automated Upstream License Classification (`go-licenses`):**
   - In CI (`.github/workflows/ci-license-gate.yml`), `go-licenses check ./cmd/mile --disallowed_types=forbidden,restricted,reciprocal,unknown` inspects the license files of all transitive packages compiled into the binary.
3. **Frontend Package Gate (Phase 4+):**
   - When `ui/` dependencies are installed in Phase 4, `npx license-checker --production --onlyAllow "MIT;ISC;BSD-2-Clause;BSD-3-Clause;Apache-2.0;0BSD;Unlicense;CC-BY-4.0"` (the trailing `CC-BY-4.0` covers attribution-licensed font and icon assets only, and must match the list in `.github/workflows/ci-license-gate.yml`) enforces the identical permissive policy on the embedded UI bundle.
