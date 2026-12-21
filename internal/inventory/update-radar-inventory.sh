#!/usr/bin/env bash
set -euo pipefail
umask 077

script_version="1.0.0"
output=""
force=0
package_count=0
package_file=""
report_file=""

cleanup() {
    if [[ -n "$package_file" && -f "$package_file" ]]; then
        rm -f -- "$package_file"
    fi
    if [[ -n "$report_file" && -f "$report_file" ]]; then
        rm -f -- "$report_file"
    fi
}
trap cleanup EXIT

usage() {
    printf 'Usage: %s --output <path> [--force]\n' "${0##*/}"
    printf 'Write a local Linux package inventory as update-radar-inventory/v1 JSON.\n'
    printf '  --output <path>  Create the JSON report at this path\n'
    printf '  --force          Replace an existing output file\n'
    printf '  --help           Show this help\n'
}

fail() {
    printf 'update-radar-inventory: %s\n' "$1" >&2
    exit 1
}

while [[ $# -gt 0 ]]; do
    case "$1" in
        --output)
            [[ $# -ge 2 ]] || fail "--output requires a path"
            output=$2
            shift 2
            ;;
        --output=*)
            output=${1#*=}
            shift
            ;;
        --force)
            force=1
            shift
            ;;
        --help|-h)
            usage
            exit 0
            ;;
        *)
            fail "unknown argument: $1"
            ;;
    esac
done

[[ -n "$output" ]] || fail "--output is required"
[[ "$output" != "-" ]] || fail "the output must be a regular file path"
if [[ -e "$output" || -L "$output" ]] && [[ "$force" -ne 1 ]]; then
    fail "output exists; choose another path or pass --force"
fi

if [[ "$output" == */* ]]; then
    parent=${output%/*}
    [[ -n "$parent" ]] || parent="/"
else
    parent="."
fi
[[ -d "$parent" ]] || fail "output directory does not exist"
[[ -w "$parent" ]] || fail "output directory is not writable"

package_file=$(mktemp "${TMPDIR:-/tmp}/update-radar-packages.XXXXXX")
report_file=$(mktemp "$parent/.update-radar-report.XXXXXX")

json_escape() {
    local value=$1
    value=$(printf '%s' "$value" | LC_ALL=C tr -d '\000-\010\013\014\016-\037\177')
    value=${value//\\/\\\\}
    value=${value//"/\\"}
    value=${value//$'\n'/\\n}
    value=${value//$'\r'/\\r}
    value=${value//$'\t'/\\t}
    printf '%s' "$value"
}

add_package() {
    local name=$1
    local version=$2
    local manager=$3
    [[ -n "$name" && -n "$version" ]] || return 0
    if [[ "$package_count" -gt 0 ]]; then
        printf ',\n' >> "$package_file"
    fi
    printf '    {"name":"%s","version":"%s","manager":"%s"}' \
        "$(json_escape "$name")" "$(json_escape "$version")" "$(json_escape "$manager")" >> "$package_file"
    package_count=$((package_count + 1))
}

if command -v dpkg-query >/dev/null 2>&1; then
    while IFS=$'\t' read -r name version; do
        add_package "$name" "$version" "dpkg"
    done < <(dpkg-query -W -f='${Package}\t${Version}\n' 2>/dev/null || true)
fi

if command -v rpm >/dev/null 2>&1; then
    while IFS=$'\t' read -r name version; do
        add_package "$name" "$version" "rpm"
    done < <(rpm -qa --qf '%{NAME}\t%{VERSION}-%{RELEASE}\n' 2>/dev/null || true)
fi

if command -v pacman >/dev/null 2>&1; then
    while read -r name version _; do
        add_package "$name" "$version" "pacman"
    done < <(pacman -Q 2>/dev/null || true)
fi

if command -v snap >/dev/null 2>&1; then
    while read -r name version _; do
        [[ "$name" == "Name" ]] && continue
        add_package "$name" "$version" "snap"
    done < <(snap list 2>/dev/null || true)
fi

if command -v flatpak >/dev/null 2>&1; then
    while IFS=$'\t' read -r name version; do
        add_package "$name" "$version" "flatpak"
    done < <(flatpak list --columns=application,version 2>/dev/null || true)
fi

report_id=""
if [[ -r /proc/sys/kernel/random/uuid ]]; then
    IFS= read -r report_id < /proc/sys/kernel/random/uuid || true
fi
if [[ -z "$report_id" ]]; then
    report_id=$(od -An -N16 -tx1 /dev/urandom | tr -d ' \n')
fi

generated_at=$(date -u +%Y-%m-%dT%H:%M:%SZ)
architecture=$(uname -m)
os_name=$(uname -s)
if [[ -r /etc/os-release ]]; then
    while IFS='=' read -r key value; do
        if [[ "$key" == "PRETTY_NAME" ]]; then
            value=${value%\"}
            value=${value#\"}
            os_name=$value
            break
        fi
    done < /etc/os-release
fi

{
    printf '{\n'
    printf '  "schema_version": "update-radar-inventory/v1",\n'
    printf '  "report_id": "%s",\n' "$(json_escape "$report_id")"
    printf '  "generated_at": "%s",\n' "$generated_at"
    if command -v hostname >/dev/null 2>&1; then
        host_name=$(hostname)
    else
        host_name=$(uname -n)
    fi
    printf '  "hostname": "%s",\n' "$(json_escape "$host_name")"
    printf '  "os": "%s",\n' "$(json_escape "$os_name")"
    printf '  "architecture": "%s",\n' "$(json_escape "$architecture")"
    printf '  "script_version": "%s",\n' "$script_version"
    printf '  "packages": [\n'
    if [[ -s "$package_file" ]]; then
        cat "$package_file"
        printf '\n'
    fi
    printf '  ]\n'
    printf '}\n'
} > "$report_file"

chmod 600 "$report_file"
if [[ "$force" -eq 1 ]]; then
    rm -f -- "$output"
fi
set -o noclobber
cat "$report_file" > "$output"
set +o noclobber
chmod 600 "$output"
rm -f -- "$report_file"
report_file=""

printf 'Wrote %s\n' "$output"
printf 'Packages: %d\n' "$package_count"
