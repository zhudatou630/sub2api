# v0.2.29 integration review

## Status and source

Merged into `calm` and tagged `calm-v0.2.29-identity.1`. The tag identifies source only; it does not publish an image or deploy anything. The Gemini fallback guard is in `3116c50d6`. The full isolated rerun passed, and the post-fix review found no blocking regressions.

- Fork starting point: `87b1706c5` (`calm`, checkpoint `calm-v0.2.27-identity.1`).
- Reviewed upstream tag: `v0.2.29`, peeled commit `b0d97176144fddc6e860a011bb43e10397650165` (262 commits after `v0.2.27`, covering `v0.2.28` and `v0.2.29`).
- Integration branch: `update/v0.2.29`; upstream merged with `--no-ff --no-commit`, then committed as `83d86ea13` after build and vet. After the fix and review, `calm` fast-forwarded to `b9b9b2a1b` before the baseline documentation update.
- Conflicts: upstream only removed two sponsor entries from each README. Kept the fork's Chinese `README.md`; `README_CN.md` and `README_JA.md` stay deleted. No code conflicts.
- Pre-merge `go vet -tags unit` caught a one-argument `NewIdentityService` in `TestForwardAsChatCompletions_TopLevelAutoCache`. Service vet and that test passed on a clean export of `v0.2.29`. The merge supplies the fork's `calmStore()` for OAuth and an identity service with the same fixture for setup-token. Assertions are unchanged; no fork production code was changed to accommodate the test.

## Semantic review

Compared `v0.2.27` → `v0.2.29` against the fork's patch and the verification script's overlap list. All 61 pre-existing backend/frontend patch files retain the same added and removed lines relative to their respective upstream tags. The merge adds the cache-control fixture adaptation above; the only additional source changes are the Gemini guard and its tests. After two initial read-only reviews, Claude Opus 5.5 (high) independently reviewed the full `87b1706c5` → `3116c50d6` candidate, including the fix, and found no high- or medium-severity blockers. This was static review, separate from the test run below.

1. **Identity.** No upstream replacement for `calm_claude_identities`. The store and `identity_service.go` are unchanged: insert only if absent, reread the winner, reject reserved NULL, malformed IDs and storage errors. Messages, Chat/Responses bridges, token-rotation retries, `count_tokens`, ordinary Claude usage and admin connection/model probes still use the identity service. The new composite dispatch keeps Anthropic accounts on the generic Claude chain; Ollama and multi-protocol probes do not create a new Anthropic OAuth/setup-token path. Parseable `metadata.user_id` still gets the durable device ID and the existing derived session, including optional masking. Neither Claude session derivation nor the sticky hash formula changed.
2. **Claude compatibility.** `v0.2.28` adds top-level auto caching to Chat → Claude API-key requests (opt out with `false` or `null`), not OAuth/setup-token. A supplied top-level cache object now counts toward the four-breakpoint limit. Both bridges map non-failover errors; multi-protocol API-key targets use protocol-specific base URLs, and unsupported `count_tokens` paths are skipped, rejected or estimated locally. `v0.2.29` changes GPT-6.3 reasoning conversion, not the native Claude identity path.
3. **Default bundle.** `internal/pkg/claude`, the version resolver and synchronization service are unchanged. The server still chooses manual/synced CLI version, then environment/built-in fallback (`2.1.321`). `ApplyFingerprint` applies `DefaultHeaders()` after allowed header copies; account overrides remain API-key only for Anthropic. Downstream headers cannot replace the OAuth/setup-token UA/SDK bundle. This is not a ban on all other native headers.
4. **Wire/constructors.** `NewAdminService` gains `billingService`; `ProvideGatewayHandler` gains `openAIGatewayHandler`. `NewClaudeIdentityStore(db)` still feeds `NewIdentityService` and the gateway, usage and test services retain identity injection. Wire `v0.7.0` reports no generated diff.
5. **Dangerous maintenance.** No new admin routes or handlers bypass the `403 DANGEROUS_MAINTENANCE_DISABLED` policy for update, rollback/version selection, restart, whole-DB restore, audit clearing, usage cleanup creation or manual system-log cleanup. Local-only version checks and zero-retention skip behavior remain. No new fork frontend changes.
6. **Migrations.** `v0.2.28` adds `243_ollama_cloud_channel_monitor_provider.sql`; `ollama_cloud_platform_migration_test.go` is a test, not a second migration. `v0.2.29` adds none. When needed, `243` drops and recreates the provider CHECK on `channel_monitors` and `channel_monitor_request_templates`, adding `ollama_cloud`. No application-row DML. Expect `ACCESS EXCLUSIVE` table locks and validation scans until transaction commit, not a lock-free change. Old provider values remain valid; older applications may not understand new Ollama records. The runner uses an advisory lock and full filenames/checksums, so `243` runs even after `900001`. All existing SQL including `900001_calm_claude_identity.sql` is byte-identical.
7. **Other.** No application-level change to native Claude credential refresh, proxy selection or TLS profiles. Host-allowlisted JSON gzip, Codex zstd and simple-mode group isolation default off. Composite groups can now pool multiple providers claiming one public model, changing account, egress and billing. OpenAI changes include WS continuation errors instead of silent history loss, account/proxy stream isolation, actual-model cooldowns, GPT-6.3 Astra, relay tier billing and per-window auto-reset options. Antigravity quota caching is token-scoped. Gemini Responses can retain input/output history in Redis for 24 hours by default (4 MiB limit; `store: false` opts out of writing).
8. **Security.** `v0.2.28` unifies malformed/conflicting custom-key creation errors as `400 API_KEY_UNAVAILABLE`, hardens prompt audit handling of inline images and updates DOMPurify (locked `3.5.1`, GHSA-hrxw-jjj6-2g2j) and vue-i18n (`11.4.25`, GHSA-9qc3-h48f-7h96). `v0.2.29` updates Go to `1.27.5` and `x/net` to `v0.64.0` for GO-2026-7052.

