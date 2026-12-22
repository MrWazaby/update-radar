#!/usr/bin/env bash
set -euo pipefail
umask 077

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
binary=${1:-"$root/dist/update-radar-linux-amd64"}
binary=$(realpath "$binary")
work=$(mktemp -d)
pid=''
cleanup() {
    if [[ -n "$pid" ]]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" 2>/dev/null || true
    fi
    rm -rf "$work"
}
trap cleanup EXIT

port=$(python3 - <<'PY'
import socket
with socket.socket() as sock:
    sock.bind(("127.0.0.1", 0))
    print(sock.getsockname()[1])
PY
)
origin="http://127.0.0.1:$port"
env -i PATH=/nonexistent HOME="$work" TZ=UTC APP_ENCRYPTION_KEY=0123456789abcdef0123456789abcdef UPDATE_RADAR_DISABLE_SCHEDULER=true "$binary" serve --data-dir "$work/data" --listen-address 127.0.0.1 --port "$port" --external-url "$origin" >"$work/server.log" 2>&1 &
pid=$!

ready=false
for _ in {1..60}; do
    if curl -fsSL "$origin/login" -o "$work/login.html" 2>/dev/null; then
        ready=true
        break
    fi
    if ! kill -0 "$pid" 2>/dev/null; then
        cat "$work/server.log" >&2
        exit 1
    fi
    sleep 0.25
done
if [[ "$ready" != true ]]; then
    cat "$work/server.log" >&2
    exit 1
fi

grep -F 'id="__nuxt"' "$work/login.html" >/dev/null
curl -fsSL -D "$work/headers" "$origin/updates/example" -o "$work/fallback.html"
grep -F 'id="__nuxt"' "$work/fallback.html" >/dev/null
grep -Fi "Content-Security-Policy: default-src 'self'" "$work/headers" >/dev/null
grep -Fi 'X-Content-Type-Options: nosniff' "$work/headers" >/dev/null

curl -fsS -X POST "$origin/api/v1/auth/register" -H 'Content-Type: application/json' -H 'X-Update-Radar: 1' --data '{"email":"smoke@example.com","password":"smoke-test-password-123","passwordConfirm":"smoke-test-password-123","name":"Smoke Test"}' -o "$work/register.json"
token=$(curl -fsS -X POST "$origin/api/collections/users/auth-with-password" -H 'Content-Type: application/json' --data '{"identity":"smoke@example.com","password":"smoke-test-password-123"}' | python3 -c 'import json,sys; print(json.load(sys.stdin)["token"])')
curl -fsS -H "Authorization: Bearer $token" "$origin/api/v1/scripts/update-radar-inventory.sh" -o "$work/inventory.sh"
grep -F 'set -euo pipefail' "$work/inventory.sh" >/dev/null
cmp -s "$work/inventory.sh" "$root/internal/inventory/update-radar-inventory.sh"

printf 'clean binary smoke: PASS (%s)\n' "$origin"
