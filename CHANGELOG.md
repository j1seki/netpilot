# Changelog

What changed in each release. Each version's section becomes its GitHub release notes, so add the
entry here before pushing a version tag.

## [Unreleased]

## [0.4.5] - 2026-12-17

**Upgrading on Windows?** If you installed a previous version with Setup, quit NetPilot from the tray and run the new installer directly. Earlier versions could download a ZIP for an installed copy. Portable users can extract all seven files together and run `netpilot.exe`.

**For games**, use **Settings → Net-Merge Engine → NetPilot engine (Backup + Speed)**. Stop Net-Merge and SOCKS5 before switching, choose **Use this engine**, and restart Net-Merge. Separate upstream engines can still report 0 ms.

- Fixed locally generated ping replies in the integrated tunnel. IPv4 and IPv6 pings now wait for a response from the destination. Recent UDP traffic to the same server helps select the right adapter.
- Future Windows updates select the package for the running installation. Portable updates restore the previous files if replacement fails. Automatic installs require a verified SHA-256 checksum.
- Fixed process icon rendering on macOS. The universal build requires macOS 13 or later.
- On Windows, fast network requests now use the high-resolution performance counter. Short replies no longer disappear from speed test latency grades.
- If the Linux session bus is unavailable at sign-in, the desktop stays visible and usable.
- Updated the integrated engine to net-merge v0.4.6. Release builds include a separate Speed engine built from verified upstream sources. Switch versions in Settings and check the running version in Net-Merge.
- Change Speed, Backup and adapter order for new connections while the NetPilot engine runs. The desktop shows which link is active and when a restart is needed.
- Edit routing policies in either view. Inspect shows actual forwarded traffic, matching rules and visible DNS activity. Reset one rule’s usage without losing other counters or manual speed caps.
- Compare Mobile drafts with current settings, save named profiles, and restore previous values. Test a selected link with a visible data allowance or use alternate reachability checks on networks that block the defaults.
- Simple and Advanced now load fonts offline and share live telemetry. Adapter and process tables distinguish idle traffic from unavailable measurements.
- Preview configuration imports before saving. Export Metrics CSV, diagnostic results or a redacted support bundle from the desktop.
- Improved Windows portable packaging, Linux AppImages and engine update checks. Linux integration tests now exercise both engines on two isolated links.

## [0.4.5-beta.3] - 2026-11-25

- Simple and Advanced share the same styling and routing controls in both system themes.
- Simple has a live download and upload line chart, compact rate tiles, and progress feedback when Net-Merge starts or stops. Panel and chart animations follow the system’s reduced-motion setting.
- Speed tests start the upload phase on a fresh connection and flag missing upload measurements.

## [0.4.5-beta.2] - 2026-11-24

- Simple view brings routing controls, animated traffic charts, and application rules together. Add a rule from a running app or enter its name or executable path.
- Advanced view opens the full workspace. NetPilot remembers your view preference.
- Both views follow the system’s light or dark appearance and respect reduced motion.

## [0.4.5-beta.1] - 2026-11-24

- Linux’s elevated NetPilot helper enforces the desktop’s rules and reports live routing evidence in Inspect. If the desktop disappears, the helper restores system routing.
- Each forwarding process shares one upload budget and one download budget per rule. Usage from open flows counts toward the rule’s quota, which blocks new connections once reached.
- Adapter reconnects refresh the source address, interface identity, and health samples together. Results from a previous connection cannot mark the replacement adapter down.
- Strict routing previews show when a rule blocks connections. New rules created from a process use its executable path when available. A macOS rule can match helper processes inside a selected `.app` bundle.

## [0.4.4] - 2026-11-20

### Application routing and Metrics

