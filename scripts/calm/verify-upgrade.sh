#!/usr/bin/env bash
# Unattended upgrade verification for the current checkout (root, Debian host).
# Usage: verify-upgrade.sh [old-ref]   old-ref = previous fork baseline (default: calm)
#
# Prints which upstream changes touch fork-patched files, then runs every check
# in a network-isolated namespace with synthetic data only: calm checks, full
# backend unit suite, frontend tests/build, embed build, and a disposable
# PostgreSQL (unpacked Debian packages, never installed or exposed) for the
# identity contract and migration rehearsal. Never touches production.
set -uo pipefail

ROOT=$(cd -- "$(dirname -- "$0")/../.." && pwd)
NODE_BIN=${CALM_NODE_BIN:-/root/.local/share/calm-toolchain/node24/bin}
PG_MAJOR=${CALM_PG_MAJOR:-17}
PG_ROOT=/var/cache/calm-pg$PG_MAJOR   # outside /root so the unprivileged server user can read it
PG_PORT=55432

if [ "${CALM_VERIFY_INNER:-}" != 1 ]; then
  set -e
  OLD=${1:-calm}
  [ "$(id -u)" = 0 ] || { echo "root required (network namespace, unprivileged PG user)" >&2; exit 1; }
  [ -z "$(git -C "$ROOT" status --porcelain)" ] || { echo "working tree not clean" >&2; exit 1; }
  OUT=$(mktemp -d /tmp/calm-verify.XXXXXX); chmod 755 "$OUT"
  echo "logs: $OUT"

  # Upstream changes since the old baseline that touch fork-patched files.
  new_up=$(git -C "$ROOT" describe --tags --abbrev=0 --match 'v*' HEAD)
  old_up=$(git -C "$ROOT" describe --tags --abbrev=0 --match 'v*' "$OLD")
  echo "== upstream $old_up -> $new_up; fork-patched files also changed upstream:"
  comm -12 <(git -C "$ROOT" diff --name-only "$old_up" "$new_up" | sort) \
           <(git -C "$ROOT" diff --name-only "$new_up" HEAD | sort) | sed 's/^/   /' | tee "$OUT/touchpoints.txt"
  [ -s "$OUT/touchpoints.txt" ] || echo "   (none)"
  echo "== new migrations:"
  comm -13 <(git -C "$ROOT" ls-tree --name-only "$OLD" backend/migrations/ | sort) \
           <(git -C "$ROOT" ls-tree --name-only HEAD backend/migrations/ | sort) | sed 's/^/   /'

  # Everything that needs the network happens here, before isolation.
  if [ ! -x "$PG_ROOT/usr/lib/postgresql/$PG_MAJOR/bin/postgres" ]; then
    tmp=$(mktemp -d); (cd "$tmp" && apt-get download -q "postgresql-$PG_MAJOR" "postgresql-client-$PG_MAJOR" libpq5 >/dev/null 2>&1)
    for f in "$tmp"/*.deb; do dpkg -x "$f" "$PG_ROOT"; done; rm -rf "$tmp"; chmod -R o+rX "$PG_ROOT"
  fi
  git -C "$ROOT" archive "$OLD" backend/migrations | tar -x -C "$OUT"
  (cd "$ROOT/backend" && go mod download)
  (cd "$ROOT/frontend" && PATH=$NODE_BIN:$PATH pnpm install --frozen-lockfile --ignore-scripts >"$OUT/pnpm-install.log" 2>&1)

  exec unshare -n env CALM_VERIFY_INNER=1 CALM_VERIFY_OUT="$OUT" "$0"
fi

# ---- inside the isolated network namespace ----
OUT=$CALM_VERIFY_OUT
ip link set lo up
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy
export PATH=$NODE_BIN:$PATH GOFLAGS=-mod=readonly
RESULTS=()
step() {
  local name=$1; shift
  printf '%-34s ' "$name"
  if "$@" >"$OUT/$name.log" 2>&1; then RESULTS+=("PASS $name"); echo PASS
  else RESULTS+=("FAIL $name"); echo "FAIL ($OUT/$name.log)"; fi
}
B=$ROOT/backend

step calm-check          bash "$ROOT/scripts/calm/check.sh"
step backend-unit        sh -c "cd '$B' && go test -p 3 -tags unit ./... -count=1 -timeout=600s"
step frontend-test       sh -c "cd '$ROOT/frontend' && pnpm run test:run"
step frontend-build      sh -c "cd '$ROOT/frontend' && pnpm run build"
step backend-embed-build sh -c "cd '$B' && go build -trimpath -tags embed -ldflags '-X main.Version=0.0.0-verify' -o '$OUT/sub2api' ./cmd/server"
step embed-web-test      sh -c "cd '$B' && go test -tags 'unit embed' ./internal/web -count=1"

# Disposable PostgreSQL, run as nobody, reachable only inside this namespace.
PGB=$PG_ROOT/usr/lib/postgresql/$PG_MAJOR/bin
export LD_LIBRARY_PATH=$PG_ROOT/usr/lib/x86_64-linux-gnu
as_nobody() { setpriv --reuid=nobody --regid=nogroup --clear-groups --reset-env env LD_LIBRARY_PATH="$LD_LIBRARY_PATH" "$@"; }
install -d -o nobody -g nogroup "$OUT/pgdata" "$OUT/pgsock"
if as_nobody "$PGB/initdb" -D "$OUT/pgdata" -U calm -A trust --no-sync >"$OUT/pg-init.log" 2>&1 &&
   as_nobody "$PGB/pg_ctl" -D "$OUT/pgdata" -l "$OUT/pgsock/server.log" -w start \
     -o "-c listen_addresses=127.0.0.1 -p $PG_PORT -k $OUT/pgsock -c fsync=off" >>"$OUT/pg-init.log" 2>&1; then
  trap 'as_nobody "$PGB/pg_ctl" -D "$OUT/pgdata" -m fast stop >/dev/null 2>&1' EXIT
  U=postgres://calm@127.0.0.1:$PG_PORT
  "$PGB/createdb" -h 127.0.0.1 -p $PG_PORT -U calm identity
  step pg-identity-contract      env CALM_IDENTITY_TEST_DSN="$U/identity?sslmode=disable" sh -c "cd '$B' && go test ./internal/repository -run '^TestCalmClaudeIdentity' -count=1 -v"
  step pg-identity-contract-race env CALM_IDENTITY_TEST_DSN="$U/identity?sslmode=disable" sh -c "cd '$B' && go test -race ./internal/repository -run '^TestCalmClaudeIdentity' -count=1"
  step pg-migration-rehearsal    env CALM_MIGRATION_TEST_DSN="$U/postgres?sslmode=disable" CALM_OLD_MIGRATIONS="$OUT/backend/migrations" \
    sh -c "cd '$B' && go test ./internal/repository -run '^TestCalmMigration' -count=1 -v"
  # A skipped opt-in test would otherwise look like a pass.
  for f in pg-identity-contract pg-migration-rehearsal; do
    grep -q -- '--- SKIP' "$OUT/$f.log" && RESULTS+=("FAIL $f-skipped")
  done
else
  RESULTS+=("FAIL pg-start"); echo "PostgreSQL failed to start ($OUT/pg-init.log)"
fi

echo; echo "== summary (PostgreSQL $PG_MAJOR; production may differ)"
printf '%s\n' "${RESULTS[@]}" | tee "$OUT/summary.txt"
! grep -q '^FAIL' "$OUT/summary.txt"
