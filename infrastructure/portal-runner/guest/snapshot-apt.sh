# Sourced by the root guest installer. All inputs, including the install
# callback, are supplied by that installer (or by a private repository test).
with_snapshot_apt() (
  set -euo pipefail
  local snapshot=$1 mirror=$2 keyring=$3 suites=$4 components=$5
  shift 5
  local snapshot_apt_dir
  snapshot_apt_dir=$(mktemp -d /var/tmp/robotgo-snapshot-apt.XXXXXXXX) || return
  readonly snapshot_apt_dir
  trap 'result=$?; rm -rf -- "$snapshot_apt_dir" || exit 1; exit "$result"' EXIT
  trap 'exit 129' HUP
  trap 'exit 130' INT
  trap 'exit 143' TERM
  # The _apt sandbox needs traversal, not permission to modify the sources.
  chgrp "$(id -g _apt)" "$snapshot_apt_dir" || return
  chmod 0710 "$snapshot_apt_dir" || return
  install -d -m 0755 "$snapshot_apt_dir/lists" "$snapshot_apt_dir/archives" || return
  local mirrorlist="$snapshot_apt_dir/mirrors.list"
  printf '%s\tpriority:1 type:index\n' "$snapshot" >"$mirrorlist" || return
  chmod 0644 "$mirrorlist" || return
  cat >"$snapshot_apt_dir/ubuntu.sources" <<EOF || return
Types: deb
URIs: mirror+file:$mirrorlist
Suites: $suites
Components: $components
Signed-By: $keyring
EOF
  chmod 0644 "$snapshot_apt_dir/ubuntu.sources" || return
  local -a apt_options=(
    -o "Dir::Etc::sourcelist=$snapshot_apt_dir/ubuntu.sources"
    -o Dir::Etc::sourceparts=-
    -o "Dir::State::lists=$snapshot_apt_dir/lists"
    -o "Dir::Cache::archives=$snapshot_apt_dir/archives"
    -o Dir::Cache::pkgcache= -o Dir::Cache::srcpkgcache=
    -o Acquire::Languages=none
    -o Acquire::IndexTargets::deb::DEP-11::DefaultEnabled=false
    -o Acquire::IndexTargets::deb::CNF::DefaultEnabled=false
    -o Acquire::http::Timeout=30 -o Acquire::https::Timeout=30
    -o Acquire::http::AllowRedirect=false -o Acquire::https::AllowRedirect=false
    -o DPkg::Lock::Timeout=60
  )
  snapshot_apt_get() { apt-get "${apt_options[@]}" "$@"; }

  # Only the signed timestamped origin exists while acquiring indexes.
  snapshot_apt_get -o Acquire::Retries=5 --error-on=any update || return
  # Keep the same source URI (and therefore the same authenticated indexes).
  # Discard the method's private cached mirrorlist before publishing the two
  # package origins. Neither the mirror nor a stale system cache selects versions.
  rm -rf -- "$snapshot_apt_dir/lists/auxfiles" || return
  printf '%s\tpriority:1 type:deb\n%s\tpriority:2 type:deb\n' "$mirror" "$snapshot" >>"$mirrorlist" || return
  apt_options+=(-o Acquire::Retries=0 -o Acquire::ForceHash=SHA256)
  "$@"
)
