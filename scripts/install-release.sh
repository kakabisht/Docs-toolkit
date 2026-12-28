#!/usr/bin/env bash
# Installs a released docsbot binary for the GitHub Action (action.yml).
#   install-release.sh VERSION FOLDER
# VERSION is "latest" or a release such as v0.6.3. The archive must match the
# release's checksums.txt, or the script fails.
# Exit codes: 0 installed; 3 VERSION isn't a release with a binary for this
# machine, so build it from source; anything else is a failure to report.
set -euo pipefail

version=$1
dir=$2
repo=${DOCSBOT_RELEASES:-https://github.com/kakabisht/Docs-toolkit/releases}
get=(curl --fail --silent --show-error --location --retry 3)

if [[ $version == latest ]]; then
  # /latest redirects to /tag/vX.Y.Z; no API call, so no rate limit
  url=$("${get[@]}" --output /dev/null --write-out '%{url_effective}' "$repo/latest")
  version=${url##*/}
fi
if [[ ! $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "docsbot $version isn't a release version: building it from source"
  exit 3
fi

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  MINGW* | MSYS* | CYGWIN*) os=windows ;;
  *) os= ;;
esac
case ${DOCSBOT_ARCH:-$(uname -m)} in
  x86_64 | amd64 | X64) arch=amd64 ;;
  arm64 | aarch64 | ARM64) arch=arm64 ;;
  *) arch= ;;
esac
if [[ -z $os || -z $arch ]]; then
  echo "docsbot has no release binary for $(uname -s) $(uname -m): building it from source"
  exit 3
fi

ext=tar.gz bin=docsbot
if [[ $os == windows ]]; then ext=zip bin=docsbot.exe; fi
archive=docsbot_${version#v}_${os}_${arch}.$ext

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
status=$(curl --silent --show-error --location --retry 3 --output "$tmp/checksums.txt" --write-out '%{http_code}' "$repo/download/$version/checksums.txt")
if [[ $status == 404 ]]; then
  echo "docsbot $version has no release files: building it from source"
  exit 3
elif [[ $status != 200 ]]; then
  echo "downloading checksums.txt for docsbot $version failed: HTTP $status" >&2
  exit 1
fi
"${get[@]}" --output "$tmp/$archive" "$repo/download/$version/$archive"

want=$(awk -v name="$archive" '$2 == name { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null; then
  got=$(sha256sum <"$tmp/$archive")
else
  got=$(shasum -a 256 <"$tmp/$archive")
fi
got=${got%% *}
if [[ -z $want || $want != "$got" ]]; then
  echo "$archive doesn't match checksums.txt (want ${want:-an entry for it}, got $got): not installed" >&2
  exit 1
fi

mkdir -p "$dir"
if [[ $ext == zip ]]; then
  # Git Bash on GitHub's runners has no unzip; the tar in Windows reads zip files
  "$(cygpath -u "$SYSTEMROOT")/System32/tar.exe" -xf "$(cygpath -w "$tmp/$archive")" -C "$(cygpath -w "$dir")" "$bin"
else
  tar -xzf "$tmp/$archive" -C "$dir" "$bin"
fi
echo "installed docsbot $version ($os $arch), checksum verified"
