# Privacier 3.7.0 verification

The user confirmed a Tor connection and destination isolation in 3.6.0. The reported browser launch error occurred with that connection already active. The new release changes browser startup and adds scoped UDP routing.

## Offline source checks

| Check | Coverage |
| --- | --- |
| Previous release comparison | The 104 source files from 3.6.0 are accounted for, including renamed guides and scripts. The comparison covers 25 existing preferences, 14 actions, 71 Go test names and translation keys. |
| Directory | All 48 entries and the directory UI were retained. The address checker validates the checksums of 13 v3 onion entries offline. |
| Desktop resources | The checks cover the English and Spanish baseline strings, 12 views, 58 language choices and 250 region flags. |
| Native policy | Mocked Windows API calls exercise persistent filters, replacement, cleanup, scoped UDP conditions and rejected ports. |
| Packaging | The source ZIP is extracted and compared with the working files. A separate packaging check uses files from an older Windows distribution. |

These checks ran on Linux. A Windows build, the new Go tests, Windows Forms, Explorer under UAC, Windows Filtering Platform traffic and setup still need Windows execution. The source archive contains no new compiled binaries.

## Reproduce

Run `Compile.cmd` in the extracted source folder. The Windows build runs the Go checks and tests, compiles the desktop and native code, verifies OnionShare, checks UI resources and launches both executable self-tests. It then packages the portable archive, checks extracted executables and builds the installer. The desktop self-test sends a fixed marker to the Go executable over the browser channel. It bypasses Explorer and leaves Brave policy settings unchanged.

For a release comparison, run `python tests/compare_source.py PATH_TO_PREVIOUS_SOURCE_ZIP`. Run `python tests/check_directory.py`, `python tests/check_36.py` and `python tests/check_37.py` for source checks. For the C simulation, compile `tests/wfp_test.c` with a C11 compiler and run the output.

Optional Windows fixture tests use PRIVACIER_TEST_TUN_ZIP and PRIVACIER_TEST_WINTUN_ZIP for the official tun2socks and Wintun archives. The optional NetSecurity provider test uses PRIVACIER_TEST_NETSECURITY=1 in a disposable Windows environment. The installer build passes its ZIP through PRIVACIER_TEST_ARCHIVE.

## Live Windows checks

- Open the dashboard from the desktop, approve UAC and connect. Test each installed browser tile and an onion link from the directory. Confirm a standard user process, a temporary profile and an independent Tor check. Test Brave Tor separately from ordinary Brave. Check an unavailable browser and a restricted policy.
- Use a controlled public UDP server and two different test executables. Verify that the selected program reaches only the approved port and the other executable remains blocked. Repeat with a hostname. Check that a shared address does not open TCP through the physical adapter. Test Off, another profile, a missing application, a DNS failure and a changed server IP.
- Check traffic from outside the test machine during connection, failure, an emergency block and restoration. Test the original Automatic mode, scoped Automatic and the three alert modes. Check DNS, IPv6, routes and firewall rules after normal and interrupted sessions.
- Test an onion website and a private OnionShare session from a second Tor client. Stop one independently of the other. Check file transfers, chat and session cleanup. Test bridges and relay mode separately.
- Install and uninstall on a clean Windows machine. Verify optional shortcuts, pending recovery and retention of modified data. Confirm that the installer refuses an occupied directory.
