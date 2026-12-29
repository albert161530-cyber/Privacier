# Using Privacier

## Connect and check your exit

Open Privacier from the desktop. Windows asks for permission to manage routes, DNS and filters. The first connection downloads missing components and verifies their hashes. The status panel shows the selected route, tunnel check and exit IP.

Choose a country if you prefer an exit location. Tor makes the final relay selection. **Separate circuits by destination** asks Tor to isolate connections by destination address. Reloading the same page can reuse a circuit and several circuits can share an exit IP.

**Launch at sign-in** creates a Windows startup shortcut. **Connect on launch** controls what happens when Privacier opens. The settings work independently. Use `Privacier.exe --manual` to skip automatic connection once. The language selector lets you search 58 options by name or code. Missing labels fall back to English. Optional MyMemory translation sends fixed interface strings for translation.

## Configure Xray

1. Disconnect. In **Dashboard → Connection route**, select **Xray**, **Tor → Xray** or **Xray → Tor**. Use client mode, direct bridge mode and either automatic protection setting. For bridge transports and relay hosting, choose Tor alone.
2. Copy the complete profile, then click **Clipboard** or press **Ctrl+V** in **Server profile**. Paste the actual contents, even if the app named your local profile “Clipboard”. A local profile can contain many servers without a subscription URL.
3. Review the compatible and skipped counts. With multiple distinct candidates, leave **Auto** selected and press **Use profile**. To choose a specific server instead, filter the list by protocol, IP or port and select it. Clearing the filter restores the default selection. Cancel leaves the saved profile untouched.
4. Check the expected exit below. Click **Save** and then **Connect**. An empty field reuses the last saved profile. To remove it, switch back to Tor, select **Forget saved Xray profile** and save.

### Import formats

| Input | Handling |
| --- | --- |
| JSON with `outbounds` or a single server | Copy the full object containing the outbounds array, an array of outbounds or an individual outbound. Only supported connection fields are used. |
| Share links | Use vless://, vmess:// with Base64 JSON, or ss://. One link per line. Base64-encoded lists are accepted. |
| Local UTF-8 file | Click **Import file** and select the JSON or text file. |
| Subscription | Copy a direct HTTPS subscription URL or a compatible import link containing it. Confirm the destination before downloading. The provider sees the current IP. A URL can also be entered manually and loaded with **Load URL**. |

Source and normalized profiles each have a 4 MiB limit. Lists allow up to 20,000 entries. Each link has a 4,096-character limit. The importer bypasses the short masked field for a group. A subscription is fetched once, without redirects, credentials from Windows, background refreshes or nested requests. For a page returning HTML, copy its subscription link or export the profile as a file. A server list alone generally cannot recover the original subscription URL.

### Connection security

Only public IPv4 endpoints with explicit ports and TCP/RAW are supported. Provider DNS, inbounds, routing policies and server groups are ignored. Only use Auto when you trust **every** eligible proxy in the imported list.

