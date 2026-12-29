"""Offline regressions for interrupted and locked desktop publications."""
from pathlib import Path
import os
import runpy
import shutil
import subprocess
import sys
import tempfile
import unittest
import zipfile

ROOT = Path(__file__).resolve().parents[1]
publish = runpy.run_path(str(ROOT/'tools/publish_desktop.py'))['publish']
portable = runpy.run_path(str(ROOT/'tools/portable.py'))
STAGE = 'Privacier-new-12345-678'
DESKTOP = ('Privacier.exe', 'data/directory.json', 'locales/languages.json')


def desktop(out):
    for name in DESKTOP:
        (out/name).parent.mkdir(exist_ok=True, parents=True)
        (out/name).write_bytes(b'new')


class PublishTests(unittest.TestCase):
    def setUp(self):
        work = tempfile.TemporaryDirectory(prefix='New folder (4) ')
        self.addCleanup(work.cleanup)
        self.root = Path(work.name)/'Tor vpn'/'Privacier3.8.0'
        self.dist = self.root/'dist'
        self.previous = self.dist/'Privacier'
        self.previous.mkdir(parents=True)
        self.stage = self.dist/STAGE
        self.seen = []
        self.pause = []
        desktop(self.root/'desktop')
        (self.previous/'Privacier.exe').write_bytes(b'old')

    def attempt(self, fn, reuse=False):
        def runner(command, root):
            self.assertEqual(root, self.root)
            self.assertEqual(command[:-1], ['dotnet','publish','-o'])
            folder = Path(command[-1])
            self.assertEqual(folder.parent, self.dist)
            self.assertNotIn(folder, [self.previous, *self.seen])
            self.assertEqual(list(folder.iterdir()), [])
            self.seen.append(folder)
            return fn(folder)
        return publish(self.root, STAGE, reuse, ['dotnet','publish'], runner, self.pause.append)

    def test_retries_bundle_failure_in_clean_output(self):
        def build(out):
            if len(self.seen)==1:
                (out/'Privacier.exe').write_bytes(b'')
                return 1, b'error MSB4018: The "GenerateBundle" task failed. System.IO.IOException: file in use'
            desktop(out)
            return 0,b''
        self.assertEqual(self.attempt(build),0)
        self.assertEqual(self.pause,[1])
        self.assertEqual((self.previous/'Privacier.exe').read_bytes(),b'old')
        self.assertEqual((self.stage/'Privacier.exe').read_bytes(),b'new')
        self.assertFalse(any(p.exists() for p in self.seen))

    def test_never_retries_compiler_error(self):
        self.assertEqual(self.attempt(lambda folder:(7,b'error CS0111')),7)
        self.assertEqual(len(self.seen),1)
        self.assertFalse(self.stage.exists())
        self.assertEqual((self.previous/'Privacier.exe').read_bytes(),b'old')

    def test_bounded_retries(self):
        self.assertEqual(self.attempt(lambda folder:(1,b'0x80070020')),1)
        self.assertEqual(len(self.seen),4)
        self.assertEqual(self.pause,[1,2,4])
        self.assertEqual(list(self.dist.iterdir()),[self.previous])

    def test_incomplete_new_output_preserves_old(self):
        for name in DESKTOP:
            def missing(out):
                desktop(out)
                (out/name).unlink()
                return 0,b''
            with self.subTest(member=name), self.assertRaises(ValueError):
                self.attempt(missing)
            self.assertFalse(self.stage.exists())
            self.assertEqual((self.previous/'Privacier.exe').read_bytes(),b'old')

    def test_subprocess_and_spaces(self):
        code = ("import pathlib,sys; d=pathlib.Path(sys.argv[-1]); "
                "[(d/file).parent.mkdir(parents=True,exist_ok=True) for file in "+repr(DESKTOP)+"];"
                "[(d/file).write_bytes(b'new') for file in "+repr(DESKTOP)+"]")
        self.assertEqual(publish(self.root, STAGE, False, [sys.executable,'-I','-B','-c',code]),0)
        self.assertEqual((self.stage/'Privacier.exe').read_bytes(), b'new')

    def test_portable_uses_fallback_only(self):
        desktop(self.stage)
        for name in ('tsc-engine.exe','privacier-wfp.dll','Privacier-Recovery.exe','version.txt',
                     'onionshare/python.exe','onionshare/worker.py','onionshare/path_policy.py','onionshare/brave_reader.py'):
            (self.stage/name).parent.mkdir(exist_ok=True)
            (self.stage/name).write_bytes(b'ok')
        (self.previous/'unrelated.txt').write_bytes(b'keep')
        portable['pack'](self.dist,STAGE)
        with zipfile.ZipFile(self.dist/'Privacier-Windows-x64.zip') as z:
            self.assertEqual(z.read('Privacier.exe'),b'new')
            self.assertNotIn('unrelated.txt',z.namelist())
        self.assertEqual((self.previous/'unrelated.txt').read_bytes(),b'keep')

    def test_reject_arbitrary_output_or_collision(self):
        for name in ['../out','Privacier-new-1-1/../x',r'C:\User','',r'Privacier-new-1-2\file']:
            with self.assertRaises(ValueError):
                publish(self.root, name, False, [])
            with self.assertRaises(ValueError):
                portable['application'](self.dist, name)
        self.stage.mkdir()
        with self.assertRaises(FileExistsError):
            publish(self.root,STAGE,False,[])
        self.assertTrue(self.stage.is_dir())

    def test_reuse_selective(self):
        desktop(self.previous)
        runtime = runpy.run_path(str(ROOT/'tools/resume.py'))
        for name in ['build.cmd','desktop.cpp','wfp.c']:
            (self.root/'native').mkdir(exist_ok=True)
            (self.root/'native'/name).write_bytes(b'source')
        for path in [self.previous/n for n in runtime['NATIVE']] + [
            self.previous/'onionshare/packages/onionshare_cli/web/web.py',
            self.previous/'onionshare/packages/onionshare_cli/resources/wordlist.txt',
            self.previous/'onionshare/packages/stem/control.py',
            self.previous/'tsc-engine.exe',self.previous/'extraneous.bin']:
            path.parent.mkdir(exist_ok=True,parents=True)
            path.write_bytes(b'previous')
        for src,names in [(self.root/'onionshare',runtime['COPIED']),
                          (self.dist/'onionshare-build-python',runtime['PYTHON'])]:
            src.mkdir()
            for name in names:
                (src/name).write_bytes(b'fixture')
                (self.previous/'onionshare'/name).write_bytes(b'fixture')
        def build(out):
            desktop(out)
            return 0,b''
        self.assertEqual(self.attempt(build,True),0)
        self.assertTrue((self.stage/'onionshare/worker.py').is_file())
        self.assertTrue((self.stage/'privacier-wfp.dll').is_file())
        self.assertFalse((self.stage/'tsc-engine.exe').exists())
        self.assertFalse((self.stage/'extraneous.bin').exists())

    def test_release_commands_follow_selection(self):
        code=(ROOT/'Build.cmd').read_text()
        rest=code.split('set "app=dist\\%PRIVACIER_BUILD_APP%"',1)[1]
        self.assertNotIn('dist\\Privacier\\',rest)
        self.assertIn('call native\\build.cmd "%PRIVACIER_BUILD_APP%"',rest)
        self.assertIn('-AppName "%PRIVACIER_BUILD_APP%"',rest)
        self.assertIn('..\\%app%\\tsc-engine.exe',rest)
        self.assertIn('if "%activateResult%"=="20"',code)
        self.assertNotIn('-o dist\\Privacier',code)
        self.assertNotIn('Unrecognized build directory', (ROOT/'tools/SavePreviousBuild.ps1').read_text())

    @unittest.skipUnless(os.name=='nt' or shutil.which('pwsh'),'PowerShell is unavailable')
    def test_windows_activation(self):
        script = self.root/'tools/SavePreviousBuild.ps1'
        script.parent.mkdir()
        shutil.copyfile(ROOT/'tools/SavePreviousBuild.ps1',script)
        cmd=['powershell.exe' if os.name=='nt' else 'pwsh','-NoProfile','-NonInteractive',
             '-ExecutionPolicy','Bypass','-File',str(script),'-Stage',STAGE]
        def activate():
            return subprocess.run(cmd, capture_output=True, timeout=25)
        (self.previous/'Privacier.exe').write_bytes(b'')
        desktop(self.stage)
        result=activate()
        self.assertEqual(result.returncode,0,result.stderr)
        self.assertEqual((self.previous/'Privacier.exe').read_bytes(), b'new')
        saved,=self.dist.glob('Privacier-build-*')
        self.assertEqual((saved/'Privacier.exe').read_bytes(), b'')
        desktop(self.stage)
        (self.previous/'settings.json').write_bytes(b'owner')
        self.assertNotIn(activate().returncode,[0,20])
        self.assertEqual((self.previous/'settings.json').read_bytes(), b'owner')
        (self.previous/'settings.json').unlink()
        (self.stage/'Privacier.exe').unlink()
        self.assertNotIn(activate().returncode,[0,20])
        self.assertEqual((self.previous/'Privacier.exe').read_bytes(), b'new')
        desktop(self.stage)
        if os.name == 'nt':
            with (self.previous/'Privacier.exe').open('rb') as busy:
                self.assertEqual(activate().returncode, 20)
                self.assertEqual(busy.read(), b'new')
            self.assertTrue(self.stage.is_dir())
        self.previous.rename(self.dist/'already-preserved')
        self.previous.mkdir()
        (self.previous/'other.txt').write_bytes(b'keep')
        self.assertEqual(activate().returncode,20)
        self.assertEqual((self.previous/'other.txt').read_bytes(), b'keep')
        self.assertTrue(self.stage.is_dir())


if __name__=='__main__':
    unittest.main(verbosity=2)