- Edit app policies from Application Routing or Rules. Active Processes shows process names, and rule editors wrap executable paths and offer a copy button.
- Choose from adapters detected on the host. Inspect shows the matching saved rule, offers a live TCP routing probe, and displays observed traffic when the NetPilot engine attributes a new flow to the process.
- The in-app NetPilot engine applies adapter preferences, custom DNS, and quotas to eligible flows. A strict adapter pin takes precedence over Speed or Backup mode. New flows pick up a live mode switch in the in-app engine. A separate engine shows when it needs a restart.
- Choose traffic volume and transfer-rate units independently. Merged throughput uses the engine's forwarding counters. Adapter quota edits and resets preserve the manual speed cap.

### Mobile, notifications, and diagnostics

- Mobile shows current and desired settings side by side, selects a connected hotspot adapter, and suggests adapters with supported Windows tethering signatures. Profiles fill the editable draft. Apply, undo, and restore defaults are explicit actions.
- Settings controls in-app and desktop notifications and links to system preferences. The Windows portable build can fall back to a notification-area balloon.
- Test & Debug marks connectivity-changing tests, offers a separate skip toggle, and accepts an optional hotspot adapter for checks that need a specific link.
- NetPilot refuses to install tunnel routes without an eligible uplink and protects a separate active engine from route cleanup.
- During failover, the displayed active link reflects the scheduler cooldown before the primary comes back into use.
- On Linux, NetPilot preserves competing capture routes and refreshes process attribution for newly opened sockets so app rules apply as soon as a process connects.
- The desktop follows the configured adapter rescan interval. The legacy command-line tray retains its automatic pause option. The desktop tunnel continues to apply routing policies when one link remains.

### Known limitations

- System-wide app rules require the in-app NetPilot engine. SOCKS5 policy enforcement requires apps to use the in-app proxy. Custom DNS requires a hostname visible to NetPilot.
- A phone connected over Wi-Fi may look like any other access point. Select the Wi-Fi adapter manually when the phone cannot be identified.
- VPNs, app-managed DNS, and destination-specific routes can affect which traffic reaches NetPilot. Restart the affected app's connections after editing its rule to observe the new policy.

## [0.4.3] - 2026-11-20

### Active Processes and diagnostics

- Expand process groups in a continuous list with sticky sort controls. The Network column shows zero for measured idle traffic and a dash when measurement is unavailable.
- Show process traffic without starting Net-Merge where OS counters are available. Windows uses ETW for this measurement.
- Inspect open sockets, recent activity forwarded by the integrated engine, and DNS endpoints visible to NetPilot.
- Run the automated suite from Test & Debug and export the report as JSON. Checks that can affect connectivity are marked.
- Start and stop a token protected diagnostics MCP endpoint on a local, Tailscale, or LAN address. Open the desktop web inspector with F12.

### Desktop reliability

- Dry-Run now enforces inspection mode for tunnel, proxy, and host network changes. TTL previews remain available.
- The Net-Merge panel preserves edits during polling and reports failed proxy, speed-cap, and cleanup actions.
- Closing NetPilot stops the forwarding it started. Stopping the desktop SOCKS5 proxy closes active connections, and the listener accepts IPv4 loopback addresses.
- Linux desktop autostart opens NetPilot in standby and uses the original AppImage path.
- The dashboard aligns latency and adapter-role headings, shows the active failover adapter, and keeps process names readable at the default window size.
- VM adapter fallback requires a default route and filters out recognized VPNs. The elevated NetPilot runner uses the configured scheduling, probe targets, and adapter weights.
- Reinstalling an official engine can repair a damaged download. An update check in progress preserves the selected release channel.

### Known limitations

- NetPilot saves and displays per-app DNS settings. Resolver selection stays with the app or operating system.
- The automated Backup Mode check verifies failover and recovery through a simulated link failure in an isolated engine. Physical adapter disconnects with the live tunnel remain unverified.
- Applying the Hotspot Saver connection profile switches Net-Merge to Speed mode, including when Backup Mode is selected.

## [0.4.2] - 2026-11-19

- Fixed release builds: authenticate upstream net-merge downloads and accept integrated engine versions with or without a leading `v`.
- Includes all changes from the unpublished v0.4.1 build below.

## [0.4.1] - 2026-11-19 (unpublished)

