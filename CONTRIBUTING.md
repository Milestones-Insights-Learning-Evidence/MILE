# Contributing to MILE (Milestones, Insight, Learning & Evidence)

Thank you for your interest in contributing to **MILE (Milestones, Insight, Learning & Evidence)**. MILE is a self-hosted, open-core intern management system that converts everyday task workflow movements into transparent, reviewable HR and mentorship evidence.

Before submitting a pull request, please review the repository boundary, the Developer Certificate of Origin (DCO) sign-off rule, and the verification gates below.

---

## 1. Repository Structure & Open-Core Licensing Boundaries

This repository is the whole Community edition, and every file in it is MIT-licensed. The Enterprise edition is built in a separate private repository that imports this module (ADR-06), so no proprietary code is ever contributed here.

| Path | Edition & License | Description |
| :--- | :--- | :--- |
| `cmd/mile/` | Community (MIT) | A thin `main` that calls `app.Main`. |
| `app/` | Community (MIT) | Exported entry point: `serve`, `version`, `help` (`migrate`, `backup`, `restore` and others in later phases). |
| `extension/` | Community (MIT) | Exported bridge for editions built in other repositories. Part of the public API: see §4. |
| `internal/` | Community (MIT) | Today: `config`, `api`, `observability`. Planned (plan §6.1): `auth`, `workflow`, `reason`, `hr`, `db`, `jobs`, `notify`, `retention`, `backup`, `realtime`. |
| `db/` | Community (MIT) | Embedded Goose SQL migrations (`db/migrations/`) and SQLc query files (`db/query/`). |
| `ui/` | Community (MIT) | SvelteKit static frontend (`mile-ui`) embedded into the Go binary. |
| `docs/`, `deploy/` | Community (MIT) | Architecture Decision Records (`docs/adr/`), governance docs (`docs/governance/`), operations runbooks (`docs/operations/`), and container/monitoring manifests. `IMS-GOV-01` §1 additionally calls for `CC-BY-4.0` on documentation prose, but no `CC-BY-4.0` notice exists in the repository yet, so everything here is MIT today (tracked in `docs/governance/LICENSING_BOUNDARIES.md` §5). |
| `test/extension-module/` | Community (MIT) | A separate Go module that CI builds from outside this repository (`make extension-test`). |

See `docs/governance/LICENSING_BOUNDARIES.md` for the licensing rules and how the boundary is checked.

---

## 2. Developer Certificate of Origin (DCO)

Every commit must be signed off under the [Developer Certificate of Origin 1.1](https://developercertificate.org/). By signing off, you certify that you wrote the change, or otherwise have the right to submit it, under this repository's MIT License.

Sign off by committing with `-s`:

```sh
git commit -s -m "fix(p2): retry a transaction on serialization failure"
```

This adds a trailer with the name and email from your Git configuration:

```text
Signed-off-by: Your Name <you@example.com>
```

CI rejects a pull request that contains a commit without a sign-off. To fix one, amend the last commit with `git commit --amend -s --no-edit`, or sign off a whole branch with `git rebase --signoff main`, then force-push the branch.

There is no Contributor License Agreement. Contributions stay under the MIT License. The Enterprise edition is built in a separate private repository that uses this repository as an MIT-licensed dependency, so it never needs to relicense contributed code.

---

## 3. Development Prerequisites

- **Go Toolchain:** Go `1.26.x`, latest patch (`go.mod` declares `go 1.26.0` as a minimum, not a pin; CI uses `go-version: 1.26.x`). Module path `github.com/Milestones-Insights-Learning-Evidence/MILE` per `D1`.
- **Formatting & Static Analysis:** `gofmt` (standard library), `go vet`, `staticcheck`, and `govulncheck`. Run `make vet` and `make staticcheck`.
- **Database (Phase 2+):** PostgreSQL 16. PostgreSQL is the only service MILE depends on: background jobs, scheduling and the notification outbox also run on it (Phase 5).
- **Running tests on Windows:** Windows Smart App Control blocks the unsigned binaries that `go test` and `go install` build, including `gopls`. Either turn it off, or run the suite in a Linux container, which also matches CI. The race detector also needs cgo and a C compiler, so on Windows it is easiest in the container: `docker run --rm -v "${PWD}:/src" -v gomod:/go/pkg/mod -w /src golang:1.26 go test -race ./...`
- **Third-Party Dependency Policy (`NFR-03`):**
  - Distributed runtime dependencies must use approved permissive licenses (`MIT`, `BSD-2-Clause`, `BSD-3-Clause`, `Apache-2.0`, `ISC`, `PostgreSQL`).
  - Strongly reciprocal or source-available copyleft licenses (`GPL-2.0`, `GPL-3.0`, `AGPL-3.0`, `LGPL-*`, `SSPL-*`, `RSAL-*`, `EUPL-*`) are strictly prohibited in distributed artifacts.
  - If a PR modifies `go.mod` or `ui/package.json`, update `docs/governance/DEPENDENCY_LICENSES.md` and ensure `make license-check` passes.

---

## 4. The Edition Boundary and the Public API

There is one build and one binary. The Enterprise edition is a private repository that imports this module (ADR-06), so:

- **Never add Enterprise code here.** No `ee/` folder, no edition build tags, and no import of a private module. `make boundary-check` fails on an `ee/` folder or on a dependency on any other module of the MILE organisation; reviewers catch the rest.
- **`app/` and `extension/` are a public API.** The private repository builds on them, and code under `internal/` is invisible to it. A change to their exported names or behaviour can break the Enterprise edition: call it out in the pull request, add a `docs/CHANGELOG.md` entry, and keep `make extension-test` passing.
- **Add a registration point to `extension.Bridge` only with the subsystem it extends**, and record it in ADR-06.

---

## 5. Pull Request Verification Gates

Before opening or updating a pull request, run the full local verification suite via the `Makefile` (or equivalent Go commands):

```sh
# 1. Verify formatting (must produce zero unformatted files)
make fmt-check

# 2. Static analysis
make vet
make staticcheck

# 3. Verify the edition boundary: no ee/ folder, no other MILE organisation module
make boundary-check

# 4. Verify dependency licenses against the permissive allowlist
make license-check

# 5. Run unit tests, and the race detector (needs cgo; see section 3 for Windows)
make test
make test-race

# 6. Build and test an extension from a copy outside this module
make extension-test

# 7. Build the binary (./bin/mile)
make build
```

CI also:

- checks the Prometheus configuration and alert rules with `promtool`, and loads the Grafana dashboard into Grafana;
- builds the container image and runs `deploy/smoke-test.sh` against it (locally: `make container-smoke`, which needs Docker);
- runs the tests in a container with no network, so a test or dependency that reaches outside fails;
- checks every commit for a DCO sign-off.

### Coding & Privacy Guidelines for Contributors
- **No Secrets or PII in Logs/Metrics:** Never log raw passwords, session tokens, database credentials, cryptographic keys, or free-text intern evaluation notes. Never use `user_id`, `task_id`, raw URLs, or email addresses as Prometheus metric labels (`mile_*`).
- **Specification Amendments:** Always check `docs/IMPLEMENTATION_PLAN.md` and `docs/adr/` before implementing domain rules. Where the implementation plan amends the original PDF specifications in `docs/specs/`, follow the recorded ADR and implementation plan contract.
