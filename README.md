# Privacier 3.7.0 for Windows x64

Privacier routes Windows TCP traffic through Tor, forwards DNS requests to Tor and checks the exit IP. It also opens temporary browser profiles, publishes onion sites and integrates OnionShare for sending files, receiving files, hosting websites and chatting.

[User guide](USER_GUIDE.md) · [Installation](INSTALLER.md) · [Verification](VERIFICATION.md)

## Get started

1. Open **Privacier.exe** from your Windows desktop and accept the networking permission prompt.
2. Choose an exit country or leave **Automatic** selected. Save your preferences and click **Connect Tor**.
3. Wait for **Connected to Tor** and the exit IP. Open **Browsers** to check a browser, or choose a service in **Tor directory**.
4. Select **Disconnect** and confirm network restoration when you finish.

The engine checks the Tor SOCKS proxy first. After activating the tunnel, it sends an independent HTTPS request through Windows routing to the [Tor Project exit check](https://check.torproject.org/). A successful response confirms Tor for that request. The dashboard repeats the check during the session.

## What's new

- **Browser grid.** Firefox, Chrome, Edge, Brave and Brave Tor use the icons installed on your PC. Privacier asks the Windows desktop to start a standard-user browser helper. If that fails, it tries a linked Windows token and reports both errors if neither path works.
- **Direct UDP rules.** Choose a running application, an executable or a public destination. Streaming, Music, Gaming, Calls and Custom each keep their own list. Switch to Off to pause the lists.
- **Automatic block with UDP rules.** This optional setting keeps the kill switch armed while allowing the confirmed exceptions. Standard Automatic still blocks direct exceptions.
- **English project files.** English is the default for a fresh installation. Existing language choices and translation resources remain available.

## What goes through Tor

| Traffic | Treatment in client mode |
| --- | --- |
| TCP connections covered by the tunnel | Wintun and tun2socks forward them to the local Tor SOCKS proxy. |
| System DNS | A local proxy sends requests to the Tor DNS port. |
| Ordinary UDP, IPv6 and ICMPv4 | The session firewall blocks these by default. |
| Approved UDP rules | These connections go directly to the selected server and expose your public IP. |
| Bootstrap and updates | Tor connects to its peers over the physical network. Component downloads and optional update checks can occur before connection. |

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
