# Windows installation

Run **Privacier-Setup-x64.exe** on Windows 10 or 11 x64. The installer includes the desktop, networking engine, OnionShare, private Python runtime, .NET runtime and recovery tool. The portable ZIP contains the same application. Choose either format.

1. Disconnect and close previous copies. Restore any active lock from the copy that owns it.
2. Keep the existing registered installation in place. Run the new setup under the same Windows account so saved credentials remain readable.
3. Run the installer and approve elevation. The program goes in the 64-bit Program Files directory. The wizard adds Start menu shortcuts and offers an optional desktop shortcut.
4. Open Privacier from the desktop or Start menu. The first connection downloads missing network components. Settings from a portable copy remain in its own folder.

The installer verifies the archive and files against the build manifest. Local builds are unsigned. The checksum lets you compare files with a trusted copy.

## In-place updates

Setup checks the registered 64-bit Program Files path, installation receipt, uninstaller hash and required files. A running controller, pending recovery, active guard filters, unrecognized installation or unsafe link in migrated data stops the update. A portable directory does not qualify. Leave it separate.

The installer stages and verifies the new build first. It carries forward settings, the encrypted profile, the tunnel identifier, migration records and Tor client and relay data. It renames the previous installation to a private Privacier.saved-… sibling and activates the new files at the original path. The backup includes private data. Old executable caches, versions, selectors, logs and custom files remain there. Missing network components download on the next connection.

If activation or the version registry write fails, setup attempts to restore the original directory. If Windows blocks that restoration, keep both folders and follow the recovery message. An interrupted update can also leave a backup in Program Files. Avoid starting the saved copy alongside the current one.

## Uninstall

If you changed a local Brave policy and want to reverse it, use Undo in Browsers first. Disconnect Privacier and close the dashboard. Choose Privacier in Windows Installed apps or use the Start menu uninstall shortcut.

If recovery is pending, identify the owning installation and finish recovery there. Releasing a block may restore direct Internet access. When the dashboard shows Disconnected, close it and continue.

The uninstaller removes unmodified application files. It preserves changed files, logs, downloaded components and local data in a Privacier.saved-… folder next to the former installation. That folder may contain private information. Review it before sharing or deleting it.
