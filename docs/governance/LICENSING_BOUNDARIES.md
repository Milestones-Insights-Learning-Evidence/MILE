# Open-Core Licensing Boundaries & Template Comparison (`LICENSING_BOUNDARIES.md`)

**Document Reference:** `IMS-GOV-01` §1–§4, `docs/IMPLEMENTATION_PLAN.md` §3.1, §6.1, §6.4, §7 (Phase 0 & Phase 9), Appendix A (`D17`), ADR-06
**Status:** Active Phase 0 governance record (commercial terms tracked under `D17`)

---

## 1. Purpose

**MILE (Milestones, Insight, Learning & Evidence)** is open core in two repositories. This public repository is the whole Community edition, under the MIT License. The Enterprise edition is built in a separate private repository that uses this one as an MIT-licensed Go dependency (ADR-06).

This document defines:
1. Which licence covers which part of this repository.
2. How the boundary between the two repositories is kept, and how CI checks it.
3. A comparison of the licensing and contribution templates considered, and the checklist that closes Decision `D17` before any Enterprise release.

---

## 2. Licence of Each Path in This Repository

Every file in this repository is under the root `LICENSE` (MIT). No path is proprietary, and no Enterprise code, key or licence text is kept here.

| Repository Path | Licence | What it holds |
| :--- | :--- | :--- |
| `cmd/`, `app/`, `extension/`, `internal/`, `db/`, `ui/`, `test/` | **MIT** | The Community edition: the command (`cmd/mile`), the exported entry point and bridge (`app/`, `extension/`), the HTTP runtime, configuration, observability, the planned workflow and evidence code, migrations, the UI, and the out-of-module extension test. |
| `deploy/`, `sqlc.yaml`, `Makefile`, `.github/` | **MIT** | Container and Compose files, Prometheus and Grafana configuration, code-generation settings, build tooling and CI. These are machine-readable configuration, so MIT applies for the same reason it applies to the code; `CC-BY-4.0` is a content licence and is not used for them. |
| `docs/` | **MIT**, with `CC-BY-4.0` dual licensing of prose still open under `D17` | ADRs, governance and operations documents. `IMS-GOV-01` §1 asks for `CC-BY-4.0 / MIT` here, but **no `CC-BY-4.0` notice exists in this repository**, so documentation ships under MIT only. Adding the notice is tracked in §5. |

The Enterprise edition's source, its EULA (`IMS-GOV-01` §1–§4) and its licence-verification code live in the private repository. Its binary contains this repository's MIT code, whose licence and copyright notice must ship with it.

---

## 3. Keeping the Boundary

### 3.1 The direction of dependency

The private repository imports this module. This module never imports the private one. That direction is what keeps every file here MIT: nothing in this repository can call, embed or link Enterprise code.

### 3.2 The exported contract

Packages under `internal/` cannot be imported by another module; the Go toolchain refuses. The Enterprise edition can therefore use only the two exported packages:

- **`app`**: `Main` and `Run`, the entry point every edition starts through.
- **`extension`**: the `Bridge` interface (`Edition`, `Enabled`, `RegisterRoutes`) and `Community()`, the Community edition's bridge, which adds nothing.

ADR-06 states how the contract grows and how breaking changes are released.

### 3.3 Automated checks

| Check | Command | Fails when |
| :--- | :--- | :--- |
| Boundary | `make boundary-check` | An `ee/` folder exists, or `go list -m all` shows any module of the MILE organisation other than this one, such as the private Enterprise module. |
| Contract | `make extension-test` | A module copied outside this repository can no longer register a stub bridge and start the server through `app.Run`. |
| Licences | `make license-check`, `go-licenses` | A module linked into `bin/mile` is not on the permissive allowlist (`DEPENDENCY_LICENSES.md`). |

All three run in `.github/workflows/ci-license-gate.yml` on every pull request into `main`.

---

## 4. Open-Core Legal Template Comparison (`D17`)

For Decision `D17` (`docs/IMPLEMENTATION_PLAN.md` Appendix A: MIT core, DCO, `CC-BY-4.0` docs, MIT deploy files, lawyer to confirm):

