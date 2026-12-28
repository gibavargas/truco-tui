#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DIST_DIR="$ROOT_DIR/browser-edition/dist"

if [[ ! -d "$DIST_DIR" ]]; then
  echo "browser dist missing: $DIST_DIR" >&2
  exit 1
fi

if [[ ! -f "$DIST_DIR/truco-api" && ! -f "$DIST_DIR/truco-api.exe" ]]; then
  echo "browser dist missing compiled API binary (truco-api)" >&2
  exit 1
fi

if find "$DIST_DIR" -type f | grep -E '/[^/]* 2(\.[^/]+)?$' >/dev/null 2>&1; then
  echo "browser dist contains duplicate-looking files:" >&2
  find "$DIST_DIR" -type f | grep -E '/[^/]* 2(\.[^/]+)?$' >&2
  exit 1
fi

tmp_expected="$(mktemp)"
tmp_actual="$(mktemp)"
trap 'rm -f "$tmp_expected" "$tmp_actual"' EXIT

css_assets="$(cd "$DIST_DIR" && find ./assets -maxdepth 1 -type f -name 'app.*.css' | sort)"
js_assets="$(cd "$DIST_DIR" && find ./assets -maxdepth 1 -type f -name 'app.*.js' | sort)"
wasm_assets="$(cd "$DIST_DIR" && find ./assets -maxdepth 1 -type f -name 'truco.*.wasm' | sort)"
wasm_exec_assets="$(cd "$DIST_DIR" && find ./assets -maxdepth 1 -type f -name 'wasm_exec.*.js' | sort)"
css_count="$(printf '%s\n' "$css_assets" | sed '/^$/d' | wc -l | tr -d ' ')"
js_count="$(printf '%s\n' "$js_assets" | sed '/^$/d' | wc -l | tr -d ' ')"
wasm_count="$(printf '%s\n' "$wasm_assets" | sed '/^$/d' | wc -l | tr -d ' ')"
wasm_exec_count="$(printf '%s\n' "$wasm_exec_assets" | sed '/^$/d' | wc -l | tr -d ' ')"

if [[ "$css_count" != "1" || "$js_count" != "1" || "$wasm_count" != "1" || "$wasm_exec_count" != "1" ]]; then
  echo "browser dist must contain exactly one cache-busted app CSS, app JS, truco WASM, and wasm_exec JS asset" >&2
  find "$DIST_DIR/assets" -maxdepth 1 -type f | sort >&2
  exit 1
fi

for asset in "$css_assets" "$js_assets" "$wasm_assets" "$wasm_exec_assets"; do
  if ! grep -Fq "/${asset#./}" "$DIST_DIR/index.html"; then
    echo "browser dist index.html does not reference /${asset#./}" >&2
    exit 1
  fi
done

cat <<'EOF' | sort >"$tmp_expected"
./apple-touch-icon.png
./favicon.ico
./favicon.png
./favicon.svg
./fonts/LICENSE-DM-Sans.txt
./fonts/LICENSE-DM-Serif-Display.txt
./fonts/dm-sans-latin-ext.woff2
./fonts/dm-sans-latin.woff2
./fonts/dm-serif-display-italic-latin-ext.woff2
./fonts/dm-serif-display-italic-latin.woff2
./fonts/dm-serif-display-latin-ext.woff2
./fonts/dm-serif-display-latin.woff2
./index.html
./manifest.webmanifest
./og-image.png
./robots.txt
./sitemap.xml
./sw.js
EOF
printf '%s\n' "$css_assets" "$js_assets" "$wasm_assets" "$wasm_exec_assets" >>"$tmp_expected"
sort -o "$tmp_expected" "$tmp_expected"
(cd "$DIST_DIR" && find . -type f ! -name 'truco-api' ! -name 'truco-api.exe' | sort) >"$tmp_actual"

if ! diff -u "$tmp_expected" "$tmp_actual"; then
  echo "browser dist contents do not match the static browser client layout" >&2
  exit 1
fi

api_bin="$DIST_DIR/truco-api"
if [[ ! -x "$api_bin" && -x "$DIST_DIR/truco-api.exe" ]]; then
  api_bin="$DIST_DIR/truco-api.exe"
fi

if command -v curl >/dev/null 2>&1 && [[ -x "$api_bin" ]]; then
  port="${TRUCO_BROWSER_SMOKE_PORT:-19090}"
  smoke_log="$(mktemp)"
  TRUCO_API_HOST=127.0.0.1 TRUCO_API_PORT="$port" "$api_bin" >"$smoke_log" 2>&1 &
  smoke_pid=$!
  cleanup() {
    kill "$smoke_pid" >/dev/null 2>&1 || true
    wait "$smoke_pid" >/dev/null 2>&1 || true
    rm -f "$smoke_log"
  }
  trap cleanup EXIT

  ready=0
  for _ in {1..40}; do
    if curl -fsS "http://127.0.0.1:${port}/" >/dev/null 2>&1; then
      ready=1
      break
    fi
    sleep 0.25
  done

  if [[ "$ready" -ne 1 ]]; then
    if grep -q "bind: operation not permitted" "$smoke_log"; then
      echo "skipping browser dist smoke server startup because local bind is not permitted in this environment" >&2
      cleanup
      trap 'rm -f "$tmp_expected" "$tmp_actual"' EXIT
      exit 0
    fi
    echo "browser dist smoke server did not become ready on port ${port}" >&2
    cat "$smoke_log" >&2
    exit 1
  fi

  curl -fsS "http://127.0.0.1:${port}/" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/manifest.webmanifest" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/sw.js" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/favicon.ico" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/og-image.png" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/robots.txt" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/sitemap.xml" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/${css_assets#./}" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/${js_assets#./}" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/${wasm_assets#./}" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/${wasm_exec_assets#./}" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/fonts/dm-sans-latin.woff2" >/dev/null
  curl -fsS "http://127.0.0.1:${port}/fonts/dm-serif-display-latin.woff2" >/dev/null

  cleanup
  trap 'rm -f "$tmp_expected" "$tmp_actual"' EXIT
fi
