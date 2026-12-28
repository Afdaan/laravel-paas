#!/bin/bash
set -euo pipefail

fail() {
  echo "FAIL: $*" >&2
  return 1
}

check_policy() {
  local root="$1"
  local script file non_comments

  for script in start.sh stop.sh infra.sh deploy-app.sh; do
    file="$root/scripts/$script"
    if [ ! -f "$file" ]; then
      fail "missing script: $script" || return 1
    fi

    non_comments=$(grep -vE '^[[:space:]]*#' "$file" || true)

    if ! grep -q 'ensure_tenant_storage_root' <<< "$non_comments"; then
      fail "missing ensure_tenant_storage_root in $script" || return 1
    fi

    if grep -Eq 'chown[[:space:]]+-R[^#]*(PROJECTS_PATH|DATA_PATH|storage/projects|storage/data|storage/?([[:space:]]|$|"))' <<< "$non_comments"; then
      fail "recursive chown on tenant storage forbidden in $script" || return 1
    fi

    if grep -Eq 'chmod[^#]*(PROJECTS_PATH|DATA_PATH|storage/data|storage/projects|storage_dir)' <<< "$non_comments"; then
      fail "chmod on tenant storage forbidden in $script" || return 1
    fi

    if grep -Fq -- '-exec chmod' <<< "$non_comments"; then
      fail "find -exec chmod forbidden in $script" || return 1
    fi
  done
}

self_test() {
  local root="$1" tmp fixture case_dir path content idx=0
  tmp=$(mktemp -d)
  fixture="$tmp/fixture"
  mkdir -p "$fixture/scripts"
  cp "$root/scripts/start.sh" "$root/scripts/stop.sh" "$root/scripts/infra.sh" "$root/scripts/deploy-app.sh" "$fixture/scripts/"
  check_policy "$fixture"

  while IFS='|' read -r path content; do
    idx=$((idx + 1))
    case_dir="$tmp/case-$idx"
    cp -R "$fixture" "$case_dir"
    printf '\n%s\n' "$content" >> "$case_dir/$path"
    if check_policy "$case_dir" 2>/dev/null; then
      rm -rf "$tmp"
      fail "policy mutation passed ($path): $content"
      return 1
    fi
  done <<'MUTATIONS'
scripts/deploy-app.sh|sudo chown -R 1000:1000 "$DATA_PATH"
scripts/stop.sh|chmod 777 "$DATA_PATH"
scripts/infra.sh|sudo chown -R $(id -u):$(id -g) storage/
scripts/start.sh|find "$PROJECTS_PATH" -type f -exec chmod 664 {} +
MUTATIONS
  rm -rf "$tmp"
}

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
check_policy "$root"
self_test "$root"

# Exercise the real helper without sudo privileges, including repeat deployment.
(
  source "$root/scripts/storage-permissions.sh"
  tmp=$(mktemp -d)
  trap 'rm -rf "$tmp"' EXIT
  sudo() { command "$@"; }
  dir="$tmp/tenant data"
  ensure_tenant_storage_root "$dir" "$(id -u)" "$(id -g)"
  mkdir -p "$dir/project/public"
  printf 'existing' > "$dir/project/public/file"
  chmod 750 "$dir"
  chmod 700 "$dir/project/public"
  chmod 600 "$dir/project/public/file"
  snapshot() { find "$dir" -printf '%p %U:%G %m %C@\n' | sort; }
  before=$(snapshot)
  sudo() { fail "unexpected privileged operation on existing storage"; }
  ensure_tenant_storage_root "$dir" 123 456
  [[ "$(snapshot)" == "$before" ]] || fail "existing tenant metadata changed"
  ln -s "$dir" "$tmp/link"
  if ensure_tenant_storage_root "$tmp/link/" 123 456 2>/dev/null; then
    fail "symlink root accepted"
  fi
)
