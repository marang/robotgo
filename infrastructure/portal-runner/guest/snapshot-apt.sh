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
  snapshot_apt_fetch_locator() (
    local url=$1 stage=$2 size=$3 hash=$4 seconds=$5
    local wire=$stage/wire/archive
    # The unprivileged client can write its scratch and a pipe, but never
    # holds a writable descriptor on the bytes promoted into APT. The timeout
    # owns the entire fetch process group; parent death also signals it when
    # the caller's foreground group is canceled.
    rm -f -- "$wire" "$wire.FAILED" || return
    ulimit -f "$(((size+1023)/1024))" || return
    setpriv --pdeathsig TERM -- timeout --kill-after=2s "${seconds}s" \
      setpriv --reuid=_apt --regid="$apt_gid" --clear-groups --no-new-privs --reset-env -- \
      /bin/bash -ec '
        wire=$1; shift
        /usr/lib/apt/apt-helper "$@" >&2
        [[ -f $wire && ! -L $wire ]]
        cat -- "$wire"
      ' fetch "$wire" "${apt_options[@]}" -o Dir::Etc::netrc=/dev/null -o Dir::Etc::netrcparts=- \
      -o Acquire::EnableSrvRecords=false -o Acquire::https::Proxy::launchpadlibrarian.net=DIRECT \
      download-file "$url" "$wire" "$hash" "Checksum-FileSize:$size" \
      | cat > "$stage/verified" || return
    [[ $(stat -c %s -- "$stage/verified") == "$size" ]] &&
      printf '%s  %s\n' "${hash#SHA256:}" "$stage/verified" | sha256sum --check --status
  )

  # A locator provides an address, never a package selection or a digest.
  # Noble's --print-uris plus ForceHash prints the signed record's SHA256,
  # size, pool URI and APT cache name for each still-missing selected item.
  snapshot_apt_recover_locators() (
    umask 077
    local LC_ALL=C map=${BASH_SOURCE[0]%/*}/snapshot-librarian.tsv scope row key id
    local archive_re='[a-z0-9][a-z0-9.+-]*_[0-9A-Za-z.+~-]+_(amd64|all)[.]deb'
    local -A locators=()
    [[ -f $map && ! -L $map ]] || return 1
    {
      IFS= read -r scope || return 1
      [[ $scope == "$snapshot" ]] || return 0
      while IFS= read -r row || [[ -n $row ]]; do
        key=${row%%$'\t'*}; id=${row#*$'\t'}
        if [[ ! $key =~ ^${archive_re}$ || ! $id =~ ^[1-9][0-9]{0,15}$ || ${locators[$key]+set} ]]; then
          echo 'invalid or duplicate snapshot package locator' >&2
          return 1
        fi
        locators[$key]=$id
      done
    } < "$map"
    local stage uri dest size hash extra name cache_name left apt_gid
    stage=$(mktemp -d "$archives/locator.XXXXXXXX") || return
    apt_gid=$(id -g _apt) || return
    chgrp "$apt_gid" "$stage" && chmod 0710 "$stage" || return
    install -d -o _apt -m 0700 "$stage/wire" || return
    snapshot_apt_get --print-uris "${install[@]}" >"$stage/plan" || return
    local deadline=$((SECONDS+90))
    while read -r uri dest size hash extra; do
      # Only accept a pool URI from this authenticated mirror-list source.
      [[ $uri == "'mirror+file:$mirrorlist/pool/"*"'" ]] || continue
      name=${uri##*/}; name=${name%\'}
      name=${name//%2[bB]/+}; name=${name//%7[eE]/\~}
      [[ $name =~ ^${archive_re}$ && ${locators[$name]+set} ]] || continue
      # APT quotes an epoch (which is absent in the Ubuntu pool basename).
      # Validate the selected destination but preserve it byte-for-byte.
      cache_name=${dest//%2[bB]/+}; cache_name=${cache_name//%7[eE]/\~}
      if [[ $cache_name =~ ^([^_]+)_[0-9]+(%3[aA]|:)(.+)$ ]]; then
        cache_name=${BASH_REMATCH[1]}_${BASH_REMATCH[3]}
      fi
      [[ $cache_name == "$name" && $size =~ ^[1-9][0-9]{0,8}$ && $hash =~ ^SHA256:[0-9a-f]{64}$ && -z $extra ]] || return 1
      [[ ! -e $archives/$dest && ! -L $archives/$dest ]] || return 1
      left=$((deadline-SECONDS))
      ((left > 0)) || break
      ((left <= 30)) || left=30
      if snapshot_apt_fetch_locator "https://launchpadlibrarian.net/${locators[$name]}/$name" "$stage" "$size" "$hash" "$left"; then
        # APT trusts an existing same-size cache entry without hashing again.
        chmod 0644 "$stage/verified" && mv -T -- "$stage/verified" "$archives/$dest" || return 1
      fi
      # A failed locator never publishes bytes; the canonical fetch can heal.
    done < "$stage/plan"
    return 0
  )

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
      snapshot_apt_recover_locators || return
      snapshot_apt_get -o Acquire::Retries=1 --download-only "${install[@]}" || return
    fi
    # dpkg/maintainer-script failure is terminal: never retry an installation.
    snapshot_apt_get --no-download "${install[@]}"
  )
  "$@"
)
