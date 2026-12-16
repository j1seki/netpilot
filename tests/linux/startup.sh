#!/usr/bin/env bash
# Start the actual desktop in an isolated X session with no usable session bus.
# The user must be able to reach NetPilot even when sign-in requested a tray.
set -euo pipefail
exe=$(realpath "${1:?usage: tests/linux/startup.sh ./dist/netpilot}")
test -x "$exe"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export HOME="$work" XDG_CACHE_HOME="$work/cache" XDG_CONFIG_HOME="$work/config"
export XDG_STATE_HOME="$work/state" XDG_DATA_HOME="$work/data" XDG_RUNTIME_DIR="$work"
export NETPILOT_CONFIG_DIR="$work/config/netpilot" DBUS_SESSION_BUS_ADDRESS="unix:path=$work/missing-bus"
export WEBKIT_DISABLE_DMABUF_RENDERER=1 LIBGL_ALWAYS_SOFTWARE=1 GDK_BACKEND=x11 NO_AT_BRIDGE=1
# GTK needs a UTF-8 locale for the punctuation in the window title.
export LC_ALL=C.UTF-8
unset APPIMAGE WAYLAND_DISPLAY
mkdir -p "$NETPILOT_CONFIG_DIR"
echo '{"channel":"stable","autoCheck":false}' > "$NETPILOT_CONFIG_DIR/update.json"
xvfb-run -a -s '-screen 0 1600x1000x24' bash -seu -- "$exe" <<'DESKTOP'
"$1" -mode dry-run -start-hidden >"$HOME/desktop.log" 2>&1 &
pid=$!
finish() {
  rc=$?
  if ((rc)); then tail -80 "$HOME/desktop.log"; fi
  kill "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || true
}
trap finish EXIT
visible() { xdotool search --onlyvisible --name '^NetPilot .*Multi-Network Manager$' >/dev/null; }
for ((i=0; i<150; i++)); do
  kill -0 "$pid"
  if visible; then break; fi
  sleep .2
done
visible
# The crash occurred on the first two-second tray refresh after the window opened.
sleep 5
kill -0 "$pid"
visible
echo 'PASS  Sign-in opens a visible window and stays alive without a session bus'
DESKTOP
