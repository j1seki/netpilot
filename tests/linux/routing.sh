#!/usr/bin/env bash
# Real TUN, application and SOCKS5 tests without touching the host's routes,
# configuration or internet connection. Requires iproute2, util-linux, Python
# 3, curl, /dev/net/tun and unprivileged user namespaces on Linux.
set -euo pipefail
exe=$(realpath "${1:?usage: tests/linux/routing.sh ./dist/netpilot}")
test_file=$(realpath "$(dirname "$0")/routing.py")
test -x "$exe"
case ${2:-} in
  --ui)
    # Keep the installed Playwright browser available inside the temporary home.
    export PLAYWRIGHT_BROWSERS_PATH="${PLAYWRIGHT_BROWSERS_PATH:-${XDG_CACHE_HOME:-$HOME/.cache}/ms-playwright}"
    ;;
  ""|--ping) ;;
  *) echo "usage: $0 ./dist/netpilot [--ui|--ping]" >&2; exit 2 ;;
esac
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
export HOME="$work" XDG_CACHE_HOME="$work/cache" XDG_CONFIG_HOME="$work/config" XDG_DATA_HOME="$work/data" XDG_STATE_HOME="$work/state" XDG_RUNTIME_DIR="$work"
export NETPILOT_CONFIG_DIR="$work/config/netpilot"
unset APPIMAGE
unset HTTP_PROXY HTTPS_PROXY ALL_PROXY http_proxy https_proxy all_proxy DBUS_SESSION_BUS_ADDRESS
export ORIGINAL_NET_NS=$(readlink /proc/self/ns/net)
unshare --user --map-root-user --net --pid --fork --mount-proc bash -seu -- "$exe" "$test_file" "${2:-}" <<'LAB'
[[ $(readlink /proc/self/ns/net) != "$ORIGINAL_NET_NS" ]]
ip link set lo up
unshare --net -- sleep 180 &
router=$!
gateway() { nsenter -t "$router" -n -- "$@"; }
for ((i=0; i<200; i++)); do
  [[ $(readlink "/proc/$router/ns/net") != $(readlink /proc/self/ns/net) ]] && break
  sleep .01
done
[[ $(readlink "/proc/$router/ns/net") != $(readlink /proc/self/ns/net) ]]
gateway ip link set lo up
gateway ip addr add 198.51.100.8/32 dev lo
# The separate upstream engine uses fixed TCP probes. Terminate them on
# the isolated router, which has no physical or Internet-facing interface.
gateway ip addr add 1.1.1.1/32 dev lo
gateway ip addr add 8.8.8.8/32 dev lo
for i in 1 2; do
  ip link add "link$i" type veth peer name "gw$i"
  ip link set "gw$i" netns "$router"
  ip addr add "192.0.$i.2/24" dev "link$i"
  gateway ip addr add "192.0.$i.1/24" dev "gw$i"
  gateway ip link set "gw$i" up
  ip link set "link$i" up
  ip route add default via "192.0.$i.1" metric "$i"
done
if [[ $3 == --ping ]]; then
  # Simulate visibly different response times on the two isolated paths.
  export PATH="$PATH:/usr/sbin:/sbin" LC_ALL=C
  if gateway tc qdisc add dev gw1 root netem delay 65ms &&
      gateway tc qdisc add dev gw2 root netem delay 32ms; then
    export CHECK_DELAY=1
  else
    echo "No kernel netem support. Checking reachability without a delay threshold."
  fi
  if [[ -e /proc/net/if_inet6 ]] && gateway ip -6 addr add 2001:db8:abcd::8/128 dev lo nodad; then
    for i in 1 2; do
      ip -6 addr add "2001:db8:$i::2/64" dev "link$i" nodad
      gateway ip -6 addr add "2001:db8:$i::1/64" dev "gw$i" nodad
      ip -6 route add default via "2001:db8:$i::1" dev "link$i" metric "$i"
    done
    export CHECK_IPV6=1
  fi
fi
gateway python3 "$2" gateway &
python3 -u "$2" "$1" "$3"
LAB
