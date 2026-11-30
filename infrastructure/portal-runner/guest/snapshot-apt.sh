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

  snapshot_apt_package_origins() {
    # Keep the source URI and authenticated lists; discard only the mirror
    # method's cached copy of the previous byte-origin list.
    rm -rf -- "$snapshot_apt_dir/lists/auxfiles" || return
    printf '%s\tpriority:1 type:index\n' "$snapshot" >"$mirrorlist" || return
    if [[ $1 == with-mirror ]]; then
      printf '%s\tpriority:1 type:deb\n' "$mirror" >>"$mirrorlist" || return
    fi
    printf '%s\tpriority:2 type:deb\n' "$snapshot" >>"$mirrorlist"
  }

  apt_options+=(-o Acquire::Retries=0 -o Acquire::ForceHash=SHA256)
  snapshot_apt_install() (
    local archives target
    archives=$(mktemp -d "$snapshot_apt_dir/archives.XXXXXXXX") || return
    chmod 0755 "$archives" || return
    apt_options+=(-o "Dir::Cache::archives=$archives")
    local -a install=(install -y --no-install-recommends)
    for target in "$@"; do
      if [[ $target == /* ]]; then
        # Noble does not cache local files in --download-only mode; its
        # --no-download install needs the verified .deb at its Debian basename.
        # Only the caller's already SHA256-checked, transaction-owned artifact
        # is eligible. A hard link adds no second kernel payload.
        [[ ${target%/*} == "$snapshot_apt_dir" && $target == *.deb && -f $target && ! -L $target ]] || return 1
        ln -- "$target" "$archives/${target##*/}" || return
      fi
      install+=("$target")
    done
    snapshot_apt_package_origins with-mirror || return
    if ! snapshot_apt_get --download-only "${install[@]}"; then
      # Noble's mirror method can report the first mirror's 404 even when the
      # snapshot returned 503. Retry only missing bytes from the snapshot.
      # Only this acquisition's APT-verified archives can be reused.
      snapshot_apt_package_origins snapshot-only || return
      snapshot_apt_get -o Acquire::Retries=1 --download-only "${install[@]}" || return
    fi
    # dpkg/maintainer-script failure is terminal: never retry an installation.
    snapshot_apt_get --no-download "${install[@]}"
  )
  "$@"
)
