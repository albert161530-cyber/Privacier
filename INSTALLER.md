# Windows installation

Run **Privacier-Setup-x64.exe** on Windows 10 or 11 x64. The installer includes the desktop, networking engine, OnionShare, private Python runtime, .NET runtime and recovery tool. The portable ZIP contains the same application. Choose either format.

1. Disconnect and close previous copies. Restore any active lock from the copy that owns it.
2. For an installed version, uninstall it before installing again. The wizard preserves an existing installation and refuses to overwrite its directory.
3. Run the installer and approve elevation. The program goes in the 64-bit Program Files directory. The wizard adds Start menu shortcuts and offers an optional desktop shortcut.
4. Open Privacier from the desktop or Start menu. The first connection downloads missing network components. Settings from a portable copy remain in its own folder.

The installer verifies the archive and files against the build manifest. Local builds are unsigned. The checksum lets you compare files with a trusted copy.

## Uninstall

If you changed a local Brave policy and want to reverse it, use Undo in Browsers first. Disconnect Privacier and close the dashboard. Choose Privacier in Windows Installed apps or use the Start menu uninstall shortcut.

If recovery is pending, identify the owning installation and finish recovery there. Releasing a block may restore direct Internet access. When the dashboard shows Disconnected, close it and continue.

The uninstaller removes unmodified application files. It preserves changed files, logs, downloaded components and local data in a Privacier.saved-… folder next to the former installation. That folder may contain private information. Review it before sharing or deleting it.
