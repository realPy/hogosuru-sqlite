#!/bin/sh
#
# ./run.sh            builds with Go, in a few seconds, and opens the page in a Chrome
# ./run.sh tinygo     the same with build.sh: the small program to publish, in docs/
#
# The other arguments are given to hogorun, as -addr 127.0.0.1:8000. Closing the
# browser or Ctrl+C stops it. HEADLESS=true hides the browser.
#
# The profile of this Chrome is temporary: the history of SQL is not kept.
set -e
cd "$(dirname "$0")"
if ! command -v hogorun >/dev/null; then
	echo "hogorun not found: go install github.com/realPy/hogosuru/v2/cmd/hogorun@v2.3.0" >&2
	exit 1
fi
if [ "$1" = tinygo ]; then
	shift
	./build.sh
	# wasm_exec.js must be the one of the compiler.
	set -- -wasm-exec docs/wasm_exec.js "$@" docs/app.wasm
else
	tmp=$(mktemp -d)
	trap 'rm -rf "$tmp"' EXIT
	trap : INT TERM # hogorun gets Ctrl+C too, and closes the browser
	go generate .
	GOOS=js GOARCH=wasm go build -o "$tmp/app.wasm" .
	set -- "$@" "$tmp/app.wasm"
fi
hogorun -headless="${HEADLESS:-false}" -static docs -index index.html -as app.wasm "$@"