- Active Processes shows native app icons and sortable Network, CPU, RAM, Process, and PID columns. Click a column again to reverse the order.
- Dashboard layout adapts to narrower windows. Adapter groups can collapse, and adapters can be hidden without affecting routing.
- The integrated engine reports attributed TCP and UDP traffic by process. This is not a system-wide counter.
- Release builds include the latest verified official net-merge, with optional upgrades and downgrades in Settings.
- macOS saves routing preferences in the user configuration folder. The DMG includes an optional first-launch helper.
- Automatic Updates is available in Settings only.

## [0.4.0] - 2026-11-18

This is the first stable release and releases the stable update channel.

### Added

- **v0.4.0 API improvements.** Actions now reject unsupported methods, malformed JSON, and null
  settings; file deletions report errors; and the documented dry-run startup mode now works.
- **Stable release and changelog migration.** Release tooling now creates version-named GitHub
  assets and validates a changelog section for every version.

### Fixed

- The desktop app no longer launches in live mode when started with `netpilot -mode dry-run`;
  unsupported startup modes now stop startup with an error.

## [0.4.0-beta.1] - 2026-11-16

Prerelease of the connectivity and reliability work. This is the first NetPilot build to ship the
vendored **net-merge v0.3.7** engine; earlier published releases still embedded v0.3.6.

### Added
- **Mobile & Connectivity page.** Detects tether/cellular adapters, applies Hotspot Bypass /
  IPv4-only / Metered Saver TTL+MTU profiles, optionally auto-applies them when a tether appears,
  and exposes per-adapter and merged-pool speedtests with bufferbloat grades.
- **Connection profiles.** Save the current routing mode, scheduling, MTU, IPv6 and adapter weights
  as a named profile, plus built-in Max Download, Low Latency, Backup Failover and Hotspot Saver
  presets.
- **Latency-aware scheduling and custom probe targets.** The scheduler can prefer the lowest
  RTT/jitter adapter instead of least-busy flows, and the IPv4/IPv6 reachability probe hosts are
  configurable for carriers that block the defaults.
- **Quota guard.** Per-adapter quotas are fed from the OS's cumulative byte counters and exceedances
  throttle the adapter; per-app rule quotas are fed from real flow bytes and block new flows.
- **Live telemetry stream.** `/api/events` pushes adapters, net-merge status and hotspot state once
  per second over Server-Sent Events, with polling retained as a fallback.
- **Desktop notifications and update check.** Native notifications for connection start/stop,
  adapter switches, link flapping and quota events, plus a GitHub release check in the UI.
- **Tools page.** Ping (ICMP), DNS lookup (A/AAAA/CNAME/MX/NS/TXT/PTR), TCP port checks and
  Wake-on-LAN, with per-run latency and packet-loss summaries. Hosts are validated before reaching
  the platform `ping` binary.
- **Adapter friendly names.** Give any adapter a recognizable label from Tools; the system name is
  still used for routing rules and the net-merge engine, and labels are shown on the Dashboard.
- **Usage maintenance.** Reset adapter data-used counters or clear daily/monthly history from the
  Metrics page without touching routing configuration.
- **Configuration backup & restore.** Export rules, adapter caps, friendly names and net-merge
  settings as one portable JSON file from Settings; imports are validated before anything is written.

### Fixed
- **Release builds can no longer ship a stale net-merge engine.** A release job now verifies that `internal/netmerge/VERSION` is set and that every built binary reports the matching engine at runtime (`net-merge 0.3.7`), so a version-label-only sync like the one that produced the v0.3.11 release (which still embedded v0.3.6) fails the build.
- **Windows console flashes regression fixed.** All child processes added by the connectivity work (per-app process lookup via `netstat`/`tasklist`, toast notifications via PowerShell, and startup latency `ping` probes) now go through `execx.PrepareCommand` so they run with `CREATE_NO_WINDOW`, matching the silent-execution fix from v0.3.9.
- Monthly usage CSV export now quotes interface and application names that contain commas, quotes or
  newlines instead of producing malformed columns.
