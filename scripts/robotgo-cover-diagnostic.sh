#!/usr/bin/env bash
set -euo pipefail
umask 077

[[ ${GITHUB_ACTIONS:-} == true && ${RUNNER_ENVIRONMENT:-} == github-hosted ]]
[[ ${GITHUB_REPOSITORY:-} == marang/robotgo && ${ROBOTGO_COVER_DIAGNOSTIC:-} == 1 ]]
[[ ${ROBOTGO_COVER_CGO:-} =~ ^[01]$ && ${1:-} =~ ^[1-9][0-9]*$ ]]
[[ ${2:-} =~ ^[0-9]+,[0-9]+,224,160$ ]]

openssl_bin="$(brew --prefix openssl@3)/bin/openssl"
test -x "$openssl_bin"
destination="$RUNNER_TEMP/robotgo-cover"
mkdir -m 700 -p "$destination"
work=$(mktemp -d "$RUNNER_TEMP/robotgo-cover-private.XXXXXXXX")
trap 'rm -rf -- "$work"' EXIT
trap 'exit 1' HUP INT TERM

for view in window region; do
  if [[ $view == window ]]; then
    arguments=("-l$1" -o)
  else
    arguments=("-R$2")
  fi
  screenshot="$work/$view.png"
  if /usr/bin/perl -e 'alarm shift; exec @ARGV' 4 /usr/sbin/screencapture -x -t png "${arguments[@]}" "$screenshot" && [[ -s $screenshot ]]; then
    encrypted="$work/$view.cms"
    "$openssl_bin" cms -encrypt -binary -outform DER -aes-256-gcm \
      -recip testdata/robotgo-cover-diagnostic-recipient.pem -keyopt rsa_padding_mode:oaep \
      -in "$screenshot" -out "$encrypted"
    rm -- "$screenshot"
    mv -- "$encrypted" "$destination/cgo-${ROBOTGO_COVER_CGO}-$view.cms"
    printf 'Encrypted runner diagnostic prepared for %s view\n' "$view"
  else
    printf 'Runner declined diagnostic capture for %s view\n' "$view"
  fi
done
