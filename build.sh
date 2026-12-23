#!/bin/sh
# Builds docs/ with TinyGo, or with Go if it is missing (much bigger). TINYGO may
# give its path.
set -e
cd "$(dirname "$0")"
go generate .
# install, as the files of the module cache are read-only.
install -m 644 "$(go list -m -f '{{.Dir}}' github.com/realPy/hogosuru/v2)/glue/hogosuru.js" docs/
# A new page must not get the style of the previous one from the cache.
version=$(sha256sum docs/style.css | cut -c1-10)
sed -i "s|href=\"style.css[^\"]*\"|href=\"style.css?v=$version\"|" docs/index.html
if tinygo=$(command -v "${TINYGO:-tinygo}"); then
	"$tinygo" build -no-debug -opt=z -target wasm -o docs/app.wasm .
	install -m 644 "$("$tinygo" env TINYGOROOT)/targets/wasm_exec.js" docs/
else
	GOOS=js GOARCH=wasm go build -trimpath -ldflags='-s -w' -o docs/app.wasm .
	install -m 644 "$(go env GOROOT)/lib/wasm/wasm_exec.js" docs/
fi
ls -l docs/app.wasm
