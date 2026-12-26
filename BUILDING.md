# Build Privacier for Windows x64

Extract the complete source ZIP to a fresh, writable folder. In that folder, double-click **Compile.cmd** or run it from Command Prompt.

```bat
Compile.cmd
```

Install [Go 1.23 or newer](https://go.dev/dl/), the [.NET 8 SDK](https://dotnet.microsoft.com/download/dotnet/8.0) and [NSIS 3.11 or newer](https://nsis.sourceforge.io/Download) first. The script reuses installed tools. If the Visual Studio x64 C++ toolchain or Windows SDK is missing, it downloads the Microsoft Build Tools 2022 installer, checks the Microsoft signature and requests elevation for installation. Build from a normal terminal. The script opens the output directory on success.

The build needs Internet access for runtime packs and the pinned OnionShare dependencies. The embedded Python runtime remains private to the application. A system Python installation is unnecessary.

| Command | Output |
| --- | --- |
| `Compile.cmd` | Check native prerequisites, run the full build and open dist |
| `Resume.cmd` | Rebuild the desktop after an interrupted 3.7.0 desktop test and finish packaging |
| `Build.cmd` | Full build using existing tools |
| `Build.cmd --portable-only` | Application and portable ZIP without NSIS |
| `Build-Installer.cmd` | Recheck and package an existing release ZIP |

The full build creates `dist\Privacier\Privacier.exe`, `dist\Privacier-Windows-x64.zip`, `dist\Privacier-Setup-x64.exe` and the two archive and installer checksums. Keep the complete portable directory together. The installer includes the verified portable ZIP. Set MAKENSIS to the compiler's full path if installed in a custom location.

## Resume after a browser grid test failure

If the original 3.7.0 build stopped during the desktop self-test with `browser launch state`, apply the desktop fix to the same source directory. Keep the partial `dist` and `desktop/obj` folders. Run **Resume.cmd** from that directory. Use **Compile.cmd** for a new build.

Resume checks the existing 3.7.0 engine, reuses the compiled native components, checks the local OnionShare runtime, and republishes the desktop. It runs the resource checks, engine and desktop tests, ZIP verification and installer build. A successful build opens the output directory. Use a clean build after changing any engine, native or OnionShare source files.

## Troubleshooting

- **2147942512 or 0x80070070** means the installer ran out of space. Check the system, installation and temporary drives.
- **Restart required** means the installer requested a reboot. Restart Windows and rerun Compile.cmd.
- **Existing build directory** means the output directory might contain live state. Keep that folder and extract a clean source copy.
- **Build stopped** means a check failed. Review the first error and the relevant log in dist. The logs are engine.log, desktop.log and archive.log.
- **A portable ZIP failed verification** means the build stopped before packaging the installer. The project packager uses normalized paths and verifies every entry. Preserve the diagnostic and avoid recompressing the folder manually.

The manual GitHub Actions workflow under .github/workflows/windows.yml runs the same Windows build and stores its outputs as a build artifact. It does not publish a release.