- Dashboard/Metrics throughput labels now say Mbps/Kbps; the values were already megabits per second
  but were labelled MB/s and KB/s (an 8x unit error).
- Daily, monthly and rule queries now propagate row iteration errors instead of silently returning
  partial results.
- DNS lookups accept bracketed IPv6 literals, and adapter labels can be cleared by saving an empty
  value.

## [Unreleased]

### Added
- **In-app automatic updates with stable and beta channels.** Settings now offers a Stable channel
  (production releases only) and a Beta channel (prereleases plus stable), an automatic check every
  six hours with one notification per new release, and one-click download and install. Downloads are
  verified against the release's `checksums.txt` (or GitHub's asset digest) before the Windows
  installer/portable build, macOS app bundle or Linux AppImage is replaced and NetPilot restarts.
- **Mobile & Connectivity page.** Detects tether/cellular adapters, applies Hotspot Bypass /
  IPv4-only / Metered Saver TTL+MTU profiles, optionally auto-applies them when a tether appears,
  and exposes per-adapter and merged-pool speedtests with bufferbloat grades.
- **Connection profiles.** Save the current routing mode, scheduling, MTU, IPv6 and adapter weights
  as a named profile, plus built-in Max Download, Low Latency, Backup Failover and Hotspot Saver
  presets.
- **Latency-aware scheduling and custom probe targets.** The scheduler can prefer the lowest
  RTT/jitter adapter instead of least-busy flows, and the IPv4/IPv6 reachability probe hosts are
  configurable for carriers that block the defaults.
- **Quota guard.** Per-adapter quotas are fed from the OS's cumulative byte counters and exceedances
  throttle the adapter; per-app rule quotas are fed from real flow bytes and block new flows.
- **Live telemetry stream.** `/api/events` pushes adapters, net-merge status and hotspot state once
  per second over Server-Sent Events, with polling retained as a fallback.
- **Desktop notifications and update check.** Native notifications for connection start/stop,
  adapter switches, link flapping and quota events, plus a GitHub release check in the UI.
- **Tools page.** Ping (ICMP), DNS lookup (A/AAAA/CNAME/MX/NS/TXT/PTR), TCP port checks and
  Wake-on-LAN, with per-run latency and packet-loss summaries. Hosts are validated before reaching
  the platform `ping` binary.
- **Adapter friendly names.** Give any adapter a recognizable label from Tools; the system name is
  still used for routing rules and the net-merge engine, and labels are shown on the Dashboard.
- **Usage maintenance.** Reset adapter data-used counters or clear daily/monthly history from the
  Metrics page without touching routing configuration.
- **Configuration backup & restore.** Export rules, adapter caps, friendly names and net-merge
  settings as one portable JSON file from Settings; imports are validated before anything is written.

### Fixed
- **Release builds can no longer ship a stale net-merge engine.** A release job now verifies that `internal/netmerge/VERSION` is set and that every built binary reports the matching engine at runtime (`net-merge 0.3.7`), so a version-label-only sync like the one that produced the v0.3.11 release (which still embedded v0.3.6) fails the build.
- **Windows console flashes regression fixed.** All child processes added by the connectivity work (per-app process lookup via `netstat`/`tasklist`, toast notifications via PowerShell, and startup latency `ping` probes) now go through `execx.PrepareCommand` so they run with `CREATE_NO_WINDOW`, matching the silent-execution fix from v0.3.9.
- Monthly usage CSV export now quotes interface and application names that contain commas, quotes or
  newlines instead of producing malformed columns.
- Dashboard/Metrics throughput labels now say Mbps/Kbps; the values were already megabits per second
  but were labelled MB/s and KB/s (an 8x unit error).
- Daily, monthly and rule queries now propagate row iteration errors instead of silently returning
  partial results.
- DNS lookups accept bracketed IPv6 literals, and adapter labels can be cleared by saving an empty
  value.
