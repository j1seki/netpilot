<div align="center">

<img src="docs/icon.png" alt="NetPilot Logo" width="84" />

# NetPilot

**Multi-adapter network control for Windows, macOS, and Linux**

Use Wi-Fi, Ethernet, and phone tethering together, or keep a backup link ready when your primary connection drops.

[![Latest Release](https://img.shields.io/github/v/release/j1seki/netpilot?style=flat-square&color=10b981&label=Download)](https://github.com/j1seki/netpilot/releases/latest)
[![Platform](https://img.shields.io/badge/Platform-Windows%20%7C%20macOS%20%7C%20Linux-38bdf8?style=flat-square)](#%EF%B8%8F-downloads--installation)
[![License: MIT](https://img.shields.io/badge/License-MIT-zinc?style=flat-square)](LICENSE)

</div>

---

## NetPilot in action

![NetPilot desktop app: live dashboard, process icons, tethering, and TTL preview](docs/netpilot-demo.gif)

- **Simple** shows routing controls, live connection charts, and app rules. Switch to **Advanced** for the full workspace. NetPilot remembers your view and follows your system’s light or dark appearance.
- **Systems** shows adapter traffic, active processes, and app routing rules. **Metrics** lets you choose units for usage and transfer rates.
- **Speed** distributes connections across healthy adapters. **Backup** switches to a secondary link when the primary fails.
- **Mobile** groups Wi-Fi hotspot and USB tether settings with connection profiles, link tests, and **TTL & Hop Limit**. Load a profile to compare it with current settings, edit the draft, then apply or restore previous values.

Download and upload speeds, idle and loaded latency, and bufferbloat measure link performance. Neither those numbers nor desktop OS read-back verify how iOS, Android, or a carrier classifies tethered traffic. See [tethering validation](docs/tethering-validation.md) for the measured baseline and test steps.

### Application routing and process inspection

Create and edit policies from **Systems → Application Routing Policies** or **Rules**. A policy can match an application name, executable path, or destination, then select a detected network adapter, optional fallback, bandwidth limit, traffic quota, and custom DNS. Inspect a running process to see matching policies. The live TCP route check reports the adapter and source address used by its probe.

System-wide application policies use the built-in NetPilot engine and require elevated permissions. Approve the system prompt to start the helper if needed. The desktop sends it live settings and rules over a private local connection. Apps configured to use NetPilot's SOCKS5 proxy also follow its rules. The separate upstream engine uses its own routing configuration.

Reconnect an application after changing its policy. With a preferred adapter and no fallback, a rule blocks new connections if the chosen link goes down. Set a second adapter to allow failover. Custom DNS applies to DNS requests or hostnames visible to NetPilot. Operating-system resolvers, encrypted DNS, VPN routes, and application caches can affect DNS behavior.

Speed mode distributes connections across available links. Backup mode keeps new connections on the selected primary link and uses a backup when the primary is unavailable. An application's explicit adapter choice takes precedence for that application's new connections. The chosen adapter must have an address for the connection's IP family and pass the configured reachability checks. Each forwarding process shares a rule’s speed cap across matched connections, alongside any adapter cap. Open connections contribute to the rule’s quota, and reaching the quota blocks new matching connections.

### Mobile and connection profiles

The Mobile page shows saved settings next to a draft of desired values. Select the PC network adapter carrying the phone's hotspot connection, then edit its tunnel MTU, IPv6 behavior, scheduling, and reachability probes. USB tether adapters may be identified automatically. A phone connected over Wi-Fi is not always distinguishable from another access point, so select the PC's Wi-Fi adapter manually when needed. Choosing the hotspot adapter records and tests that link. It does not direct all NetPilot traffic through it.

Suggested profiles load settings into the draft. Review or customize them before selecting **Apply changes**. **Discard edits** cancels a draft, **Load defaults** fills one, and **Restore previous** restores the settings from before Mobile was applied. If another view changes a setting while you edit it, compare the columns before keeping your draft.

Save named profiles under **Connection profiles**. **Load Mobile values into draft** lets you edit the Mobile settings first. **Apply connection profile** also applies the saved Speed or Backup mode and adapter order. Engine selection, the SOCKS5 listener, and startup and window preferences stay as they are.

MTU, IPv6, scheduling, and probes affect the whole tunnel. Restart routing to pick up a new MTU. If a working link shows no internet, try a different reachability check. The NetPilot engine can check alternative TCP endpoints, the network's DNS servers, or your own DNS server. These checks leave application DNS settings unchanged.

In **Link speed & bufferbloat**, choose one eligible link or all of them. Review the maximum data use before starting, especially on metered connections. You can cancel a test in progress. Start the local SOCKS5 proxy to include a measurement of the combined pool.

### Diagnostics, notifications and backups

The **Diagnostics** page checks implemented app, routing, notification, mobile, and desktop features. Use **Skip disruptive tests** to omit tests that can change connectivity. A live hotspot check is optional and accepts the PC adapter to test. Without a selected adapter, NetPilot may still detect a USB tether or cellular link. Standard Wi-Fi hotspot connections generally require manual selection.

Use **Settings → Send test** to check in-app notifications and desktop banner submission. Desktop banners also depend on operating-system notification preferences.

**Settings → Export Configuration** saves routing rules, adapter quotas and labels, speed caps, window behavior and tunnel settings. Keep the JSON private because it can contain paths and addresses. Import validates the file and shows a preview. Confirming replaces matching entries including their usage counters. It preserves unrelated entries, the selected engine and startup preference.

For support, review the redacted bundle under **Diagnostics** before sharing it. **Export test results** saves a separate JSON report. **Metrics → Export CSV** uses your selected volume units.

---

## ⬇️ Downloads & Installation

Grab the latest prebuilt package for your operating system from the **[Releases Page](https://github.com/j1seki/netpilot/releases/latest)**. The Latest release is always the newest stable build; prereleases are listed under **[all releases](https://github.com/j1seki/netpilot/releases)**:

| Operating System | Package | Notes |
| :--- | :--- | :--- |
| **🪟 Windows (10 / 11)** | **`netpilot-<version>-installer.exe`** / **`netpilot-<version>-windows-amd64-portable.zip`** | For the portable package, extract the ZIP and open `netpilot.exe`. |
| **🍎 macOS 13+ (Universal)** | **`netpilot-<version>-macos-universal.dmg`** | Universal binary for Apple Silicon and Intel Macs. |
| **🐧 Linux x86-64** | **`netpilot-<version>-linux-amd64.AppImage`** | Portable single-file AppImage for desktop Linux. |
| **🐧 Linux ARM64** | **`netpilot-<version>-linux-arm64.AppImage`** | Native aarch64 AppImage for Linux ARM64 desktops and VMs. |

### Windows

Use the [x64 installer](https://github.com/j1seki/netpilot/releases/download/v0.4.5/netpilot-0.4.5-installer.exe) to upgrade an installed copy of NetPilot to v0.4.5. Earlier builds could select a ZIP for a setup installation. Stop Net-Merge and SOCKS5 and quit NetPilot from the tray before running the installer. Your configuration stays in your user profile.

For a portable installation, [download the x64 ZIP](https://github.com/j1seki/netpilot/releases/download/v0.4.5/netpilot-0.4.5-windows-amd64-portable.zip), extract all the files together, and open `netpilot.exe`. Keep `wintun.dll` next to the executable.

### Running the Linux AppImage

To open NetPilot in Dry-Run mode, use the commands for your architecture and the version in your downloaded filename.

```bash
# x86-64
chmod +x netpilot-0.4.5-linux-amd64.AppImage
./netpilot-0.4.5-linux-amd64.AppImage -mode dry-run

# ARM64 (aarch64)
chmod +x netpilot-0.4.5-linux-arm64.AppImage
./netpilot-0.4.5-linux-arm64.AppImage -mode dry-run
```

> **Linux WebKitGTK Note:** Most desktop Linux distributions include WebKit2GTK preinstalled. On minimal installations, install the WebKit2GTK 4.1 runtime if needed:
> - **Ubuntu / Debian / Mint:** `sudo apt update && sudo apt install -y libwebkit2gtk-4.1-0`
> - **Fedora / RHEL:** `sudo dnf install webkit2gtk4.1`
> - **Arch Linux:** `sudo pacman -S webkit2gtk-4.1`

### Choosing a net-merge engine

Stop Net-Merge and its SOCKS5 proxy. Open **Settings → Net-Merge Engine**, choose a source, and select **Use this engine** or **Download & use**. The next start uses the selected engine. Check the running version in Net-Merge.

| Source | What it runs |
| --- | --- |
| NetPilot engine | Integrated net-merge with Speed, Backup, per-app rules, custom reachability checks and SOCKS5. This is the default. |
| Bundled net-merge | Separate Speed engine built from the verified upstream tag with NetPilot's Go toolchain and dependency updates. Release builds resolve the latest stable upstream tag once for all platforms. |
| Official download | A newer or older upstream Speed binary verified against release checksums. Older binaries may lack later fixes. |
| External executable | A compatible local net-merge executable you trust. |

### Game ping

Use **NetPilot engine (Backup + Speed)** for game latency. The integrated tunnel forwards IPv4 and IPv6 echo requests to the remote host. When a game is already exchanging UDP traffic with the same address, NetPilot prefers that link unless a destination rule specifies another. A server that filters ping can time out. Some games use their own latency measurements.

An upstream engine can answer ping locally and show 0 ms. To switch, stop Net-Merge and SOCKS5, select the NetPilot engine under **Settings → Net-Merge Engine**, choose **Use this engine**, and start Net-Merge again. Open **Tools → Ping** to check a host that responds to ICMP.

### Verifying an application rule

Save the rule in **Application Routing** or **Rules**, then open **Active Processes → Inspect → Routing rules**. The live test reports the adapter and source IP of a TCP connection opened by NetPilot using the matching rule. **Forwarded activity** shows observed rule matches as the inspected app opens fresh connections through the NetPilot tunnel or proxy.

On macOS, install NetPilot in Applications. If macOS blocks a copy you downloaded from the official release page, use **Privacy & Security → Open Anyway**, or the DMG's **Open NetPilot.command** helper to verify the bundle and remove quarantine from that copy after confirming.

### Automatic updates

NetPilot checks GitHub for a newer build on startup and every six hours, and can download, verify and
install it without leaving the app. Open **Settings → Automatic Updates** and pick a channel:

| Channel | Receives | GitHub meaning |
| :--- | :--- | :--- |
| **Stable** | Finished releases without a prerelease suffix | Normal releases and the Latest badge |
| **Beta** | Prereleases and finished stable releases | GitHub prereleases plus normal releases |

Versions are compared as full semver, so `vX.Y.Z-beta.10` is newer than `vX.Y.Z-beta.9` and a stable
`vX.Y.Z` supersedes its own betas. New installations follow the channel of the build they came from,
and the choice is remembered in the per-user configuration directory (`%AppData%\netpilot` on
Windows, `~/Library/Application Support/netpilot` on macOS, `~/.config/netpilot` on Linux).

Every release publishes a `checksums.txt`; the updater verifies the downloaded package's SHA-256 (or
GitHub's asset digest when an older release has no checksum file) before installing. One-click
install is supported by the Windows installer and portable ZIP, the macOS `.app` bundle when it lives
in a writable location such as `/Applications`, and the Linux AppImage. Other setups get a link to the
release page instead. Beta builds are always GitHub prereleases, so the **Latest** release and the
badge on the Releases page stay on the newest stable version.

---

## 🛠️ Building from Source

NetPilot uses **Go** for the backend/engine and **React + Vite + `typescript-go` (`tsgo`)** for the frontend.
Use the Go version in `go.mod` and Node.js 22 or later. The Linux release build needs the GTK 3 and
WebKitGTK 4.1 development packages (`libgtk-3-dev` and `libwebkit2gtk-4.1-dev` on Debian and Ubuntu).

```bash
git clone https://github.com/j1seki/netpilot.git
cd netpilot

# Build the offline frontend and bundle the latest upstream engine.
(cd frontend && npm ci && npm run build)
go run scripts/bundle-net-merge.go

# Build and launch the Linux desktop app.
go build -tags gtk3 -trimpath -o dist/netpilot ./cmd/netpilot
./dist/netpilot -mode dry-run

go test -tags gtk3 ./...
```

Choose Live Mode in Settings to start forwarding or change host network settings.
The built-in `version`, `list`, and `run` commands also work from a terminal. The desktop
uses a private control interface. Starting with `-headless` opens the loopback API on port 4545.

Run `./dist/netpilot -mode dry-run -safe-tests -test-report report.json` to export the
non-disruptive checks. Some checks need a desktop or multiple connected links. For full
Linux forwarding tests in isolated network namespaces, see [the test guide](tests/linux/README.md).

On macOS and Windows, omit `-tags gtk3`. On Windows, run `./scripts/build-windows.ps1`
in PowerShell to build the portable x64 ZIP with Wintun. With Inno Setup 6 installed,
the same script also builds the installer. On Linux, run
`scripts/package-appimage.sh dist/netpilot dist/NetPilot.AppImage 0.4.5` to package
a native build. It uses GitHub CLI and curl to fetch and verify the packaging tools.

---

## 📄 License

Licensed under the [MIT License](LICENSE). See [THIRD-PARTY-NOTICES.md](THIRD-PARTY-NOTICES.md) for third-party attributions including [net-merge](https://github.com/net-merge/net-merge) and Wintun.
