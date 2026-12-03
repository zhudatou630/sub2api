# v0.2.27 integration review

## Status and source

Merged into `calm` and tagged `calm-v0.2.27-identity.1`. The tag identifies source only: it publishes no image, and image publication and deployment remain separate operations.

- Fork starting point: `736c09346` (`calm`, checkpoint `calm-v0.2.24-identity.2` plus documentation and the verification script).
- Reviewed upstream tag: `v0.2.27`, peeled commit `4f41f253f4422753ce7ba16f7ad7ab5d0bdf05e5` (253 commits after `v0.2.24`, covering `v0.2.25`, `v0.2.26` and `v0.2.27`).
- Integration branch: `update/v0.2.27`; upstream merged with `--no-ff`, then `calm` fast-forwarded.
- The review itself performed no push, tag, CI publication or deployment. Merging, tagging and pushing were done afterwards as separate authorized steps; CI remains disabled at repository level.
- Conflicts:
  - `backend/cmd/server/wire_gen.go`: `ProvideAccountUsageService` keeps the fork's `identityService` and adds upstream's new `opsService` argument. `wire diff ./cmd/server` (wire v0.7.0) reports no difference from generated output.
  - `README.md` keeps the fork version (upstream only changed sponsor entries); `README_CN.md` / `README_JA.md` stay deleted.
- Fork change after merge: one upstream unit test (`TestAnthropicBridgesSampleSubscriptionWindows`) constructed `GatewayService` without `IdentityService`, so the fork correctly failed closed with `claude identity unavailable`. The test now injects the standard synthetic `calmStore()` fixture; assertions are unchanged and no production code changed.
- An independent read-only review (GPT-6.2 Astra, high) reached the same conclusions and found only the test fixture above.

## Semantic review

Clean auto-merge was not treated as compatibility. Upstream changes were checked against the fork's identity and maintenance boundaries:

1. **Identity.** No change to ClientID storage, `identity_service`, `metadata.user_id` rewriting or session derivation. Auto-merged fork-patched files only gain the new `ApplyHeaderOverrides(ctx, ...)` signature, Claude usage accounting (`thinking_tokens`), tool-name stream restoration, and subscription-window sampling from existing 2xx response headers on the Chat/Responses bridges. No new Anthropic OAuth/setup-token outbound path; the new upstream-group preview excludes Anthropic non-API-key accounts before sending.
2. **Header override variables (v0.2.25).** `{{user_id}}` / `{{api_key_id}}` / `{{group_id}}` / `{{request_id}}` templates expand only for `api_key` accounts. Anthropic header overrides remain eligible only for `api_key`, so OAuth/setup-token accounts still get no overrides and the server-owned bundle is applied as before.
3. **Default bundle.** `internal/pkg/claude` is unchanged between `v0.2.24` and `v0.2.27`; `DefaultHeaders()` and the CLI version source are untouched; downstream headers still cannot override the bundle.
4. **Wire/constructors.** Only `ProvideAccountUsageService` gained `opsService`; identity injection is preserved in production wiring.
5. **Dangerous maintenance.** New admin routes are content-moderation account search and upstream-group preview only. The updater checksum change in `v0.2.26` was reverted upstream in the same release (net no diff in `update_service.go`). Fork `403 DANGEROUS_MAINTENANCE_DISABLED` boundaries remain and their tests pass.
6. **Migrations.** No new migration file. Existing SQL, including `900001_calm_claude_identity.sql`, is byte-identical.
7. **Other.** No change to credentials refresh for Anthropic OAuth, egress/proxy selection, TLS fingerprinting or session algorithms. Upstream scheduling changes (sticky-session compare-and-bind after long forwards, transport-error classification refactor with identical Anthropic-side effect, OpenAI pre-output reset retry) are upstream behavior and were adopted as is. Go toolchain stays `1.27.4`; dependency updates are `gorilla/websocket` (GO-2026-6278) and `golang.org/x/image` `v0.45.0`.

## Verification environment

Same as the v0.2.24 review, via `scripts/calm/verify-upgrade.sh calm`: Go `1.27.4` with `-mod=readonly`; Node `24.22.3` / pnpm `9.15.9` with frozen lockfile and lifecycle scripts disabled; all tests in a separate network namespace without proxies; disposable PostgreSQL `17` unpacked from Debian packages. No host service, production database/Redis or real model was used.

## Results

First run (merge commit only): all checks passed except `backend-unit`, whose only failure was the identity-fixture test above. Final run after the test fix:

| Check | Result |
|---|---|
| `bash scripts/calm/check.sh` | PASS |
| Backend full unit suite (network-isolated) | PASS: 61 test-bearing packages, 50 without tests |
| Frontend full Vitest | PASS: 394 files, 3269 tests |
| Frontend `pnpm run build` | PASS |
| Backend `-tags embed` build | PASS; binary not run or deployed |
| Embedded web tests (`-tags 'unit embed'`) | PASS |
| Real PostgreSQL identity contract, plain and `-race` | PASS |
| Migration rehearsal: two concurrent fresh `ApplyMigrations`, upgrade from `calm` with synthetic identities | PASS: no new migration applied; identities unchanged |

## Limits

Not validated: production topology, data volume or lock contention, PostgreSQL 18 (production major version), Docker image build, live provider behavior, container-based integration tests, browser E2E and rollback rehearsal. `backend/cmd/server/VERSION` in the upstream tag is now `0.2.27`, but builds should still pass an explicit fork version. Deployment, database maintenance and restart require separate authorization.
