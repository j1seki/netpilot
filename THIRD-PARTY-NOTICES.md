# Third-party notices

net-merge is MIT licensed (see `LICENSE`). It links the following libraries, all under permissive
licenses (license texts are in each project's repository and in the Go module cache):

| Component | License | Use |
|---|---|---|
| [Wails](https://github.com/wailsapp/wails) | MIT | Desktop window, menus and native dialogs |
| [React](https://github.com/facebook/react) | MIT | Desktop user interface |
| [Lucide](https://github.com/lucide-icons/lucide) | ISC / MIT | Interface icons |
| [Inter](frontend/public/licenses/inter.txt) | SIL Open Font License 1.1 | Interface text |
| [JetBrains Mono](frontend/public/licenses/jetbrains-mono.txt) | SIL Open Font License 1.1 | Monospaced text |
| [tun2socks](https://github.com/xjasonlyu/tun2socks) | MIT | TUN device + userland TCP/IP stack glue |
| [gVisor](https://github.com/google/gvisor) (netstack) | Apache-2.0 | userland TCP/IP stack |
| [wireguard-go](https://git.zx2c4.com/wireguard-go) / [wintun Go bindings](https://git.zx2c4.com/wintun-go) | MIT | Windows TUN device access |
| [fyne.io/systray](https://github.com/fyne-io/systray) | Apache-2.0 | system tray icon |
| [vishvananda/netlink](https://github.com/vishvananda/netlink) | Apache-2.0 | Linux TUN addresses and routes, default-route discovery, TCP counters |
| [MCP Go SDK](https://github.com/modelcontextprotocol/go-sdk) | Apache-2.0 and MIT | Diagnostics MCP server |
| golang.org/x/sys, golang.org/x/net, golang.org/x/time, golang.org/x/crypto | BSD-3-Clause | Windows and Linux system APIs, support code |
| Other transitive modules (see `go.mod` / `go.sum`) | MIT / Apache-2.0 / BSD | |

The embedded frontend includes the font copyright notices and full license texts
in `licenses/inter.txt` and `licenses/jetbrains-mono.txt`.

## Wintun

The installer and portable zip include `wintun.dll`, the prebuilt, signed driver from
<https://www.wintun.net/>, unmodified, under the Prebuilt Binaries License. Copyright (C) 2018-2021
WireGuard LLC. The license text is shipped next to it as `wintun-LICENSE.txt`. The DLL is not stored
in this repository. The Windows packaging script uses the Wintun files from the
checksum-verified upstream Windows archive.
