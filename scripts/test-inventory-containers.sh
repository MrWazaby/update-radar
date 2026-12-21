#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
CGO_ENABLED=0 go build -o "$work/validator" "$root/scripts/validate_inventory.go"
for image in ubuntu:24.04 fedora:41; do
    docker pull "$image"
    docker run --rm --network none --read-only --tmpfs /tmp:rw,nosuid,exec,size=64m -v "$root":/workspace:ro -v "$work/validator":/validator:ro -e INVENTORY_JSON_VALIDATOR=/validator -w /workspace "$image" bash -c 'bash scripts/test-inventory.sh'
done
