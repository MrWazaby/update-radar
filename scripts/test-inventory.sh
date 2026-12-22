#!/usr/bin/env bash
set -euo pipefail
umask 077

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
script="$root/internal/inventory/update-radar-inventory.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/bin" "$work/out"

cat > "$work/bin/dpkg-query" <<'EOF'
#!/usr/bin/env bash
printf 'openssl\t3.0.13-1\npostgresql-15\t15.10-1\n'
EOF
cat > "$work/bin/rpm" <<'EOF'
#!/usr/bin/env bash
printf 'redis\t7.2.5-1\n'
EOF
cat > "$work/bin/pacman" <<'EOF'
#!/usr/bin/env bash
printf 'caddy 2.8.4-1\n'
EOF
cat > "$work/bin/snap" <<'EOF'
#!/usr/bin/env bash
printf 'Name    Version  Rev  Tracking  Publisher  Notes\ncore22  20250101  1  latest/stable  canonical  -\n'
EOF
cat > "$work/bin/flatpak" <<'EOF'
#!/usr/bin/env bash
printf 'org.example.App\t1.4.2\n'
EOF
for client in curl wget nc ssh; do
    cat > "$work/bin/$client" <<'EOF'
#!/usr/bin/env bash
printf 'unexpected network client\n' >&2
exit 99
EOF
done
chmod +x "$work/bin/"*

export PATH="$work/bin:/usr/local/bin:/usr/bin:/bin"
"$script" --help | grep -F -- '--output <path>' >/dev/null
"$script" --output "$work/out/inventory.json" > "$work/stdout"
cat "$work/stdout"
grep -F "Wrote $work/out/inventory.json" "$work/stdout" >/dev/null
grep -F 'Packages: 6' "$work/stdout" >/dev/null
[[ $(stat -c '%a' "$work/out/inventory.json") == "600" ]]

if [[ -n "${INVENTORY_JSON_VALIDATOR:-}" ]]; then
    "$INVENTORY_JSON_VALIDATOR" "$work/out/inventory.json"
else
    python3 - "$work/out/inventory.json" <<'PY'
import json
import sys
from datetime import datetime
with open(sys.argv[1], encoding="utf-8") as handle:
    report = json.load(handle)
assert report["schema_version"] == "update-radar-inventory/v1"
assert report["script_version"] == "1.0.0"
assert report["report_id"]
assert datetime.fromisoformat(report["generated_at"].replace("Z", "+00:00"))
assert report["hostname"]
assert report["os"]
assert report["architecture"]
assert len(report["packages"]) == 6
assert {item["manager"] for item in report["packages"]} == {"dpkg", "rpm", "pacman", "snap", "flatpak"}
assert all(set(item) == {"name", "version", "manager"} for item in report["packages"])
PY
fi

if "$script" --output "$work/out/inventory.json" >/dev/null 2>&1; then
    printf 'existing output was overwritten without --force\n' >&2
    exit 1
fi
"$script" --output "$work/out/inventory.json" --force >/dev/null
[[ $(stat -c '%a' "$work/out/inventory.json") == "600" ]]

if grep -En '\b(curl|wget|nc|ssh|telnet|ftp|http|tps|eval|systemctl|crontab)\b' "$script"; then
    printf 'forbidden command or option found in inventory script\n' >&2
    exit 1
fi

bash -n "$script"
printf 'inventory script fixtures: PASS\n'
