# Privacier 3.10.0 for Windows x64

Privacier routes Windows TCP traffic through Tor, Xray, Tor → Xray or Xray → Tor. It forwards DNS through the selected route and checks the public exit IP. It also opens temporary browser profiles, publishes onion sites and integrates OnionShare for sending files, receiving files, hosting websites and chatting.

[User guide](USER_GUIDE.md) · [Installation](INSTALLER.md) · [Verification](VERIFICATION.md)

## Get started

1. Open **Privacier.exe** from your Windows desktop and accept the networking permission prompt.
2. For a Tor session, leave the route on **Tor** and select a country or **Automatic**. Save and click **Connect Tor**. For Xray, first set up your [server profile](USER_GUIDE.md#configure-xray).
3. Wait for **Connected to Tor** and the exit IP. You can type a complete v3 onion URL in an already open browser that accepts onion names and uses system DNS. Temporary profiles are optional. See [browser and DNS checks](USER_GUIDE.md).
4. Select **Disconnect** and confirm network restoration when you finish.

The engine checks the selected local SOCKS proxy first. After activating the tunnel, it sends an independent HTTPS request through Windows routing to the [Tor Project exit check](https://check.torproject.org/). For a Tor exit the check requires a positive Tor result. An Xray exit must match its expected public IPv4 address. The dashboard repeats the check during the session.

## Select a route

Arrows show the order from your PC to the destination.

| Route | First external hop | Public exit | System DNS | Onion sites and OnionShare |
| --- | --- | --- | --- | --- |
| Tor | Tor entry or bridge | Tor | Tor DNSPort + onion MAPADDRESS | Available |
| Xray | Your proxy server | Xray | Cloudflare DoH over Xray | Unavailable |
| Tor → Xray | Tor entry | Xray | Cloudflare DoH over both hops | Unavailable |
| Xray → Tor | Your proxy server | Tor | Tor DNSPort + onion MAPADDRESS | Available |

Xray uses [Xray-core](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) with an authorized proxy profile. The client supports TCP/RAW to a public IPv4 address using VLESS with TLS or REALITY, VMess with its own encryption and optional TLS, or Shadowsocks AEAD. No subscription or server is bundled. The first Xray connection downloads the pinned x64 archive. Component downloads and optional update checks may occur before the tunnel is active.

## Changes in 3.10.0

- **Brave** opens the original onion URL in a temporary regular window with its built-in Tor disabled and the active Privacier SOCKS5 service. An explicit Brave selection never redirects to Firefox. Automatic prefers Firefox, then Tor Browser, Chrome, Edge and finally Brave Reader. Integrated Tor window policies are left alone.
- **Brave · Reader** is an optional single-site view for pages affected by Brave’s resource filters. It has a local address and does not support scripts, forms, login or chat. See the [browser guide](USER_GUIDE.md) for details. Firefox and Tor Browser remain available separately.
- **Server profile** accepts a complete profile from the clipboard, a local file or a one-time HTTPS subscription. Use Auto for a group or choose a server. [Configure Xray](USER_GUIDE.md#configure-xray) describes supported formats, connection checks and server-side WARP.
- **Setup** updates a recognized installation at its existing path with a backup. See [Installation](INSTALLER.md) for details.

## Other features

- **OnionShare** can ask the Windows desktop to start the standard-user worker if the original token launch fails. The worker refuses administrator privileges.
- **Streaming** includes Netflix, Paramount+ and Disney+. **Music** includes Spotify, Apple Music and YouTube Music. Select a service and its application, review the exact destinations and save. Custom rules, Gaming and Calls remain available.
- **UDP exceptions** send approved traffic directly and reveal your public IP. They match the selected application, IPv4 address and port. A service can use multiple hosts and protocols. Temporary browser profiles disable QUIC. Ordinary UDP, IPv6 and ICMPv4 remain blocked by default.

The **Tor node** page runs a non-exit relay or obfs4 bridge as a separate operating mode. Stop the client before switching modes.

## Build from source

Extract the full source package into a new folder. Run the following command there in Windows Command Prompt.

```bat
Compile.cmd
```

The build produces **Privacier.exe**, **Privacier-Windows-x64.zip** and **Privacier-Setup-x64.exe** under `dist`. See [BUILDING.md](BUILDING.md) in the source release for prerequisites and troubleshooting.

## Recovery

Use **Repair network** in the same installation that opened the session. If the dashboard fails to start, open `Privacier.exe --repair`. The offline recovery tool can release Privacier’s persistent network block. Complete DNS and route restoration in the dashboard. Keep the original folder and network snapshot until that succeeds.

## Credits

Privacier uses the [Tor Expert Bundle](https://www.torproject.org/download/tor/), [tun2socks](https://github.com/xjasonlyu/tun2socks), [Wintun](https://www.wintun.net/) and [OnionShare](https://onionshare.org/). The OnionShare worker and dependency notices accompany the runtime. The flag assets use [Noto Color Emoji](https://github.com/googlefonts/noto-emoji) and [Debian iso-codes](https://salsa.debian.org/iso-codes-team/iso-codes). Their licenses are included in the embedded flag archive. Browser icons come from local installations.

Source repository and update feed · [AlbertoRosarioRochitts/Privacier](https://github.com/AlbertoRosarioRochitts/Privacier)
