# Phase 0 gate record: foundation realignment

- Plan: `docs/IMPLEMENTATION_PLAN.md` v4.1, section 7, Phase 0
- Date: 2026-12-05; merged 2026-12-11
- Branch: `feat/p0-compose-cleanup`, on top of `main` at `501a485` (PR #1 merged)
- Commit: `7eda456`, the merge of PR #2 into `main`
- State: **every condition that can be checked in the repository passes, and CI is green on the pull request and on `main`. The comparison with decisions workbook version 9 (section 2) and the owner's answers (section 5) remain.**

## 1. Work items

| Plan work item | Result | Where |
| --- | --- | --- |
| Keep CI green on Linux; record the run | Done: CI passed on PR #1 and on PR #2, which added a fourth job for the monitoring assets. The runs are in section 3. | `.github/workflows/ci-license-gate.yml` |
| Fixes F1 to F12 | F1 to F11 applied on 2026-11-07 (`docs/CHANGELOG.md`, "Audit remediation"). F4, the mislabelled CLA step, is now replaced by the DCO check. F12, the security policy, is the `SECURITY.md` of 21 November. | `docs/CHANGELOG.md` |
| Remove Valkey | Settings and tests (2026-11-20), documents and dependency inventory (2026-11-20), Compose service and the Asynq alert note (this branch). | `internal/config`, `deploy/` |
| Replace `SECURITY.md` | Done on 2026-11-21; the security-headers row is now "Built and tested". | `SECURITY.md` |
| Rewrite ADR-03; add ADR-04, ADR-05, ADR-06; correct ADR-01 and ADR-02 | Done. | `docs/adr/` |
| Add ADR-07 and ADR-08; copy the plan and the Data Handling draft into `docs/` | Done: ADR-07, ADR-08, the plan and the Data Handling draft (`docs/data-handling.md`) are in `docs/`. | `docs/` |
| Replace the CLA with a DCO sign-off in CONTRIBUTING and CI | Done; the CI job `DCO sign-off on every commit` is a required check on `main`. | `CONTRIBUTING.md` §2, CI |
| Remove the `ee` build tag and folder; exported bridge and entry point; out-of-module test; update LICENSING_BOUNDARIES and the boundary check | Done: `app/`, `extension/`, `test/extension-module/`, `make boundary-check`, `make extension-test`. | ADR-06 |
| Rename MOAJ to MILE in one change; keep the product name in one constant | Renamed on 2026-11-21 (`9c01847`). The command name is the constant `app.Name`; see section 4 for the environment and metric names. | `app/app.go` |

## 2. Gate conditions

| Condition | Result |
| --- | --- |
| CI is green with the commands and results recorded | Pass: local Linux run and both CI runs, section 3. |
| Alert rules and scrape configuration pass their checkers | Pass: `promtool check config` and `check rules`, Prometheus v3.5.0, "5 rules found". Also a CI job from this branch on. |
| The dashboard loads | Pass: Grafana 12.1.0 provisioned `deploy/monitoring/grafana-dashboard.json`; the API returned `uid` `mile-phase1-runtime` with all 12 panels and no provisioning error. Also a CI job from this branch on. |
| No reference to Valkey, Asynq, `OTHER`, CLA or legacy aliases in code, configuration, Compose, CI or current-state documents | Pass, with the exceptions in section 4. Search: `git grep -n -i -E "valkey\|asynq\|redis\|\bOTHER\b\|\bCLA\b\|IMS_\|MINTERN"`, excluding the plan, the changelog and the specification PDFs. |
| The out-of-module bridge test builds | Pass: `make extension-test`, from a copy outside the repository. |
| The documents agree with decisions workbook version 9 | **Not verifiable here**: the workbook is not in the repository. Every document was checked against plan v4.1, which cites it. Owner to confirm. |

## 3. Commands and results

Linux, `golang:1.26` container, working tree of this branch:

```
go version go1.26.11 linux/amd64
make fmt-check        OK: All Go files are properly formatted.
go vet ./...          OK
staticcheck ./...     OK (latest)
govulncheck ./...     No vulnerabilities found.
make boundary-check   OK: No ee/ folder, and no other MILE organisation module in the dependency graph.
go test -race -count=1 ./...
  ok  .../MILE/app
  ?   .../MILE/cmd/mile [no test files]
  ok  .../MILE/extension
  ok  .../MILE/internal/api
  ok  .../MILE/internal/config
  ok  .../MILE/internal/observability
make extension-test   ok example.com/mile-extension-test (copy in /tmp, outside the repository)
make license-check    OK, including go-licenses (one informational warning: golang.org/x/sys/unix
                      contains assembly that go-licenses cannot inspect for imports)
go build ./cmd/mile   ./bin/mile version -> mile dev (community)
Negative check: with an ee/ folder present, make boundary-check fails as expected.
```

Windows host: `go build ./...`, `go vet ./...` and `go test -count=1 ./...` pass (the race detector needs cgo, so it runs in the container).

CI, `.github/workflows/ci-license-gate.yml`:

| Run | Event | Commit | Result |
| --- | --- | --- | --- |
| [48876447409](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/48876447409) | Pull request #2 | `284503d` | All four jobs passed: build, vet, static analysis and race tests; dependency licences; monitoring assets; DCO sign-off |
| [48879054830](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/48879054830) | Push to `main` | `7eda456` | Passed; the DCO job runs on pull requests only, so it is skipped here |

## 4. Accepted exceptions and notes

1. **`OTHER` as an HTTP method label.** `observability.MethodLabel` records an unknown HTTP method as `OTHER`, so a client cannot create metric series. This is not the removed `OTHER` reason code, which the gate refers to (DEC11). It stays, and `SECURITY.md` §4 documents it.
2. **Legacy aliases in tests.** `internal/config/config_test.go` sets `IMS_*`, `MINTERN_*`, `REDIS_ADDR` and unprefixed variables to prove MILE ignores them. Removing the test would remove the proof.
3. **Superseded text kept on purpose.** ADR-01 (D3 and item 6), ADR-02, ADR-03, `DEPENDENCY_LICENSES.md` (D3), `LICENSING_BOUNDARIES.md` (the single-repository row) and the UI scaffold name Valkey, Redis, Asynq, `OTHER` or the CLA only as withdrawn or replaced.
4. **One constant for the product name.** `app.Name` holds the command name used in usage and version text. Environment variables (`MILE_*`) and metric names (`mile_*`) stay written out in full where they are defined, so a text search finds them; they are operator contracts, and changing them is a breaking change on its own.
5. **`MILE_LICENSE_FILE`** is still read by the Community configuration until the bridge has a settings point (ADR-06 section 10).
6. **Pushed commits with an AI co-author trailer.** Four commits on `main` (`48902f9`, `2719ec1`, `9c2a42c`, `9c01847`) carry a `Co-Authored-By` trailer. Each also has its author's DCO sign-off, which is what the check requires. Kept, because removing them means rewriting `main`.

## 5. Open items that belong to the owner

- Answered on 20 December 2026: O59 to O66 except O63, each with the recommended answer, and O62 adds PostgreSQL 19 (plan section 10).
- Answered on 5 December 2026: O63 (a forward move can be undone, only while it is the task's latest change; ADR-04 sections 6 and 9), and the outdated code-set rule of ADR-03 section 6 (refused with a fresh `428`).
- Confirm the documents against decisions workbook version 9.