- **GitHub release channels are enforced by the workflow.** Stable `vX.Y.Z` tags publish as normal
  releases eligible for the Latest badge; tags with a semver prerelease suffix publish as GitHub
  prereleases with `make_latest=false`, so a beta can never hide the stable release. Every release
  now also publishes `checksums.txt` for the updater, and the Windows build log reports the
  net-merge version it actually embedded instead of an undefined variable.

## [0.3.11] - 2026-11-06

### Fixed
- **Linux AppImage now starts Net-Merge with administrator permission.** The old activation path handed
  Polkit the temporary FUSE-mounted executable inside the AppImage. Root cannot reliably access that
  user mount, so the start request returned HTTP 400 and never made the TUN adapter. NetPilot now asks
  Polkit to rerun the original AppImage with `--appimage-extract-and-run`, which creates a root-owned
  temporary extraction before starting the system-wide engine. `chmod +x` remains necessary to launch an
  AppImage but cannot grant `CAP_NET_ADMIN`; the Polkit prompt is expected.
- **One tray icon on Linux.** NetPilot no longer manually registers Wails' already-registered
  StatusNotifierItem with both KDE and freedesktop watcher interfaces, which created two icons on
  desktops exposing both interfaces.

## [0.3.10] - 2026-11-06

### Added
- **Usage history has real time ranges.** Analytics now offers *Today*, *Last 7 Days*, *This Month* and
  *All Months*, backed by a new daily-usage table rather than an array position. Loopback traffic is
  excluded, so the totals reflect internet usage instead of local IPC.
- **Per-adapter latency on the Dashboard.** Each adapter shows its round-trip time to its own gateway
  (ICMP) and to a public resolver (TCP handshake), colour-coded so a slow link is obvious.
- **WAN addresses are hidden by default.** A *Show WAN* eye toggle in the adapter table header reveals
  public IPs, ISP and location only when you ask for them, so screenshots and screen shares cannot leak
  them by accident.
- **Example routing policies.** The Rules page ships three ready-made templates (video calls, streaming,
  large downloads). They are not active: *Add as disabled* copies one into your policy list for review.
- **Adapter roles are explicit.** Adapters carrying the OS default route are labelled *OS Default*, and
  VPN/tunnel/software adapters are labelled *VPN/VIRTUAL* and never auto-selected as a physical primary.

### Changed
- **Primary/Secondary now mean what they say.** When net-merge is off, the OS default route wins. In
  Speed mode there is no primary or secondary because the merged adapter is the primary link; the manual
  selectors appear only in Backup mode and default to the OS default route.
- **Routing rules can be edited** instead of deleted and recreated, with inline validation and notices.
- **Deep links** such as `?tab=usage` or `?tab=rules` open the requested page directly.

### Fixed
- **The Net-Merge Autostart button works.** It no longer silently does nothing before status has loaded;
  it always attempts the change, reports the real error (including the admin-rights requirement), and
  disables itself while in flight.
- **Dropdowns are readable everywhere.** Missing CSS variables left some selects transparent, and native
  option popups could paint white text on a white background. Dark `color-scheme`, explicit option
  colours, focus rings and disabled states fix Analytics, Rules and the rest of the app.
- **TTL settings have names.** The *Inspected Kernel Settings* table no longer shows a blank *Setting*
  column, and a Linux host no longer displays a Windows-only PowerShell explanation.
- **Pages fail visibly instead of silently.** Analytics, Settings, Diagnostics and Net-Merge now show an
  error banner when a backend call fails; Settings reverts optimistic toggles on failure.

## [0.3.6] - 2026-10-28

### Added
- **Speed limits per connection** from the tray menu: click a connection and pick 1, 2, 5, 10, 20, 50 or
  100 Mbit/s (or *Unlimited*). The cap covers that connection's downloads and uploads across all of its
  flows and takes effect immediately; the choice is saved and applied again after a restart (on macOS
  it is kept under `/Library/Application Support`, so it survives a reboot too). From a
  terminal, `net-merge limit <adapter> <Mbit/s>` sets any other speed, and `net-merge limit` lists the
  saved caps. Only traffic net-merge relays is capped, so an app bound directly to an adapter is not
  affected.

