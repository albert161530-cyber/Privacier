# Privacier 3.10.0 verification

This release changes clipboard import, automatic server selection, protocol validation and Windows setup. Network behavior needs verification on Windows.

## Offline source checks

| Check | Coverage |
| --- | --- |
| Previous release comparison | All 124 original files from 3.9.0 are accounted for. The comparison includes 29 preference names, 14 actions, 84 Go test names and the existing translation keys. |
| Directory | All 48 entries and the directory UI were retained. The action for opening an onion link now checks the final hop. The address checker validates the checksums of 13 v3 onion entries offline. |
| Desktop resources | The checks cover the English and Spanish baseline strings, 12 views, 58 language choices and 250 region flags. |
| Native policy | Mocked Windows API calls exercise persistent filters, replacement, cleanup, scoped UDP conditions and rejected ports. |
| Packaging | The source ZIP is extracted and compared with the working files. The ZIP is checked for CRC errors and duplicate paths. |

These checks ran on Linux. A Windows build, the new Go tests, Windows Forms, Explorer under UAC, Windows Filtering Platform traffic and setup still need Windows execution. The source archive contains no new compiled binaries.

## Reproduce

Run `Compile.cmd` in the extracted source folder. The Windows build runs the Go checks and tests, compiles the desktop and native code, verifies OnionShare, checks UI resources and launches both executable self-tests. It then packages the portable archive, checks extracted executables and builds the installer. The desktop self-test includes synthetic 1,347-entry lists, automatic group selection, optional filtering, hidden credentials, Base64 import, unsupported options and URL handling. The engine tests exercise the encrypted group vault, VMess and Shadowsocks mapping and Auto with simulated responses. Installer tests exercise in-place upgrade, rollback and refusal to update unsafe or pending sessions. The Go tests check REALITY mapping, chain settings, browser switches and a child-only environment. The desktop self-test sends a fixed marker to the Go executable over the browser channel. It bypasses Explorer and leaves Brave policy settings unchanged.

For a release comparison, run `python tests/compare_source.py PATH_TO_PREVIOUS_SOURCE_ZIP`. Run `python tests/check_directory.py`, `python tests/check_36.py` `python tests/check_37.py` and `python tests/check_38.py` for source checks. For the C simulation, compile `tests/wfp_test.c` with a C11 compiler and run the output.

Optional Windows fixture tests use PRIVACIER_TEST_TUN_ZIP and PRIVACIER_TEST_WINTUN_ZIP for the official tun2socks and Wintun archives. The optional NetSecurity provider test uses PRIVACIER_TEST_NETSECURITY=1 in a disposable Windows environment. The installer build passes its ZIP through PRIVACIER_TEST_ARCHIVE.

## Live Windows checks

- Test Ctrl+V and Clipboard with a controlled mixed profile larger than 4,096 characters. Verify server traffic begins only on Connect. Check real AEAD proxies, with TLS enabled and disabled on VMess. Test a failed first group, fixed and learned exit addresses, cancellation, reconnection and cleanup of temporary listeners. Verify every Tor-first test is chained through Tor.

- Import a local mixed list using the clipboard and file paths. Cancel selection and verify the old profile is unchanged. Try a controlled HTTPS subscription with a direct response and a separate redirect. Verify consent precedes the first request and a redirect never causes a second request.
- Save a valid VLESS TLS profile and repeat with a REALITY profile. Confirm a restart can reopen it under the saving account and that the URI never appears in settings, the process command line or controller logs. Verify rejection of a bad SNI, certificate error, changed archive, occupied port and mismatched exit IPv4.
- Check each of the four routes. Observe outbound connections outside the test host. Confirm first-hop ownership, the remote exit, DNS transport, blocked onion DNS in Xray exit modes and restoration. Terminate each required process in a disposable environment and confirm blocking and recovery. Verify that Tor alone still works without an Xray profile.
- Start Tor, then launch regular Brave and Tor Browser separately from Privacier. Confirm Brave uses the loopback SOCKS5 proxy and the Tor Browser child has TOR_PROVIDER=none. Confirm that no extra Tor process starts. Test the same onion address in Tor Browser and the Firefox shortcut. Check fallback when Tor Browser is missing and after loading either saved legacy Brave selection.
- Start a private OnionShare chat, test the standard desktop relay when linked token creation is denied and verify that a different session, different executable or administrative worker cannot take its place. Confirm Stop revokes the service and closes the worker.
- Try all six service presets with a chosen browser and a specific player. Verify the displayed domains, DNS cache absence, a domain outside the service suffix, cancellation and independent persistence of the two profiles.