| Protocol | Accepted configuration |
| --- | --- |
| VLESS | TLS with SNI or [REALITY](https://xtls.github.io/en/config/transports/reality.html) with server name, public key and optional short ID. Vision is optional. |
| [VMess](https://xtls.github.io/en/config/outbounds/vmess.html) | Zero alter ID and auto, AES-128-GCM or ChaCha20-Poly1305. TLS is optional and certificates must validate when enabled. The authenticated_length option maps to Xray’s AuthenticatedLength experiment, which needs compatible server support. |
| [Shadowsocks](https://xtls.github.io/en/config/outbounds/shadowsocks.html) | AES-128-GCM, AES-256-GCM or ChaCha20-Poly1305, without plugins. |

Unsupported options, client-side tunnels, Hysteria2, WebSocket, RC4-MD5, disabled certificate checks and explicit chain dependencies are skipped. Review the skipped count before saving. Windows DPAPI protects the normalized profile for the saving account. The engine sends the selected settings to Xray over standard input. Keep exports, clipboard history and installation backups private.

### Auto and exit checks

Import checks the format locally. Only **Connect** starts server tests. Auto removes identical normalized links and samples across protocols in groups of up to three. Each group has a 12-second budget. Privacier compares HTTPS response times to [the Tor Project check](https://check.torproject.org/api/ip) through temporary loopback SOCKS proxies. Each temporary listener requires a unique password and allows only the check domain on TCP port 443. It chooses the fastest verified response in the first successful group. If three groups fail, it stops. Retry for another sample or pick a server manually. One server stays selected until disconnect.

For **Xray** and **Tor → Xray**, leaving **Expected exit IPv4** blank requires an exact match with the selected server IP. Enter a provider-confirmed public IPv4 for a fixed alternate exit. If you explicitly enter **auto**, the check accepts the public IPv4 reported through the selected proxy and pins it for this session. This option cannot establish the proxy’s identity or confirm WARP. A later mismatch stops verification. For **Tor → Xray**, candidates are tested through Tor. For **Xray → Tor**, the preflight check goes through the Xray candidate before Tor starts. The final check must identify a Tor exit. The country setting applies to the Tor hop.

Server-side WARP may apply to only some destinations. A cloudflare.com server name in a REALITY profile cannot establish that WARP is enabled. A rotating egress IP may interrupt a session. Privacier does not implement local warp:// or WireGuard profiles.

The first connection downloads the [Windows x64 release](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22). The package SHA-256 is pinned from [Scoop's Xray manifest](https://github.com/ScoopInstaller/Main/blob/master/bucket/xray.json). Privacier checks the archive and PE architecture, runs the core configuration test and checks listener ownership. The system SOCKS listener stays on 127.0.0.1 port 9050. Xray → Tor uses a local Xray upstream on 19080. Tor → Xray uses a Tor upstream on 19150. Privacier reserves the physical path for the first hop. The automatic block covers loss of a required process.

A Tor exit uses the Tor DNS port for ordinary domains. The local DNS service first asks that same Tor DNSPort for a virtual IPv4 address for valid v3 onion names. If the reply is missing or invalid, Privacier requests a mapping from the authenticated controller of that Tor session. An Xray exit uses DNS over HTTPS to Cloudflare 1.1.1.1 through the local SOCKS endpoint. The resolver rejects onion queries locally in this mode. To publish a site, start OnionShare or open an onion URL, use Tor or Xray → Tor. Your first external hop can see your source address. The exit operator sees destination connections. An IP check does not independently establish the order of every hop.

## System DNS and curl.exe

Privacier sets the active IPv4 adapters and Wintun to the local resolver at 127.0.0.1 port 53 for TCP and UDP. With a Tor exit this is the original adapter path without a new root NRPT rule. Xray exits retain the temporary root rule. An existing NRPT policy stops activation. Restoration also recognizes the previous version's own root rule.

Choose **Tor** or **Xray → Tor** to use onion services. Windows DNS clients such as PowerShell can request a v3 name, including a subdomain. Tor assigns a temporary IPv4 address in `198.19.0.0/16` and the tunnel routes it back to that same Tor instance. Use the original hostname for HTTP and HTTPS. On connection and during health checks, Diagnostics compares the local mapping with a Windows resolver lookup for a fixed Tor Project name. A DNS answer alone cannot tell you whether a service is online. Each Tor session can keep up to 4,096 mapped names, with no fallback to external DNS. Programs with their own DNS or special rules for onion names can behave differently.

Modern [curl](https://curl.se/changes.html#8_1_0) rejects local resolution of onion names. To use ordinary commands in existing terminals, enable **Dashboard → System DNS → Use Tor in curl.exe**, save and connect with a Tor exit. Privacier creates a temporary `.curlrc` for the Windows account running the app. This sends **all** curl.exe requests through the Tor SOCKS proxy except localhost, 127.0.0.1 and ::1. It affects scripts and non-onion URLs too. A client that skips the default config with `-q` or overrides the proxy can behave differently.

Privacier leaves pre-existing curl settings alone. If the dashboard reports a configuration conflict, use `curl.exe --socks5-hostname 127.0.0.1:9050 http://YOUR-SERVICE.onion/` with your actual onion name. Disconnect to remove the unchanged temporary file. If Windows shuts down unexpectedly, restore the session from the same account before using curl again.

## Using a browser that is already open

Keep your regular window open. After Tor or Xray → Tor connects, enter the full URL with its original http:// or https:// scheme. Apps using the system resolver use the tunnel automatically. No selection in the browser grid is required. A regular profile can retain cookies, sign-in details and history. An application using its own encrypted DNS or blocking onion addresses before DNS may not work.

In Diagnostics, .onion A counts IPv4 queries received during the session except the probe domain. Cached answers can avoid a lookup. DNSPort and MAPADDRESS count new successful mappings, including the probe. SERVFAIL counts failed mapping attempts. The report does not include site names. Successful DNS alone does not test page availability.

## Open a browser

The browser grid shows installed icons and labels missing applications. Privacier looks in the standard program directories and local application data. Choose a tile after connecting. It opens a temporary profile at the Tor check page. The browser runs under a standard desktop token. A launch error can include an Explorer result code and the result of the backup launch. Look in Diagnostics for the controller log.

**Brave in a regular window**

1. Connect through Tor or Xray → Tor and wait for verification.
2. In **Browsers**, open **Brave** and enter the full onion URL in that window. You can also open a directory entry or use the address field and select **Brave · SOCKS5**.
3. The direct mode passes the original address to a temporary Brave profile using SOCKS5 at 127.0.0.1 on port 9050. It switches off Brave’s own Tor component only for that profile. It leaves the Windows registry and your everyday profile unchanged. The regular browser is not equivalent to Tor Browser for fingerprint protection.

**If a site or its styles fail to load**

Use **Brave · Reader** in the same address panel. You can select Reader for the directory before connecting. A local process opens just the selected origin through the same Tor service and presents it at a fresh random localhost address. This changes the origin in the address bar. For HTTPS it checks the onion certificate on the upstream connection. A certificate failure stops the request. The local view accepts only GET and HEAD for that origin, limits each response to 8 MiB and does not pass on cookies or authorization headers. It blocks scripts, forms, sign-in, chat and cross-origin redirects. Some pages depend on those features and will be incomplete. Close the temporary window to stop the reader. On disconnect the reader also stops when the session file is removed.

**Choosing a browser**

Press Enter in the onion address field or choose Open to follow the same selection as the directory. Automatic uses a temporary profile with remote DNS via the active SOCKS5 service, in order of availability: Firefox, Tor Browser, Chrome, Edge, then Brave Reader. Reader is limited to a single site with no scripts or logins. Browser policy may still block an onion URL before it reaches SOCKS. An explicit Brave choice never opens Firefox. Both old BraveProxy and BraveTor selections now open normal Brave. The system option passes the URL to the normal Windows web association after DNS checks and confirmation, using the standard-user helper. It can reuse an existing window. The clipboard button and Ctrl+Alt+O follow the same choice. They read the clipboard on demand and ask for confirmation. Privacier does not monitor clipboard changes.

Brave checks navigation, subresources and WebSockets separately. Current Brave releases can reject literal onion URLs in ordinary windows before the DNS lookup. Browser updates or managed policies can change these behaviors. Avoid editing system policies for this workflow.

**Tor Browser.** Choose the Tor Browser tile from Privacier. It searches for Tor Browser\Browser\firefox.exe and TorBrowser\Tor\tor.exe below its Browser folder. Supported locations include the Windows user folder, Desktop, OneDrive Desktop, Local AppData, Program Files and the Privacier installation root. Keep the original folder structure. The launcher uses the [Tor Project's external SOCKS configuration](https://arti.torproject.org/integrating-arti/using-tor/) in the child process with TOR_PROVIDER=none and TOR_SOCKS_PORT=9050. A separate profile keeps Tor Browser's own cookie and storage defaults. Features requiring a Tor control connection can be unavailable. Launching Tor Browser outside Privacier follows its own configuration.

The Brave policy controls show the current user and computer values for TorDisabled. If the selected local value is explicitly disabled, the app can back it up and change it after confirmation. Choose Undo to restore it. The tool skips managed systems, missing entries and conflicting changes. A standard-user launch error is a separate step from Brave policy evaluation.

Close the temporary browser before disconnecting. Ordinary browser profiles request cookie, storage and fingerprinting limits according to your settings. OnionShare chat requires session cookies. If a chat page opens but messages fail, try the Tor Browser tile. Browser support varies. The helper attempts cleanup when the browser exits. A crash can leave temporary files. For stronger browser-level protections, see the [Tor Project's browser guidance](https://support.torproject.org/tor-browser/security/using-tor-with-other-browsers/).

## Choose a UDP profile

Use **Security and blocking** while disconnected. The client tunnel carries TCP. Direct UDP can help an application that needs its own UDP server. The server will see your public IP.

1. Choose **Streaming**, **Music**, **Gaming**, **Calls** or **Custom**. Each profile retains a separate list. The highlighted profile is the one you save for the next connection. Gaming, Music and Streaming include 10, 7 and 10 program shortcuts respectively. A check on a program means Privacier found its executable. Select a shortcut to review destinations or locate its EXE. No firewall permission is granted by detection.
2. In Streaming or Music click a service and choose an installed browser, running player or executable. Review each exact hostname before accepting. The preset includes the service entry point and up to three matching hosts from the local Windows DNS cache. If the cache is empty, only the entry point is offered. You can now go to step 5.
3. For manual rules, click **Detect for profile** to review recent blocked endpoints for known running apps. Gaming uses observed UDP ports, excluding DNS ports 53 and 853. Other profiles filter by the suggested port. Accept the proposed list or build your own. Use **Choose process** for running applications in your Windows session, or **Choose EXE** for an installed application. The rule matches its executable path across restarts. For a destination-only rule, leave **All applications** selected.
4. Select **Blocked destinations** for recent outbound UDP drops associated with the chosen executable. This list uses the previous 15 minutes of available Windows records. Privacier leaves auditing settings alone. If the list is empty, paste a URL or type the server name or a public IPv4 address. The drop-down also offers examples for video and music.
   Review the port. A port written in the URL takes precedence. Otherwise the displayed UDP port applies. Select **Add rule**. To change a row, select it, click **Edit**, make the change and click **Apply edit**.
5. Click **Save** and review the list of direct connections. Application rules require **Automatic block with UDP rules**. Privacier asks before changing the mode. Connect again to activate the profile.

| Profile | Suggested port | Choose the actual destination |
| --- | --- | --- |
| Streaming | 443 | Netflix, Paramount+, Disney+ |
| Music | 443 | Spotify, Apple Music, YouTube Music |
| Gaming | 27015 | The game executable and game server |
| Calls | 3478 | The calling app and its STUN server |
| Custom | 3478 | Any supported server and port |

These starting values are editable. A profile with zero entries grants no exceptions. The app prioritizes matching processes in the picker. It cannot identify a song or video from encrypted traffic. A service may use different media hosts or TCP, and Privacier’s temporary browser profiles disable QUIC. Choose a specific server used by the application. **Off** pauses all lists. **Clear profile** removes only the selected list. The Standard and Strict privacy presets pause all UDP exceptions and preserve the lists.

Privacier saves the normalized hostname, port and optional program path. It discards URL paths, fragments and queries. It resolves hostnames at connection time and uses the resulting IPv4 addresses for that session. A shared IP can cover several sites. The direct host route affects all protocols for that IP, so ordinary TCP to the same destination may be blocked. Reconnect to refresh changed addresses. Up to 12 rules per profile and 48 resolved application, address and port combinations are supported. UDP 443 requires an application. Ports 53 and 853, local destinations and onion hosts are excluded. Legacy IPv4 entries appear under Custom when you open older settings.

An accepted service button adds ordinary editable rules. A checked button means at least one matching hostname has been configured. Service names do not grant wildcard access. DNS cache entries are shared across programs and may be unrelated to a specific video. The YouTube Music media hosts may also serve regular YouTube. If a service uses TCP or rotates servers, a UDP rule may have no effect on playback. Use **Blocked destinations** for the exact program and remove stale rules.

## OnionShare startup

Open the dashboard from the same Windows desktop that will use OnionShare. Approve the networking prompt. If Windows refuses the linked standard token, the app requests a standard-user relay from Explorer for the same user and session. The relay checks the peer executable and sends commands over a local pipe. The Python worker still rejects elevated access. In Diagnostics, look for a Win32 or relay code in controller.log. A different Windows account or an elevated shell can prevent a standard worker from starting. Keep UAC enabled.

## Protection and recovery

| Mode | What happens after a failed check |
| --- | --- |
| Automatic block | Persistent WFP filters block outgoing traffic until you restore the network. |
| Automatic block with UDP rules | The same block also revokes temporary UDP permissions. |
| Urgent alert | The app asks whether to block immediately. |
| Silent banner | A brief notification appears without taking focus. |
| In-app only | The warning appears in the dashboard. |

The last three modes rely on the session firewall and alerts. Use **Block now** for an emergency stop. The controller retries temporary handshake and DNS failures after rechecking its processes and network configuration. A negative Tor check or a changed protection triggers the selected response. Monitoring takes time.

Restore a pending session with its original installation. Reconnect the original adapter if Windows cannot restore DNS. Closing an armed session can leave the persistent filters active. Keep `snapshot.json` intact. If the dashboard will not start, close other copies and run **Privacier-Recovery.exe** locally to remove the emergency filters. Direct access can resume. Complete route and DNS recovery with `Privacier.exe --repair`.

## Directory, publishing and OnionShare

The directory contains 48 entries with search, category and onion filters. Right-click to copy a link. Public HTTPS links can open directly while disconnected. The OnionShare tile opens the integrated tool.

To publish a static website, select a dedicated folder with a root `index.html`. Privacier creates a temporary v3 onion address and serves GET and HEAD requests. Anyone with the address can read published files. Keep private files and backups out of that folder. Stopping the site discards the address.

OnionShare supports sending, receiving, chat and website hosting. Private sessions use a separate client key. Share the address and key separately with the intended recipient. Public access requires an explicit choice. OnionShare website hosting can list folders. Use a dedicated directory. You can operate one OnionShare session alongside the independent static website. Stopping the session removes access and leaves received files in the destination folder.

## Bridges, node operation and migration

**Bridges and network** offers direct connection, Moat and manual bridges. Automatic suggestions prefer vanilla, obfs4, WebTunnel and meek_lite. Manual Snowflake configurations can require dynamic UDP routing and may fail with the tunnel. Privacier uses the verified Lyrebird transport or a trusted custom x64 executable you select.

**Tor node** supports a non-exit relay and an obfs4 bridge. Privacier requests confirmation for each start. Configure inbound TCP forwarding for the ORPort and, for a bridge, its obfs4 port. Check Tor's public reachability result. Stop the node before using the client tunnel again.

Close a previous Python controller before choosing **Import from Python** on the same PC. Select a trusted folder containing `data/settings.json`. Privacier backs up the current settings and attempts recovery for a pending legacy session. Keep both installations until restoration succeeds.

Optional GitHub updates verify the release archive digest and test a staged copy. Only enable updates if you trust the publisher with administrator privileges. To bypass an active update for troubleshooting, run `Privacier.exe --original --repair`. The diagnostics view includes network status and logs. Review logs for personal information before sharing.

## File safety when publishing or receiving

Use a dedicated local folder that only you can modify. Keep private files outside that folder. Avoid sync folders and drives shared with other users. The site server keeps the selected directory open until you stop publishing. It serves regular files and directory indexes only. Links, Windows junctions, hidden files, ambiguous names and paths that leave the folder are refused. Use ordinary names, including spaces and accented letters. Avoid names with encoded separators, Windows device names or trailing dots.

In Receive mode, look for a new Privacier subfolder with a timestamp and random suffix inside your selected destination. Each upload request has its own folder. Rename any rejected files at the source before trying again. Treat received files as untrusted even if the names passed validation.

## Languages

Choose a language and save. English and Spanish include the complete catalog. The other 56 languages include offline navigation, section headings, search, primary actions and country names. Some explanations, warnings and service descriptions fall back to English. The optional online translation setting sends only fixed English interface strings to MyMemory. It is off by default. Save again after the refresh indicator appears to apply new translations. Progress depends on the service's availability and limits. Saved translations cannot replace a bundled label.
