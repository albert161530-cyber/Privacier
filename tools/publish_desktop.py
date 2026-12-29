"""Publish the single-file desktop outside the previous portable installation."""
from pathlib import Path
import os
import re
import runpy
import shutil
import subprocess
import sys
import tempfile
import time

ROOT = Path(__file__).resolve().parents[1]
resume = runpy.run_path(str(ROOT/'tools/resume.py'))
check_path = resume['check_path']
STAGE = re.compile(r'Privacier-new-[0-9]{1,5}-[0-9]{1,5}')
RETRIES = (1, 2, 4)


def transient(log):
    # Look at error codes, not the localized Windows sharing-violation text.
    text = log.lower()
    return ((b'msb4018' in text and b'generatebundle' in text and b'ioexception' in text)
            or b'0x80070020' in text or b'0x80070021' in text)


def checked_tree(folder):
    check_path(folder)
    if not folder.is_dir():
        raise ValueError('Expected a directory: '+str(folder))
    for base, dirs, files in os.walk(folder, onerror=resume['raise_error']):
        for name in dirs + files:
            check_path(Path(base)/name)


def validate_desktop(stage, project):
    checked_tree(stage)
    exe = stage/'Privacier.exe'
    if not exe.is_file() or not exe.stat().st_size:
        raise ValueError('Missing or empty Privacier.exe')
    for sub in ('data', 'locales'):
        for source in (project/'desktop'/sub).glob('*.json'):
            target = stage/sub/source.name
            if not target.is_file() or target.read_bytes() != source.read_bytes():
                raise ValueError('Missing or changed desktop resource: '+str(target))
    for name in ('data/directory.json','locales/languages.json'):
        if not (stage/name).is_file() or not (stage/name).stat().st_size:
            raise ValueError('Missing required resource: '+name)


def reuse_runtime(project, stage):
    # Never merge an old desktop, user settings or a previous engine into a build.
    if resume['prepare'](project) != 0:
        raise ValueError('Build inputs changed during publication. Run Compile.cmd again.')
    old = project/'dist/Privacier'
    for name in resume['NATIVE']:
        shutil.copyfile(old/name, stage/name, follow_symlinks=False)
    shutil.copytree(old/'onionshare', stage/'onionshare', symlinks=True)
    checked_tree(stage)


def run_publish(command, root):
    proc = subprocess.Popen(command, cwd=root, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    log = bytearray()
    with proc:
        for line in proc.stdout:
            sys.stdout.buffer.write(line)
            sys.stdout.buffer.flush()
            log.extend(line)
            if len(log) > 262144:
                del log[:-262144]
    return proc.returncode, bytes(log)


def publish(root, name, reuse, command, runner=run_publish, sleep=time.sleep):
    if not STAGE.fullmatch(name):
        raise ValueError('Invalid build directory name')
    dist = root/'dist'
    check_path(dist)
    target = dist/name
    if os.path.lexists(target):
        raise FileExistsError(target)
    for attempt in range(len(RETRIES)+1):
        # A fresh output on every attempt also handles locks on a half-written
        # bundle from an earlier invocation of GenerateBundle.
        tmp = Path(tempfile.mkdtemp(dir=dist, prefix='pub-'))
        try:
            code, log = runner([*command, '-o', str(tmp)], root)
            if not code:
                validate_desktop(tmp, root)
                if reuse:
                    reuse_runtime(root, tmp)
                if os.path.lexists(target):
                    raise FileExistsError(target)
                for n in range(len(RETRIES)+1):
                    try:
                        tmp.rename(target)
                        return 0
                    except PermissionError:
                        if n == len(RETRIES):
                            raise
                        sleep(RETRIES[n])
            if attempt == len(RETRIES) or not transient(log):
                return code
        finally:
            # Delete only our disposable failed attempt. A locked file can be
            # retained without preventing the next attempt or touching prior data.
            if os.path.lexists(tmp):
                try:
                    checked_tree(tmp)
                    shutil.rmtree(tmp)
                except OSError as exc:
                    print('Retained temporary build', tmp, exc, flush=True)
        print('Retrying the desktop bundle in a new directory...', flush=True)
        sleep(RETRIES[attempt])


if __name__ == '__main__':
    if len(sys.argv) < 5 or sys.argv[2] not in ('fresh','reuse') or sys.argv[3:5] != ['dotnet','publish']:
        sys.exit('Run Compile.cmd from the project folder.')
    sys.exit(publish(ROOT, sys.argv[1], sys.argv[2]=='reuse', sys.argv[3:]))
