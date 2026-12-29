# Build Privacier for Windows x64

Extract the complete source ZIP to a writable folder. If applying an update patch, overwrite the matching source files in your current project. In that folder, double-click **Compile.cmd** or run it from Command Prompt.

```bat
Compile.cmd
```

Install [Go 1.25.12 or newer](https://go.dev/dl/), the [.NET 8 SDK](https://dotnet.microsoft.com/download/dotnet/8.0) and [NSIS 3.11 or newer](https://nsis.sourceforge.io/Download) first. The script reuses installed tools. If the Visual Studio x64 C++ toolchain or Windows SDK is missing, it downloads the Microsoft Build Tools 2022 installer, checks the Microsoft signature and requests elevation for installation. Build from a normal terminal. The script opens the output directory on success.

The build needs Internet access for runtime packs and the pinned OnionShare dependencies. The embedded Python runtime remains private to the application. A system Python installation is unnecessary.

The full build creates `dist\Privacier\Privacier.exe`, `dist\Privacier-Windows-x64.zip`, `dist\Privacier-Setup-x64.exe` and the two archive and installer checksums. Keep the complete portable directory together. The installer includes the verified portable ZIP. Set MAKENSIS to the compiler's full path if installed in a custom location.

## If the build stops

Run **Compile.cmd** again in the same source directory. Keep the partial `dist` folder. The script checks the native files and OnionShare inputs, then tests the worker before reusing them. This also works if the resource checks stopped the build before `tsc-engine.exe` existed. The Auto test accepts the spacing produced by Go formatting while checking the order of network protection and profile selection.

Each run repeats Go checks, publishes the desktop, checks resources, builds the engine and tests both executables. It verifies the portable ZIP before creating the installer. Keep personal portable installations separate from the build directory.

The desktop publisher uses a new temporary folder for each attempt. Privacier checks the new executable and its resource files before moving the previous output. It keeps the old build under a dated name in `dist`, even if the last publish stopped halfway. An occupied executable or an unrecognized directory stays in place. In that case the final Ready message points to `dist\Privacier-new-…`. The ZIP and installer keep their usual paths and use the new files.

If the extracted desktop timed out, the next run checks the previous archive checksum and compares all files against the portable output before reusing the native components and OnionShare. It rebuilds both executables and the ZIP. Keep the previous ZIP, checksum and archive.log in dist for that check.

## Loopback DNS checks in DNS 6

The engine test asks Windows to allocate TCP and UDP ports independently on loopback. It sends a UDP query and two DNS messages on a single TCP connection to the actual bound addresses. Both transports must return the expected upstream response. A blocked listener still fails the test. The installed DNS server continues to require both TCP and UDP on 127.0.0.1 port 53.

## Desktop checks

The desktop test runs a WinForms repaint check before building the dashboard. It uses native controls on a hidden form for the closed picker, editable dropdown, search hint and masked text. The test covers enabled and locked states, both layout directions and a caller-owned drawing surface. Both the local desktop test and the extracted copy run it. A failure appears in the corresponding desktop or archive log.

Before packaging, the full desktop test renders all 58 language choices. The launcher follows the log file while waiting for the process and stops a stalled local test after 15 minutes. The packager compares each ZIP member with the original file. The engine then extracts the archive and verifies its contents before launching either executable.

The extracted desktop runs a startup check. It reads the language list and shipped catalogs, renders English, Arabic and Spanish, and runs the view, profile import, route, browser, native export, IPC and donation checks. The installed updater uses the same startup check. Both desktop test modes dispose the dashboard and flush diagnostics before explicitly exiting the test process.

The extracted desktop still has ten minutes and the extracted engine has two minutes. Installed update checks keep their two-minute limit per executable. A timeout or any nonzero exit stops the build. A passing archive shows `ZIP: Privacier.exe passed` with `exit code 0` before installer creation. Logs are in `dist\desktop.log` and `dist\archive.log`. Compare the process start, first desktop message and exit request timestamps to locate a delay.

Xray-core downloads on first use of an Xray route. An optional offline config test in the Go suite runs against a trusted executable when PRIVACIER_TEST_XRAY is set. Set PRIVACIER_TEST_XRAY_ZIP to a local copy of the pinned archive to exercise extraction.

## Troubleshooting

- **2147942512 or 0x80070070** means the installer ran out of space. Check the system, installation and temporary drives.
- **Restart required** means the installer requested a reboot. Restart Windows and rerun Compile.cmd.
- **GenerateBundle** I/O errors can trigger up to three retries with new output paths. A persistent failure leaves the previous output intact. Check the first error and available space on the build drive.
- **Portable user data** means that the output may contain live state. Keep it separate and build from a clean source copy.
- **Build stopped** means a check failed. Review the first error and the relevant log in dist. The logs are engine.log, desktop.log and archive.log.
- **A portable ZIP failed verification** means the build stopped before packaging the installer. The project packager uses normalized paths and verifies every entry. Preserve the diagnostic and avoid recompressing the folder manually.

The manual GitHub Actions workflow under .github/workflows/windows.yml runs the same Windows build and stores its outputs as a build artifact. It does not publish a release.