| Template / Pattern | Primary Scope | Upstream Licence / Reuse Terms | Strengths for MILE | Adaptation Notes & Limitations |
| :--- | :--- | :--- | :--- | :--- |
| **Developer Certificate of Origin 1.1 (DCO)** | Contribution sign-off (`Signed-off-by:` trailer on every commit) | Published by the Linux Foundation at developercertificate.org. Its own header permits copying and distributing verbatim copies and forbids changing the text, so MILE links to it rather than adapting it. | Lowest friction for contributors; no signature database or bot account; checkable in CI from the commit history alone. Used by the Linux kernel, GitLab and Docker. | Grants only the project's own licence (MIT), not a right to relicense. That fits MILE because the Enterprise edition consumes this repository as an MIT dependency and never relicenses contributed code. Code from outside contributors cannot later be moved into the Enterprise edition without each author's permission. |
| **Single-repository open core** (Mattermost, GitLab: `LICENSE` plus a proprietary `ee/` folder) | One repository with an MIT or Apache core and a commercial folder | The directory split is an industry convention; vendors' subscription texts are proprietary and must not be copied. | Simple to build: one checkout, one CI. | **Used until 2026-12-05, then replaced (ADR-06).** Proprietary files in a public repository were easy to misread as open source, DCO contributions cannot be moved into the folder, and build tags hid files from the default tools. |
| **PolyForm Shield / Fair Source / Elastic v2 (ELv2)** | Source-available non-compete licences | Reuse terms for the licence **texts** are stated by their stewards (polyformproject.org and elastic.co) and have **not been verified for this project**; no CC0 dedication or attribution-only permission is asserted here. Confirm the current terms at the source before copying either text. | Clear, concise drafting. | Candidates for structure only, for the EULA in the private repository. They address managed-service competition rather than per-slot licences, the 14-day grace period and the anti-circumvention rules of `IMS-GOV-01` §4.2. |
| **Creative Commons Attribution 4.0 (`CC-BY-4.0`)** | Documentation prose (`docs/`) | Standard public licence by Creative Commons; usable by reference. | Named by `IMS-GOV-01` §1 (`CC-BY-4.0 / MIT`) for documentation. | **Not yet in effect.** It is a content licence, so it would apply to prose only; `deploy/` stays MIT. No notice exists today, so `docs/` ships under MIT; adding the notice and the attribution requirement is tracked in §5. |

### Selected Direction for MILE

1. **Contribution sign-off:** every commit carries a DCO `Signed-off-by:` trailer, checked in CI (`CONTRIBUTING.md` §2). There is no Contributor License Agreement.
2. **Repository boundary:** two repositories. This one is MIT throughout; the private repository imports it and holds the Enterprise code and EULA (ADR-06).
3. **Documentation and deploy assets:** `deploy/`, `sqlc.yaml`, `Makefile` and CI are MIT. `docs/` ships under MIT only until the `CC-BY-4.0` notice is added (§5), and must not be described as CC-BY licensed before then.

---

## 5. Checklist to Close Decision `D17` Before the Phase 9 Release

Phase 0 establishes the repository boundary, the dependency allowlist and the DCO sign-off requirement. Before any Enterprise artifact is distributed or sold:

- [ ] **Final licensor legal entity:** replace `MILE Contributors / Project Owner (see D17 in docs/IMPLEMENTATION_PLAN.md)` in `LICENSE`, and the licensor in the private repository's EULA, with the registered company or copyright holder.
- [ ] **Governing law and jurisdiction:** state the governing law, courts or venue, and dispute resolution in the EULA.
- [ ] **Template reuse clearance:** have counsel confirm the reuse terms of any PolyForm or ELv2 text consulted for the EULA, and remove third-party trademarks.
- [ ] **Documentation licence notice:** if `docs/` is to be dual licensed per `IMS-GOV-01` §1, add a `CC-BY-4.0` notice (for example `docs/LICENSE-CC-BY-4.0`) and state the attribution requirement. Until then `docs/` is MIT only.
- [ ] **Commercial schedule:** attach warranty, indemnification, support tiers and limitation-of-liability terms, reviewed by counsel, to the EULA.
- [ ] **Licence signing key isolation:** confirm the Ed25519 private key that signs licence files is kept offline, never on a build server or in a repository, and that only the public key is embedded in the Enterprise binary (ADR-08, `SECURITY.md` §8).
- [ ] **Notices in the Enterprise binary:** confirm the Enterprise release ships this repository's MIT licence and copyright notice, and the notices of every dependency.
