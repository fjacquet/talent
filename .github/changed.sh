#!/usr/bin/env bash
# Reads the names of changed files and says what to check. No name at all: everything.
set -euo pipefail
files=$(cat)
has() { [ -z "$files" ] || grep -qE "$1" <<<"$files"; }
# Texts for people change nothing in the program. What no rule knows is code.
code=$(grep -vE '(^|/)[^/]*\.md$|^docs/|^mkdocs\.yml$|^LICENSE$|^\.git[^/]*$|^\.github/workflows/(docs|security)\.yml$' <<<"$files" || true)
say() { if "${@:2}"; then echo "$1=true"; else echo "$1=false"; fi; }
some() { [ -z "$files" ] || [ -n "$1" ]; }
say code some "$code"
say go some "$(grep -vE '^web/([^e]|e2e/|eslint)' <<<"$code" || true)"
say deploy has '^deploy/|^migrations/|^Dockerfile$|^\.dockerignore$|^compose\.yaml$|^\.github/workflows/ci\.yml$'
