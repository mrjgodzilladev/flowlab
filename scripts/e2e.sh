#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
test_dir=$(mktemp -d)
port=${FLOWLAB_TEST_PORT:-18077}
if [[ -n "${FLOWLAB_TEST_BINARY:-}" ]]; then
  test_binary=$FLOWLAB_TEST_BINARY
else
  test_binary=$test_dir/flowlab
  go build -o "$test_binary" ./cmd/flowlab
fi
"$test_binary" -data "$test_dir/test.db" -port "$port" >"$test_dir/server.log" 2>&1 &
pid=$!
cleanup() {
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
  unlink "$test_dir/test.db" 2>/dev/null || true
  unlink "$test_dir/server.log"
  if [[ "$test_binary" == "$test_dir/flowlab" ]]; then unlink "$test_binary"; fi
  rmdir "$test_dir"
}
trap cleanup EXIT
export FLOWLAB_TEST_URL="http://127.0.0.1:$port"
for attempt in {1..50}; do
  if curl --silent --fail "$FLOWLAB_TEST_URL/" >/dev/null; then
    npm --prefix frontend run e2e -- "$@"
    exit
  fi
  if ! kill -0 "$pid" 2>/dev/null; then break; fi
  sleep .1
done
cat "$test_dir/server.log" >&2
exit 1