- Open the dashboard from the desktop, approve UAC and connect. Test each installed browser tile and an onion link from the directory. Confirm a standard user process, a temporary profile and an independent Tor check. Check that the regular Brave tile opens without a native Tor window. Check an unavailable browser and a restricted policy.
- Use a controlled public UDP server and two different test executables. Verify that the selected program reaches only the approved port and the other executable remains blocked. Repeat with a hostname. Check that a shared address does not open TCP through the physical adapter. Test Off, another profile, a missing application, a DNS failure and a changed server IP.
- Check traffic from outside the test machine during connection, failure, an emergency block and restoration. Test the original Automatic mode, scoped Automatic and the three alert modes. Check DNS, IPv6, routes and firewall rules after normal and interrupted sessions.
- Test an onion website and a private OnionShare session from a second Tor client. Stop one independently of the other. Check file transfers, chat and session cleanup. Test bridges and relay mode separately.
- Install and uninstall on a clean Windows machine. Verify optional shortcuts, pending recovery and retention of modified data. Install over a registered 3.9.0 copy under the same account. Confirm the original path, updated registry version and shortcuts, settings, working saved profile, Tor state and protected backup. Repeat a same-version installation. Test an unknown folder, changed uninstaller and active lock. Check rollback and uninstall from the upgraded installation.

## Theme and onion link checks on Windows

- Run the normal Compile.cmd build. Test 100%, 125% and 150% scaling, then a narrow window. Visit the twelve views, including the OnionShare and network subtabs. Switch between English, Spanish and a right-to-left language.
- Compare disconnected, connected, retrying and locked states. Labels and hints should stay legible. While connected, route settings must remain disabled. The selected language and country should retain their flags. Check combo arrows, focused fields, wrapped switch labels, warnings, button states, menus and the masked server profile while locked.
- Verify keyboard and pointer operation of the drop-downs and switches. Enter a custom UDP target to exercise the editable combo. Confirm profile import from the clipboard, filtering, horizontal scrolling and cancellation.
- In a verified Tor session, copy a trusted v3 onion link from Brave. Use the clipboard button and cancel the confirmation once. Enable Ctrl+Alt+O and repeat. Check the target and confirm. Verify the selected browser uses the local SOCKS5 service and that no extra Tor process starts. Test an invalid address and a clipboard busy error. Verify the shortcut is released on disconnect, recheck, lockdown and exit.
- The clipboard action must stay unavailable on a direct Xray exit and in relay mode. The offline palette and wiring checks are in tests/test_theme.py.

## Visual and file safety checks

Compile.cmd runs the theme and file handling checks using the bundled Python environment. The theme checks measure foreground and background combinations, including disabled controls. On Windows, verify all views before and after connection, at 100% and 150% scaling. Check the new shield on the sidebar, taskbar and installer. Inspect dropdowns, keyboard focus, switch positions, selected flags and long labels in the two baseline languages.

The Go tests cover confined reads and extraction, including existing destination files. The Python tests exercise the package builder, multipart validation with both Waitress buffers, and a local request through the bundled OnionShare request class. Link tests may be skipped if the filesystem or Windows permissions prevent creating the fixture. For a manual check use disposable folders. Verify an ordinary file is served, a link is refused, and consecutive receptions create separate folders. Do not let other users or applications modify a live publishing, staging or receiving folder.

## Brave verification on Windows

In a verified Tor or Xray → Tor session, use the Brave tile, a directory link, and a complete v3 URL with a path and query. Check that the Brave process has a new user-data directory, the local SOCKS5 flag and no built-in Tor window. Verify the folder has tor.tor_disabled in Local State. Separately record whether the original main document, a same-origin image and a script load. A loaded main document does not establish subresource support. Check that both legacy choices still open Brave and an explicit Brave choice never starts another browser.

