#!/bin/bash
# Only the process that created the platform root may initialize it.
ensure_tenant_storage_root() {
    local dir="$1" uid="$2" gid="$3"
    while [[ "$dir" == */ && "$dir" != / ]]; do dir=${dir%/}; done
    if [[ -z "$dir" || "$dir" == / || -L "$dir" ]]; then
        echo "[ERROR] Invalid tenant storage root: $dir" >&2
        return 1
    fi
    [[ ! -d "$dir" ]] || return 0
    sudo mkdir -p -- "$(dirname -- "$dir")" || return 1
    if sudo mkdir -m 775 -- "$dir"; then
        sudo chown -h -- "${uid}:${gid}" "$dir"
    else
        # Another process may have created it concurrently.
        [[ -d "$dir" && ! -L "$dir" ]]
    fi
}
