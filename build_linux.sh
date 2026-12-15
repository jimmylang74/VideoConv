#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p dist
(cd src && go build -trimpath -ldflags "-s -w" -o ../dist/videoconv-linux-amd64 ./os/ubuntu)
echo "Built dist/videoconv-linux-amd64"
