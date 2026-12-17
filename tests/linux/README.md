# NetPilot integration tests on Linux

Run from the project root as your regular user. The tests need unprivileged user
and network namespaces, a working `/dev/net/tun`, iproute2, iputils-ping, util-linux, curl and
Python 3. Building the GTK 3 desktop app also requires the development headers
for GTK 3 and WebKitGTK 4.1. Use the Go version in `go.mod` and a current Node LTS.

```sh
(cd frontend && npm ci && npm run build && npx playwright install chromium)
go run scripts/bundle-net-merge.go linux "$(go env GOARCH)" "$(cat internal/netmerge/VERSION)"
go build -tags gtk3 -o ./dist/netpilot-test ./cmd/netpilot
tests/linux/startup.sh ./dist/netpilot-test
tests/linux/routing.sh ./dist/netpilot-test --ping
tests/linux/routing.sh ./dist/netpilot-test
tests/linux/routing.sh ./dist/netpilot-test --ui
```

The startup check uses Xvfb, xauth and xdotool. It opens the native desktop in
Dry-Run with a temporary home and checks that sign-in leaves a visible window
when the system tray cannot connect to the session bus.

Each routing run starts a fresh NetPilot daemon in Live mode with a temporary home.
Two virtual uplinks lead to an isolated HTTP and DNS server. The test namespace
has no path to the host network or public internet. The tests compare routes
before startup and after shutdown. Allow the script to exit so it can remove the
temporary profile.

The `--ping` run sends real ICMP echo requests before, during and after routing.
Unassigned addresses must stay silent. With Linux netem available, it delays
the two virtual paths by 65 and 32 ms to catch accidental local replies. It
also tests IPv6 when available. The simulated game sends UDP over the slower link
while the faster link stays primary. The server checks the source address and a
separate ping process measures the active path before and after a pause.

The default run exercises TUN and SOCKS5 forwarding, process and DNS rules,
fallback, quota enforcement and reset, connectivity probes, and the selected-link
benchmark. It does not require a browser.

The `--ui` run serves the built frontend to Chromium with the desktop origin
forwarded to the daemon. It exercises settings and routing through the UI and
checks the actual source IP seen by the test server. It also checks Mobile
profiles, Inspect, network tools, configuration previews and imports, Metrics CSV,
notifications, diagnostics, MCP over loopback and TLS, and Dry-Run controls.
With the optional engine bundled, it starts a separate upstream process, checks
the running version and both links, stops it and selects the NetPilot engine again.
The isolated gateway accepts the upstream engine's default TCP probes locally.
Omitting the bundling step on a clean checkout skips the separate-engine check.
Use a native desktop build separately to check platform dialogs, tray behaviour
and system notifications. The isolated tests cannot verify a physical phone or
a public release feed.