Try the same address with Brave Reader. Expect a fresh random localhost address for each window. Check the document and relative links against the selected site. A failed HTTPS certificate, a cross-origin redirect, any form entry or attempted script execution must never cause direct browsing. Close Brave and check the local reader exits. Repeat with a disconnect. In Xray exit modes and during rechecking all onion actions must be unavailable. The automated reader tests use a local substitute SOCKS server and no public connections. They do not run Brave.

## Windows system DNS and onion services

Use a disposable Windows x64 machine. Run `Compile.cmd` for the offline tests, which include simulated NRPT cmdlets, device-name rejection before archive writes, TCP and UDP queries, and a loopback SOCKS server for the real curl executable. The following live checks need a connected session.

1. Record the original adapter DNS servers, `Get-DnsClientNrptRule`, `Get-DnsClientNrptPolicy -Effective` and any existing curl configuration. Open PowerShell before connecting. On a clean test account, enable **Use Tor in curl.exe**, save and connect with Tor. Repeat with Xray → Tor.
2. Run the following in that same shell. Substitute another known live v3 service if necessary. The first two lookups should return an IPv4 address in `198.19.0.0/16`. The web requests should reach the service using its hostname. A redirect counts as an HTTP response. Check any HTTP error separately from a DNS failure.

```powershell
$site = '2gzyxa5ihm7nsggfxnu52rck2vv4rvmdlkiu3zzui5du4xyclen53wid.onion'
Resolve-DnsName -Name $site -Type A -DnsOnly
[System.Net.Dns]::GetHostAddresses($site)
Invoke-WebRequest -UseBasicParsing -Uri "http://$site/" -TimeoutSec 90
curl.exe --max-time 90 "http://$site/"
```

3. Verify that every active IPv4 adapter uses the loopback DNS target, the session adds no root NRPT rule for a Tor exit and the virtual route belongs to the tunnel. Verify the existing root rule path separately with Xray exits. Check externally for unintended DNS traffic. Test an unavailable service separately. For Xray and Tor → Xray, confirm a local negative answer, no onion request to the DNS provider and no Privacier curl config.
4. Disconnect normally and compare the DNS settings, routes and curl file against the original state. Repeat with interrupted recovery using the same account. With a pre-existing curl configuration, confirm it stays byte-for-byte unchanged. With a pre-existing NRPT rule, verify that connection is refused and the existing rule remains untouched.
5. While disconnected, verify all 27 program shortcuts without launching the programs. Select an installed application and locate one in a custom directory. Cancel the destination review and confirm that no UDP exception was added. Confirm a single rule, save and verify that the other profiles retain their own selections.

## Directory, languages and resolution

- Inspect all 48 directory logos at 100% and 150% scaling and switch between Spanish and an RTL language. Confirm the country, the language names, the search margins and the anti-censorship heading change without duplicating controls.
- Compare the local DNS and Windows checks in Diagnostics. A local failure, a different virtual IP or no answer from Windows must not report success. Disconnect to clear the result. Repeat with a new session.
- Test directory launch and clipboard import through Automatic and each explicitly selected browser. Confirm that a Tor exit is required for onion names, the verified session is reused, and no second Tor is started. Test Brave Reader separately from direct navigation.
- If PRIVACIER_TEST_TOR points to a local Tor executable, the optional offline controller test also exercises virtual mapping with networking disabled.

## Existing browser regression test on Windows

1. Before connecting, open Chrome and Edge normally and keep their windows and a PowerShell terminal open. Record the existing NRPT policy and DNS servers. Leave profiles and proxy settings untouched.
2. Connect with Tor. Enter a trusted full v3 URL directly into each existing window. Do not use the Privacier launcher or copy shortcut. Confirm a page response for the original origin, with no new profile. Check the existing terminal using the system resolver test above.
3. Repeat with Xray → Tor and a different, uncached name. Compare the .onion A counter in Diagnostics before and after. Record separately if a browser policy blocks navigation before DNS or an application has its own encrypted resolver. Do not mark the browser as passing from a DNS answer alone.
4. Test the Windows default browser option separately. Opening a directory URL with that option must not create a temporary profile. Explicit SOCKS5 profile choices must remain isolated.
5. Disconnect and verify adapter restoration, absence of the virtual route and no residual policy. Repeat after a simulated interrupted old session with its owned root NRPT rule.