### Changed
- **net-merge has a new home: [github.com/net-merge/net-merge](https://github.com/net-merge/net-merge).**
  Old links, the install commands and Homebrew keep working. New Homebrew installs use
  `brew install net-merge/tap/net-merge`. If your Linux update fails with "404 Not Found" for
  `rohit267.github.io`, see *Troubleshooting* in the README.

### Fixed
- **A fast link no longer gets skipped because it holds many idle connections** (chat apps and browsers
  keep some open). New connections now go by how busy each link really is. Speed estimates are smoothed,
  so one burst doesn't flip which link is preferred, and they start over when an adapter gets a new
  address. Thanks to @vwidmer (#48).
- **The built-in SOCKS5 proxy checks a request before it reads it.** A request with a non-zero reserved
  byte is now dropped, and a command other than CONNECT gets its "not supported" answer straight away.
  Thanks to @b0r1ssh (#61).

## [0.3.5] - 2026-10-24

### Changed
- **The Linux repositories have a new address: `pkg.net-merge.org`.** This update moves your apt, dnf,
  zypper, apk or pacman setup to it by itself, so there is nothing to do. New installs use it from the
  start. net-merge also has a website now: [net-merge.org](https://net-merge.org).

## [0.3.4] - 2026-10-23

### Added
- **The tray menu shows the version** you are running (like `v0.3.3`), on the line above *Quit*, so a
  bug report has it without opening a terminal. It also asks GitHub for the newest release, at start and
  then every 6 hours, and turns into *Update to v0.3.4* when there is one; click it to open the release
  page.

### Fixed
- **net-merge no longer fails to turn on when another app already uses its address** (#43). The
  adapter used to always take `198.18.0.1`, which VPN and proxy apps such as Clash, sing-box and v2rayN
  often use as well. It now picks a free range at start.
- **Turning on is more reliable on Windows.** net-merge now waits for its adapter to appear before giving
  it an address, and tries again if the first attempt fails.
- **Errors in the tray now show the reason.** The menu has room for only the start of an error, and that
  used to be taken up by the command that failed, so the reason never showed (#43).

## [0.3.3] - 2026-10-20

### Added
- **Start at sign-in from the tray menu** on Windows, macOS and Linux (#28): tick *Start at sign-in*. It
  does what `net-merge autostart on` does, without a terminal. On a Mac it needs `sudo net-merge install` once,
  as before.

### Fixed
- **Windows: fewer antivirus false positives.** `net-merge.exe` and `net-merge-tray.exe` now carry a
  name, version, icon and manifest. Bare unsigned Go programs are what antivirus machine-learning models
  flag (Microsoft Defender's `Trojan:Win32/Wacatac.B!ml` on VirusTotal).

## [0.3.2] - 2026-10-19

### Fixed
- **Windows: no more PowerShell window flashing when a new adapter connects** (#10). The adapter capability
  check now hides its PowerShell window, the way the other helper commands in `internal/tun` already did.

## [0.3.1] - 2026-10-19

### Added
- **One-line install.** `curl -fsSL https://raw.githubusercontent.com/rohit267/net-merge/main/install.sh | sh` on
  macOS and Linux (it uses Homebrew, apt, dnf, zypper, apk or pacman when it can, the release tarball
  otherwise, and starts the tray), and `irm https://raw.githubusercontent.com/rohit267/net-merge/main/install.ps1 | iex`
  in PowerShell on Windows.
- Releases also carry the downloads under names without the version (`net-merge-setup.exe`,
  `net-merge-macos-universal.tar.gz`, `net-merge-linux-$(uname -m).tar.gz`), so
  `releases/latest/download/...` links always give the newest one.
- **One-line uninstall** on macOS and Linux: `curl -fsSL https://raw.githubusercontent.com/rohit267/net-merge/main/install.sh | sh -s -- uninstall`
  stops net-merge and removes it the way it was installed, with its repository and key. The README has the
  Windows line and every manual way.

### Fixed
- **macOS: the wired Ethernet disappeared when an Android phone was connected through TetherKit** (#20).
  When the phone became the primary connection, macOS could not add its own route for the Ethernet next
  to net-merge's, and net-merge then removed its route, leaving the Ethernet with none until the cable was
  plugged in again. net-merge now leaves that route to macOS.
- **Windows: turning on merging could stop all internet, with every adapter showing "no internet"**
  (#10). On an adapter with *weak host send* or *forwarding* turned on, which Mobile Hotspot, Internet
  Connection Sharing, Hyper-V and some VPNs do, Windows ignores the adapter a connection is pinned to, so
  net-merge's own connections went back into its virtual adapter. While merging, net-merge now turns those
  two settings off on the adapters it uses and puts them back afterwards (sharing that connection pauses
  meanwhile). It also re-applies its virtual adapter's address when Windows drops it right after start.
- `sudo net-merge install` refused on Macs where `/usr/local/bin` is writable by your user (Intel Macs
  with Homebrew). It now puts its root-owned copy in `/opt/net-merge/bin` there, and links `net-merge` into
  `/usr/local/bin`.

## [0.3.0] - 2026-10-17

### Added
- **net-merge as a normal package on every Linux distribution.** Releases now include a `.deb`, `.rpm`,
  `.apk` (Alpine) and Arch package for every CPU: x86-64, ARM64, ARMv7, ARMv6 (Raspberry Pi), x86 32-bit,
  RISC-V, PowerPC (ppc64le), s390x and LoongArch, plus a tarball for each. They are also published as signed
  repositories on GitHub Pages, so `sudo apt install net-merge`, `sudo dnf install net-merge`,
  `sudo zypper install net-merge`, `sudo apk add net-merge` and `sudo pacman -S net-merge` work after a
  one-time setup. The packages give net-merge its network rights themselves, and add an app-menu entry,
  icons and AppStream information.
- **Pauses by itself when only one connection works, and resumes when two do.** With fewer than two
  connections that reach the internet there is nothing to merge, so the tray pauses merging ("Paused: one
  connection") and starts it again when a second connection works. Pausing or starting by hand always wins,
  and it waits for things to settle first: 10 seconds with nothing moving (2 minutes if a download or
  upload is still going) before pausing, 3 seconds before resuming, and at least 30 seconds between
  automatic switches.
  Untick *Pause when there is only one connection* in the tray menu, or run `net-merge tray -auto-pause=false`.

### Changed
- On macOS, pausing and resuming no longer removes and recreates the virtual adapter, so it no longer
  drops a TetherKit (Android) link. Starting and quitting still do.
- New connections no longer wait while the once-a-second adapter speed reading runs (thanks @b0r1ssh).

## [0.2.0] - 2026-10-16

### Added
- **Downloads for macOS and Linux.** Each release now also has `net-merge-X.Y.Z-macos-universal.tar.gz`
  (Apple Silicon and Intel) and `net-merge-X.Y.Z-linux-x86_64.tar.gz` / `-linux-aarch64.tar.gz`. The steps
  to run them are in the README.
- **macOS support** (Apple Silicon and Intel). System-wide mode, the menu-bar tray, the SOCKS5 proxy, live
  per-adapter speeds and start at login (a LaunchAgent) all work. The TUN is a utun, flows are pinned with
  `IP_BOUND_IF` plus a scoped default route per adapter, and adapters come from the routing table. iPhone
  hotspot over USB works as is; Android USB tethering needs the TetherKit app. `sudo net-merge install`
  sets up a passwordless rule for `net-merge tray`.
- **Linux support**, including NixOS. System-wide mode, the tray icon (any desktop with
  StatusNotifierItem support: KDE, GNOME with the AppIndicator extension, XFCE, Cinnamon, ...), the
  SOCKS5 proxy, live per-adapter speeds and autostart (XDG autostart entry) all work. The TUN and
  its routes are set up over netlink, flows are pinned with `SO_BINDTOIFINDEX`, and adapters are
  detected from sysfs and the routing tables. Needs root or `CAP_NET_ADMIN` (`setcap`).
- **Nix flake** with a package and a NixOS module: `programs.net-merge.enable` installs a capability
  wrapper so the tray runs without root, and `programs.net-merge.autostart` starts it in every
  graphical session.

### Changed
- Clicking the tray icon no longer turns merging on or off (it was easy to hit by accident). Open the
  menu (right-click) and choose *Pause merging* / *Start merging*.
- The source is split into packages: `cmd/net-merge` (the command) and `internal/...` (engine, nics,
  tun, tray, platform, state, icon, logx). Build with `go build ./cmd/net-merge`.

## [0.1.1] - 2026-10-14

### Added
- **Speeds on hover.** Hovering the tray icon shows each adapter's download/upload speed and a Total
  line. The numbers come from Windows' own adapter counters, so every app counts, including apps that
  bypass net-merge (qBittorrent binds to adapters directly), and they show while paused too.
- **Real speeds in the menu.** The right-click menu shows each adapter's speed, how many connections
  net-merge put on it, and whether it has IPv6.
- `net-merge status` shows each adapter's total traffic ("link") next to the part net-merge relayed.
- `-mtu` flag to change the virtual adapter's MTU (default 9000).
- `-pprof` flag to serve Go's profiler on a localhost address, for diagnosing CPU use.
- README: screenshots, features and how to use.

### Changed
- **About 3x less CPU.** The virtual adapter now runs at MTU 9000 instead of 1500, so about 5x fewer
  packets go through the userland network stack. Measured on the same machine and links: 0.54 → 0.18
  CPU cores per 100 Mbit/s.
- Tray wording: **Merging** / **Paused**, and *Pause merging* / *Start merging* in the menu (was ON/OFF
  and *Turn on* / *Turn off*).
- Idle UDP sessions end after 30 seconds instead of 60, which means fewer sockets and less memory with
  torrent clients.
- Quieter log: torrent traffic no longer writes a warning for every dropped packet.

### Fixed
- **Tray icon missing after sign-in.** With "start at sign-in" on, the tray could start before the
  taskbar existed and stay invisible and inactive. It now waits for the taskbar, and the sign-in task
  retries if the tray fails to start. If you enabled autostart in 0.1.0, install 0.1.1 with the option
  ticked to update it.
- UDP datagrams larger than 1500 bytes going through the virtual adapter were silently dropped.
- Tooltip cut off after "Ethernet 4 ↓": Windows 11 shows only 64 characters of a tray tooltip, so the
  text now fits that limit.
- A garbled "…" appeared when long tooltip text was shortened.
- Errors from the tray library were not written to the log in the windowless build.

## [0.1.0] - 2026-10-13

First release.

### Added
- System-wide per-connection balancing: every new TCP and UDP connection, IPv4 and IPv6, is pinned to
  one adapter, so parallel connections use Wi-Fi, Ethernet and phone/USB tethers at the same time.
- Tray app: left-click turns it on or off, right-click shows per-adapter speeds, optional start at
  sign-in without a UAC prompt.
- Automatic adapter detection: real hardware with a default gateway is used, while VPN and virtual adapters
  (Tailscale, WireGuard, Hyper-V, WSL) are skipped; `net-merge list` shows why.
- Per-adapter internet checks: a link without internet gets no connections until it recovers.
- Connections are spread by each adapter's measured speed, separately for IPv4 and IPv6.
- IPv6 policy (`-ipv6 auto|on|off`): when only some adapters have IPv6, apps are steered to IPv4 so
  every adapter stays in use.
- Crash-safe: the virtual adapter and its routes disappear with the process.
- Command line: `on`, `off`, `quit`, `status`, `list`, `autostart`, `cleanup`, plus a SOCKS5 mode
  that needs no admin.
- Installer and portable zip.
