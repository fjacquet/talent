# Shared by the deploy tests. The caller sets $deploy (this directory) and $work (the fake /opt/talent).

fail() { echo "FAIL: $*" >&2; exit 1; }

# Types the sh block that follows "<!-- test: NAME -->" in the README into the reader's shell:
# this one, without -e, keeping what earlier blocks left behind.
step() {
  local script status
  script=$(awk -v mark="<!-- test: $1 -->" '$0 == mark {m=1; next} m && $0 == "```sh" {f=1; next} f && $0 == "```" {exit} f' "$deploy/README.md")
  [ -n "$script" ] || fail "no '$1' block in README.md"
  echo "== README: $1"
  set +euo pipefail
  eval "$script"
  status=$?
  set -euo pipefail
  return "$status"
}

# What the reader does with an editor, in .env unless another file is named.
set_env() {
  local file=${3:-$work/.env}
  sed "s|^#\{0,1\}$1=.*|$1=$2|" "$file" >"$file.new"
  mv "$file.new" "$file"
}
