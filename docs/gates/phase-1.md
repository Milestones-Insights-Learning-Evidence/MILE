# Phase 1 gate record: HTTP runtime and observability baseline (re-verification)

- Plan: `docs/IMPLEMENTATION_PLAN.md` v4.1, section 7, Phase 1
- Date: 2026-12-12; merged 2026-12-17
- Branch: `feat/p1-runtime-verify`, on top of `main` at `7eda456` (PR #2, Phase 0, merged)
- Commit: `8e8aa73`, the merge of PR #3 into `main`
- State: **passed. Every gate condition holds, and CI is green on the pull request and on `main`.**

## 1. Work items

| Plan work item | Result | Where |
| --- | --- | --- |
| Re-run the Phase 1 tests in CI, including the race detector | The job `Build, Vet, Static Analysis & Race Tests` runs `go test -v -race ./...`; it passed on PR #2. | CI |
| Fix the container: matching port | The image listened on the container's own loopback, so a published port reached nothing. It now sets `MILE_HTTP_ADDR=0.0.0.0:8000`, matching `EXPOSE 8000` and the health check. | `deploy/Dockerfile` |
| Fix the container: documented metrics token for non-loopback binds | Documented in the Dockerfile, the README and `monitoring.md`, with the `_FILE` form and the file owner. The start-up error now names both settings and how to generate a token. | `internal/config`, docs |
| Fix the container: health check | `HEALTHCHECK` on `/healthz`, now reachable because of the listening address. The smoke test waits for Docker to report `healthy`. | `deploy/Dockerfile` |
| Fix the container: pinned base image | Builder `golang:1.26.12-alpine3.24`, runtime `alpine:3.24.4`, both by tag and digest, resolved on 2026-12-12. | `deploy/Dockerfile` |
| Container smoke test: start, `/healthz`, `/readyz`, protected `/metrics`, graceful stop | `deploy/smoke-test.sh`, CI job `Container Smoke Test`, `make container-smoke`. | `deploy/`, CI |
| CI job that runs the tests with outbound traffic blocked | `Tests With Outbound Traffic Blocked`: modules downloaded first, tests run with `--network none`. The job fails if the network is reachable. | CI |

## 2. Gate conditions

| Condition | Evidence |
| --- | --- |
| Health and metrics smoke checks pass in CI | `Container Smoke Test`: `/healthz` 200, `/readyz` 200, `/metrics` 401 without a token and with a wrong one, 200 with the right one and a `mile_build_info` series; the `HEALTHCHECK` reports `healthy`. |
| Handler tests pass in CI | `TestEndpointsAndReadiness`, `TestMetricsAuthorization`, `TestTelemetryOmitsSecretsAndBoundsLabels`, `TestMatchedRouteMetric`, `TestRecoveryDoesNotExposePanic`, `TestRecoveryAbortsPartiallyWrittenResponses`, `TestBodyLimits`, `TestSecurityHeaders` (`internal/api`), with the race detector. |
| Shutdown drains requests | `TestServeDrainsInflightRequest` (an in-flight request completes after shutdown starts), `TestServeClosesRequestsAfterShutdownDeadline`, and `TestEndpointsAndReadiness` (`/readyz` 503 while draining, `/healthz` still 200). In the container: `docker stop` gives exit code 0 and "HTTP shutdown complete". |
| Start-up failures are clear | `TestInvalidExplicitConfiguration`, `TestServeRejectsInvalidConfigurationBeforeListening`, `TestPublicBindingWithoutTokenSaysHowToFix`, `TestRejectsAnEditionThatIsNotAShortFixedWord`, `TestRouteConflictIsAStartupErrorNotAPanic`. In the container: the smoke test checks that the image refuses to start without a token and that the error names `MILE_METRICS_TOKEN_FILE` and `openssl rand -hex 32`. |
| Secrets are absent from logs | `TestSecretsDoNotAppearInErrorsOrStructuredLogs` (`internal/config`), `TestTelemetryOmitsSecretsAndBoundsLabels` (`internal/api`). In the container: the smoke test searches the whole log for the metrics token. |
| The blocked-network job passes | `Tests With Outbound Traffic Blocked`. |

## 3. Commands and results

Local, 2026-12-12:

```
gofmt -l                    clean
go vet ./...                OK
go test -count=1 ./...      ok (Windows host)
go test -race -count=1 ./...  ok, golang:1.26.12 container, all packages
Offline job, as in CI:      "Outbound traffic is blocked."; go1.26.12; all packages ok
docker build -f deploy/Dockerfile --build-arg VERSION=smoke -t mile:smoke .
deploy/smoke-test.sh mile:smoke smoke
                            OK: container smoke test passed for mile:smoke
Negative check: the same script against the image built before this branch
                            FAIL: the container started without a metrics token
actionlint                  clean
shellcheck deploy/smoke-test.sh  clean
```

CI, `.github/workflows/ci-license-gate.yml`:

| Run | Event | Commit | Result |
| --- | --- | --- | --- |
| [49878752562](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/49878752562) | Pull request #3 | `bf087a5` | All six jobs passed, including the first runs of `Container Smoke Test` and `Tests With Outbound Traffic Blocked` |
| [49888236816](https://github.com/Milestones-Insights-Learning-Evidence/MILE/actions/runs/49888236816) | Push to `main` | `8e8aa73` | Passed; the DCO job runs on pull requests only, so it is skipped here |

Required checks on `main`: the three from Phase 0, plus `Tests With Outbound Traffic Blocked` and `Container Smoke Test` once the owner adds them. `Monitoring Assets (promtool and Grafana)` stays optional: it pulls the largest image and guards files that rarely change.

## 4. Notes

1. **The image now always needs a metrics token.** This is intended (`docs/operations/monitoring.md`): a container that serves published traffic listens beyond loopback, and `/metrics` must then be protected. It changes how the image is run, so the CHANGELOG marks it.
2. **Stop grace period.** The server drains for up to 10 seconds by default, and Docker kills a container 10 seconds after `SIGTERM` by default. The documents say to allow 15 seconds; a Dockerfile cannot set this itself.
3. **The blocked-network job covers the Go tests.** Phase 7 extends it to the full suite, and the interface's own check (no third-party request) arrives with the interface.
