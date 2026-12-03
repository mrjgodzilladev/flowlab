#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
npm --prefix frontend ci
npm --prefix frontend run build
mkdir -p bin
go build -trimpath -o bin/flowlab ./cmd/flowlab
