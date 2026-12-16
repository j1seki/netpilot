#!/usr/bin/env bash
# Package a native Linux desktop build. APPIMAGETOOL and APPIMAGE_RUNTIME
# may point to local, verified copies for an offline build.
set -euo pipefail
exe=${1:?usage: scripts/package-appimage.sh BINARY OUTPUT VERSION}
output=${2:?output AppImage path required}
version=${3:?NetPilot version required}
version=${version#v}
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.-]+)?$ ]]; then
  echo "Invalid NetPilot version: $version" >&2
  exit 2
fi
case $(uname -m) in
  x86_64) export ARCH=x86_64 ;;
  arm64|aarch64) export ARCH=aarch64 ;;
  *) echo "Build on a native x86_64 or aarch64 Linux host." >&2; exit 2 ;;
esac
test -x "$exe"
if [[ $exe -ef $output ]]; then
  echo "The output must be separate from the input executable." >&2
  exit 2
fi
root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
appdir="$work/NetPilot.AppDir"
install -Dm755 "$exe" "$appdir/usr/bin/netpilot"
install -m755 "$root/packaging/appimage/AppRun" "$appdir/AppRun"
cp "$root/packaging/appimage/netpilot.desktop" "$appdir/netpilot.desktop"
printf 'X-AppImage-Version=%s\n' "$version" >>"$appdir/netpilot.desktop"
install -Dm644 "$appdir/netpilot.desktop" "$appdir/usr/share/applications/netpilot.desktop"
for size in 16 32 48 64 128 256 512; do
  icon="icons/hicolor/${size}x${size}/apps/netpilot.png"
  install -Dm644 "$root/packaging/$icon" "$appdir/usr/share/$icon"
done
cp "$appdir/usr/share/icons/hicolor/512x512/apps/netpilot.png" "$appdir/netpilot.png"
ln -s netpilot.png "$appdir/.DirIcon"
mkdir -p "$appdir/usr/share/doc/netpilot"
cp "$root/LICENSE" "$root/THIRD-PARTY-NOTICES.md" "$appdir/usr/share/doc/netpilot/"

# Verify the asset digest before executing the builder or embedding its runtime.
fetch_asset() {
  local repo=$1 asset=$2 destination=$3 digest
  digest=$(gh api "repos/AppImage/$repo/releases/tags/continuous" \
    --jq ".assets[] | select(.name == \"$asset\") | .digest")
  [[ $digest =~ ^sha256:[0-9a-f]{64}$ ]] || { echo "Missing digest for $asset" >&2; exit 1; }
  curl --retry 3 -fsSL "https://github.com/AppImage/$repo/releases/download/continuous/$asset" -o "$destination"
  printf '%s  %s\n' "${digest#sha256:}" "$destination" | sha256sum -c -
}
if [[ -z ${APPIMAGETOOL:-} ]]; then
  APPIMAGETOOL="$work/appimagetool"
  fetch_asset appimagetool "appimagetool-$ARCH.AppImage" "$APPIMAGETOOL"
  chmod +x "$APPIMAGETOOL"
fi
if [[ -z ${APPIMAGE_RUNTIME:-} ]]; then
  APPIMAGE_RUNTIME="$work/runtime"
  fetch_asset type2-runtime "runtime-$ARCH" "$APPIMAGE_RUNTIME"
fi
# Keep the repository token out of the packaging subprocess.
unset GH_TOKEN GITHUB_TOKEN
"$APPIMAGETOOL" --appimage-extract-and-run --no-appstream --runtime-file "$APPIMAGE_RUNTIME" \
  "$appdir" "$work/netpilot.AppImage"
# Verify the packaged payload, including its launcher, without requiring FUSE.
chmod +x "$work/netpilot.AppImage"
engine=$("$work/netpilot.AppImage" --appimage-extract-and-run version)
bash "$root/scripts/check-engine-version.sh" "$(tr -d '[:space:]' <"$root/internal/netmerge/VERSION")" "$engine"
install -Dm755 "$work/netpilot.AppImage" "$output"
