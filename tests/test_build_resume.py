"""Offline regression tests. Use Python 3.10+ from the source directory."""
from pathlib import Path
import runpy
import sys
from hashlib import sha256
import os
import tempfile
import unittest

ROOT = Path(__file__).resolve().parents[1]
portable_module = runpy.run_path(str(ROOT/'tools/portable.py'))
pack = portable_module['pack']
run_logged = portable_module['run_logged']
prepare = runpy.run_path(str(ROOT/'tools/resume.py'))['prepare']


class AutoOrder(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        cls.source = (ROOT/'engine/session.go').read_text('utf-8')
        cls.verify = staticmethod(runpy.run_path(str(ROOT/'tests/check_38.py'))['check_auto_order'])

    def test_formatting(self):
        for separator in (',', ', ', ',\n\t', ', /* comment */ '):
            source = self.source.replace('ctx, candidates', 'ctx,candidates')
            source = source.replace('ctx,candidates', 'ctx'+separator+'candidates')
            source = source.replace('Guid, nil', 'Guid'+separator+'nil')
            self.verify(source.replace('\n', '\r\n'))

    def test_invalid_profiles_or_order(self):
        source = self.source.replace('ctx, candidates', 'ctx,candidates')
        call = 's.connectProfile(ctx,candidates)'
        permit = 'permitTor(s.snapshot.Physical.Guid, nil)'
        self.assertEqual(source.count(call), 2)
        self.assertIn(permit, source)
        for bad in (
            source.replace(call, 'other(ctx, candidates) /* '+call+' */', 1),
            source.replace(call, 's.connectProfile(ctx, other)', 1),
            source.replace(call, call+'; '+call, 1),
            source.replace(permit, 'other()', 1)+'\n// '+permit,
            source.replace(permit, 'other("'+permit+'")', 1),
            source.replace(permit, 'other()', 1).replace(call, call+'; '+permit, 1),
            source.replace('waitLocalProxy(', 'other(', 1),
        ):
            with self.assertRaisesRegex(ValueError, 'Auto order'):
                self.verify(bad)


class PartialBuild(unittest.TestCase):
    def setUp(self):
        folder = tempfile.TemporaryDirectory(prefix='New folder (4) ')
        self.addCleanup(folder.cleanup)
        self.root = Path(folder.name)/'Tor vpn'/'Privacier3.8.0'
        self.app = self.root/'dist/Privacier'
        self.boot = self.root/'dist/onionshare-build-python'
        for name in ('build.cmd','desktop.cpp','wfp.c'):
            self.put(self.root/'native'/name)
        for name in ('Privacier.exe','privacier-wfp.dll','Privacier-Recovery.exe',
                     'onionshare/packages/onionshare_cli/web/web.py',
                     'onionshare/packages/onionshare_cli/resources/wordlist.txt',
                     'onionshare/packages/stem/control.py',
                     'data/directory.json','locales/languages.json'):
            self.put(self.app/name)
        for name in ('worker.py','path_policy.py', 'brave_reader.py','runtime.lock.json','package.py','COPYING.txt','NOTICE.md'):
            self.put(self.root/'onionshare'/name)
            self.put(self.app/'onionshare'/name)
        for name in ('python.exe','python313.dll','python313.zip'):
            self.put(self.boot/name)
            self.put(self.app/'onionshare'/name)

    def put(self, path):
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(b'fixture')

    def test_first_build(self):
        self.assertEqual(prepare(self.root/'empty'), 10)

    def test_resource_failure(self):
        self.assertFalse((self.app/'tsc-engine.exe').exists())
        self.assertEqual(prepare(self.root), 0)
        self.assertFalse((self.app/'tsc-engine.exe').exists())

    def test_existing_engine_is_not_executed(self):
        self.put(self.app/'tsc-engine.exe')
        self.assertEqual(prepare(self.root), 0)
        self.assertEqual((self.app/'tsc-engine.exe').read_bytes(), b'fixture')

    def test_previous_output(self):
        for name in ('version.txt','startup.log'):
            self.put(self.app/name)
            self.assertEqual(prepare(self.root), 10)
            self.assertEqual((self.app/name).read_bytes(), b'fixture')
            (self.app/name).unlink()

    def test_user_state(self):
        for name in ('settings.json','snapshot.json','tor-data','tor-node-data','Privacier.install','logs'):
            self.put(self.app/name)
            with self.assertRaisesRegex(SystemExit, 'application state'):
                prepare(self.root)
            self.assertEqual((self.app/name).read_bytes(), b'fixture')
            (self.app/name).unlink()

    def test_incomplete(self):
        for name in ('onionshare/python.exe','onionshare/package.py','onionshare/path_policy.py','onionshare/brave_reader.py','privacier-wfp.dll'):
            file = self.app/name
            file.unlink()
            self.assertEqual(prepare(self.root), 10)
            self.put(file)

    def test_stale(self):
        for file in [self.root/'onionshare/worker.py', self.boot/'python313.dll', self.root/'onionshare/runtime.lock.json']:
            file.write_bytes(b'previous version')
            self.assertEqual(prepare(self.root), 10)
            self.put(file)
        future = (self.app/'privacier-wfp.dll').stat().st_mtime + 3600
        os.utime(self.root/'native/wfp.c',(future,future))
        self.assertEqual(prepare(self.root), 10)

    def test_link_rejected(self):
        try:
            (self.app/'tsc-engine.exe').symlink_to(self.app/'Privacier.exe')
        except OSError as error:
            self.skipTest(str(error))
        with self.assertRaisesRegex(SystemExit, 'linked build path'):
            prepare(self.root)

    def packed_fixture(self):
        self.put(self.app/'tsc-engine.exe')
        (self.app/'version.txt').write_bytes(b'3.10.0\r\n')
        log = self.app.parent/'archive.log'
        log.write_bytes(b'ZIP: Privacier.exe failed startup test: context deadline exceeded\r\n')
        pack(self.app.parent)
        return self.app.parent/'Privacier-Windows-x64.zip'

    def test_timed_out_package(self):
        package = self.packed_fixture()
        before = package.read_bytes()
        self.assertEqual(prepare(self.root), 0)
        self.assertEqual(before, package.read_bytes())
        (self.app.parent/'archive.log').write_bytes(b'ZIP: Privacier.exe failed startup test: context deadline exceeded after 10m0s\r\n')
        self.assertEqual(prepare(self.root), 0)

    def test_completed_or_other_failure(self):
        self.packed_fixture()
        for error in (b'', b'ZIP: Privacier.exe passed', b'ZIP: release version mismatch'):
            (self.app.parent/'archive.log').write_bytes(error)
            self.assertEqual(prepare(self.root), 10)

    def test_changed_portable_output(self):
        package = self.packed_fixture()
        before = package.read_bytes()
        self.put(self.app/'added.dll')
        self.assertEqual(prepare(self.root), 10)
        (self.app/'added.dll').unlink()
        (self.app/'Privacier.exe').write_bytes(b'changed')
        self.assertEqual(prepare(self.root), 10)
        self.assertEqual(package.read_bytes(), before)

    def test_invalid_archive_or_checksum(self):
        package = self.packed_fixture()
        checksum = package.with_suffix('.zip.sha256')
        valid = checksum.read_bytes()
        checksum.write_bytes(b'0'*64)
        self.assertEqual(prepare(self.root), 10)
        checksum.write_bytes(valid)
        package.write_bytes(b'corrupt')
        self.assertEqual(prepare(self.root), 10)
        checksum.write_bytes(sha256(b'corrupt').hexdigest().encode('ascii'))
        self.assertEqual(prepare(self.root), 10)
        self.assertEqual(package.read_bytes(), b'corrupt')

    def test_desktop_output_and_exit_status(self):
        path = self.root/'run.log'
        for code in (0, 1, 17):
            script = 'import sys; print("Desktop stage",file=sys.stderr);sys.exit('+str(code)+')'
            self.assertEqual(run_logged([sys.executable,'-I','-B','-c', script], path), code)
            self.assertEqual(path.read_text().strip(), 'Desktop stage')

    def test_success_message_cannot_hide_failure(self):
        path = self.root/'run.log'
        script = 'import sys; print("Self-test passed", file=sys.stderr, flush=True); sys.exit(17)'
        code = run_logged([sys.executable, '-I', '-B', '-c', script], path, timeout=15)
        self.assertEqual(code, 17)
        self.assertEqual(path.read_text().strip(), 'Self-test passed')

    def test_stall_after_success_message(self):
        path = self.root/'run.log'
        script = 'import time; print("Self-test passed", flush=True); time.sleep(60)'
        code = run_logged([sys.executable, '-I', '-B', '-c', script], path, timeout=2)
        self.assertEqual(code, 124)
        self.assertIn('Self-test passed', path.read_text())
        self.assertIn('timed out', path.read_text())

    def test_archive_checks(self):
        portable = (ROOT/'tools/portable.py').read_text('utf-8')
        self.assertIn("app/'Privacier.exe'), '--self-test', '--test-progress']", portable)
        self.assertNotIn('--startup-only', portable)
        self.assertIn("app/'tsc-engine.exe'), '--verify-archive', str(package)", portable)
        release = (ROOT/'engine/releases.go').read_text('utf-8')
        verify = release[release.index('func verifyPackage('):]
        self.assertLess(verify.index('verifyExtracted('), verify.index('validateApp('))
        self.assertIn('checkAppProcess(folder, desktop, archive, true)', release)
        self.assertIn('checkAppProcess(folder, engine, archive, false)', release)
        ui = (ROOT/'desktop/Program.cs').read_text('utf-8')
        for expected in ('foreach (var language in labels.Keys)', 'form.Render(', 'form.TestTorViews();',
                         'BrowserLauncher.CheckBuild();', 'Report("Desktop checks complete");'):
            self.assertIn(expected, ui)
        self.assertIn('DesktopSelfTest(args.Contains("--startup-only"), progress)', ui)
        self.assertIn('cmd.Wait()', release)
        self.assertIn('args = append(args, "--startup-only")', release)
        self.assertNotIn('Self-test passed', release)
        self.assertLess(ui.index('Report("Disposing dashboard")'), ui.index('Environment.Exit(status)'))
        self.assertLess(ui.index('Console.Error.Flush()'), ui.index('Environment.Exit(status)'))
        self.assertLess(ui.index('Environment.Exit(status)'), ui.index('Application.Run('))

    def test_build_entry(self):
        entry = (ROOT/'Compile.cmd').read_text('utf-8').split('exit /b 0')[0].lower()
        build = (ROOT/'Build.cmd').read_text('utf-8').lower()
        self.assertIn('call ".\\build.cmd" --prepare', entry)
        self.assertNotIn('resume.cmd', entry + build)
        self.assertNotIn('--resume-desktop', entry + build)
        checks = ['go test -count=1', 'tools\\resume.py', 'worker.py --self-test',
                  'set "reuse=1"', 'goto publish_desktop', ':fresh', 'native\\prepare.ps1',
                  'onionshare\\build.ps1" -bootstraponly', ':publish_desktop', 'tools\\publish_desktop.py',
                  'dotnet publish', 'savepreviousbuild.ps1', 'set "privacier_build_app=%stage%"',
                  'if defined reuse goto check_resources', 'native\\build.cmd', 'onionshare\\build.ps1" -assembleonly',
                  ':check_resources', 'tests\\check_38.py', 'go build -trimpath', 'tsc-engine.exe" --self-test',
                  'tools\\portable.py --test-desktop', 'tools\\portable.py\n', 'tools\\portable.py --verify-archive',
                  'build-installer.cmd']
        positions = [build.index(k) for k in checks]
        self.assertEqual(positions, sorted(positions))


if __name__ == '__main__':
    unittest.main()
