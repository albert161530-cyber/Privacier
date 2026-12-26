# Using Privacier

## Connect and check your exit

Open Privacier from the desktop. Windows asks for permission to manage routes, DNS and filters. The first connection downloads missing components and verifies their hashes. The status panel shows Tor bootstrap progress, the tunnel check and your exit IP.

Choose a country if you prefer an exit location. Tor makes the final relay selection. **Separate circuits by destination** asks Tor to isolate connections by destination address. Reloading the same page can reuse a circuit and several circuits can share an exit IP.

**Launch at sign-in** creates a Windows startup shortcut. **Connect on launch** controls what happens when Privacier opens. The settings work independently. Use `Privacier.exe --manual` to skip automatic connection once. The language selector lets you search 58 options by name or code. Missing labels fall back to English. Optional MyMemory translation sends fixed interface strings for translation.

## Open a browser

The browser grid shows installed icons and labels missing applications. Privacier looks in the standard program directories and local application data. Choose a tile after connecting. It opens a temporary profile at the Tor check page. The browser runs under a standard desktop token. A launch error can include an Explorer result code and the result of the backup launch. Look in Diagnostics for the controller log.

For onion links, select your preferred browser while disconnected and save. Firefox uses Privacier’s SOCKS5 endpoint with remote DNS. **Brave Tor** requests a Tor window. Whether Brave accepts the local proxy preference depends on its version. A build that starts a separate Tor client may fail to connect through the tunnel. The optional legacy Brave profile applies only to that temporary profile. System browsers can reject onion addresses.

The Brave policy controls show the current user and computer values for TorDisabled. If the selected local value is explicitly disabled, the app can back it up and change it after confirmation. Choose Undo to restore it. The tool skips managed systems, missing entries and conflicting changes. A standard-user launch error is a separate step from Brave policy evaluation.

Temporary profiles request cookie, storage and fingerprinting limits according to your settings. Browser support varies. The helper attempts cleanup when the browser exits. A crash can leave temporary files. For stronger browser-level protections, see the [Tor Project's browser guidance](https://support.torproject.org/tor-browser/security/using-tor-with-other-browsers/).

## Choose a UDP profile

Use **Security and blocking** while disconnected. Tor carries TCP. Direct UDP can help an application that needs its own UDP server. The server will see your public IP.

1. Choose **Streaming**, **Music**, **Gaming**, **Calls** or **Custom**. Each profile retains a separate list. The highlighted profile is the one you save for the next connection.
2. Click **Detect for profile** to review recent blocked endpoints for known running apps on the suggested port. Accept the proposed list or build your own. Use **Choose process** for running applications in your Windows session, or **Choose EXE** for an installed application. The rule matches its executable path across restarts. For a destination-only rule, leave **All applications** selected.
3. Select **Blocked destinations** for recent outbound UDP drops associated with the chosen executable. This list uses the previous 15 minutes of available Windows records. Privacier leaves auditing settings alone. If the list is empty, paste a URL or type the server name or a public IPv4 address. The drop-down also offers examples for video and music.
4. Review the port. A port written in the URL takes precedence. Otherwise the displayed UDP port applies. Select **Add rule**. To change a row, select it, click **Edit**, make the change and click **Apply edit**.
5. Click **Save** and review the list of direct connections. Application rules require **Automatic block with UDP rules**. Privacier asks before changing the mode. Connect again to activate the profile.

| Profile | Suggested port | Choose the actual destination |
| --- | --- | --- |
| Streaming | 443 | The video app and its media host |
| Music | 443 | The player and its audio host |
| Gaming | 27015 | The game executable and game server |
| Calls | 3478 | The calling app and its STUN server |
| Custom | 3478 | Any supported server and port |

These starting values are editable. A profile with zero entries grants no exceptions. The app prioritizes matching processes in the picker. It cannot identify a song or video from encrypted traffic. A service may use different media hosts or TCP, and Privacier’s temporary browser profiles disable QUIC. Choose a specific server used by the application. **Off** pauses all lists. **Clear profile** removes only the selected list. The Standard and Strict privacy presets pause all UDP exceptions and preserve the lists.

Privacier saves the normalized hostname, port and optional program path. It discards URL paths, fragments and queries. It resolves hostnames at connection time and uses the resulting IPv4 addresses for that session. A shared IP can cover several sites. The direct host route affects all protocols for that IP, so ordinary TCP to the same destination may be blocked. Reconnect to refresh changed addresses. Up to 12 rules per profile and 12 resolved addresses are supported. UDP 443 requires an application. Ports 53 and 853, local destinations and onion hosts are excluded. Legacy IPv4 entries appear under Custom when you open older settings.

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