### Review findings and follow-up

- **Fixed: Gemini credential isolation (`3116c50d6`).** A `ClaudeCodeOnly` fallback can change the selected platform after handler dispatch. `GeminiMessagesCompatService.Forward` now requires a Gemini account. `ForwardNative` also permits an Antigravity API-key relay with an explicit base URL. A mismatch returns a protocol-specific 502 before upstream I/O, without rerouting or changing credentials. Two existing fixtures now specify `PlatformGemini`; assertions are unchanged. The new synthetic test caught an unexpected native upstream call before the fix. Both entry points now make zero calls for incompatible accounts, and the configured relay still receives one call via the fake transport. This is not evidence of a production disclosure.
- **Remaining boundaries.** Gemini Chat/Responses handlers already check the selected platform; their service methods rely on those callers. The generic pool does not enforce the full native OpenAI stream-circuit check. Leave Anthropic hosts out of the optional gzip allowlist to preserve existing request encoding.
- **Existing limits, not new regressions.** Missing or unparseable metadata is not always synthesized or rewritten; native session headers can survive without a parseable body session. The separate Claude reset-credit service uses its own OAuth headers without `IdentityService`. Early `count_tokens` identity failure stops forwarding but can return without writing an HTTP error. Existing handler diagnostics can include downstream metadata/session values. These behaviors were not changed as part of the upstream merge.

## Verification environment

`bash scripts/calm/verify-upgrade.sh calm` on clean `3116c50d6`: Go `1.27.5` with `-mod=readonly`; Node `24.22.3` / pnpm `9.15.9` with frozen lockfile and lifecycle scripts disabled. Tests ran in a separate network namespace without proxies, with synthetic inputs and a disposable PostgreSQL `17`. No production database, Redis, service, model or usage request was used.

## Results

Pre-merge `go build ./...`, related-package `go vet -tags unit`, the cache-control and fail-closed regression tests, and `wire diff ./cmd/server` passed after fixture adaptation. The initial full run on `83d86ea13` passed. After the Gemini fix, build, related-package vet and targeted Gemini tests passed again. The final full rerun on `3116c50d6` exited zero (9/9 checks):

| Check | Result |
|---|---|
| `bash scripts/calm/check.sh` | PASS |
| Backend full unit suite (network-isolated) | PASS: 61 test-bearing packages, 50 without tests |
| Frontend full Vitest | PASS: 396 files, 3358 tests |
| Frontend `pnpm run build` | PASS |
| Backend `-tags embed` build | PASS; binary not run or deployed |
| Embedded web tests (`-tags 'unit embed'`) | PASS |
| Real PostgreSQL identity contract, plain and `-race` | PASS |
| Migration rehearsal: two concurrent fresh `ApplyMigrations`, upgrade from `calm` | PASS: `243` recorded; established, reserved NULL and soft-deleted synthetic identities preserved; replacement rejected |

## Limits

Not validated: production routing/configuration, data volumes, lock waits, PostgreSQL 18, live providers or TLS handshakes, Docker image build, container integration, browser E2E and rollback. Upstream `backend/cmd/server/VERSION` is `0.2.29`; builds from `calm-v0.2.29-identity.1` should explicitly set application version `0.2.29-calm.1`. Deployment requires separate authorization.
