#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
cd "$root"
export TZ=UTC
export SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct)}

cd "$root/frontend"
npm ci
npm run typecheck
npm test
npm run build

cd "$root"
find web -mindepth 1 -maxdepth 1 ! -name .gitkeep -exec rm -rf {} +
cp -a frontend/.output/public/. web/

go test ./...
mkdir -p dist
for arch in amd64 arm64; do
    CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -buildvcs=false -trimpath -ldflags="-s -w -buildid= -X main.version=${VERSION:-dev}" -o "dist/update-radar-linux-$arch" .
done
cd dist
sha256sum update-radar-linux-amd64 update-radar-linux-arm64 > SHA256SUMS
sha256sum -c SHA256SUMS
