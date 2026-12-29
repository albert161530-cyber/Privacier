"""Inspect a partial build without modifying it. Only status 10 requests a fresh build."""
from pathlib import Path
from hashlib import sha256
from zipfile import BadZipFile, ZipFile
import zlib
import os
import stat
import sys

REBUILD = 10
STATE = {'settings.json','snapshot.json','components','logs','tor-data','tor-node-data','cache',
         'pending-python.json','relay-state.json','versions','current-app.json','pending-app.json',
         'privacier.install','uninstall.exe','tunnel-guid.json','before-import.json','restored-python.json'}
NATIVE = ('privacier-wfp.dll', 'Privacier-Recovery.exe')
COPIED = ('worker.py', 'path_policy.py', 'brave_reader.py', 'runtime.lock.json', 'package.py', 'COPYING.txt', 'NOTICE.md')
PYTHON = ('python.exe', 'python313.dll', 'python313.zip')


def check_path(path):
    info = path.lstat()
    if stat.S_ISLNK(info.st_mode) or getattr(info, 'st_file_attributes', 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT:
        raise SystemExit('Refusing linked build path '+str(path))


def failed_archive(dist, app):
    # version.txt is written before ZIP verification. It is not a success marker.
    log = dist/'archive.log'
    package = dist/'Privacier-Windows-x64.zip'
    checksum = package.with_suffix('.zip.sha256')
    for item in (log, package, checksum, app/'version.txt'):
        if not item.is_file():
            return False
        check_path(item)
    if (app/'version.txt').read_bytes().strip() != b'3.10.0':
        return False
    if b'ZIP: Privacier.exe failed startup test: context deadline exceeded' not in log.read_bytes():
        return False
    # Recover only the untouched build that produced the timed-out archive.
    # Never merge a changed portable installation into a newly built release.
    with package.open('rb') as src:
        if file_hash(src).encode('ascii') != checksum.read_bytes().strip().lower():
            return False
    output = {p.relative_to(app).as_posix(): p for p in app.rglob('*') if p.is_file()}
    try:
        with ZipFile(package) as z:
            if len(z.infolist()) != len(output):
                return False
            for info in z.infolist():
                path = output.pop(info.filename, None)
                if not path or path.stat().st_size != info.file_size:
                    return False
                with z.open(info) as left, path.open('rb') as right:
                    if file_hash(left) != file_hash(right):
                        return False
    except (BadZipFile, RuntimeError, EOFError, zlib.error):
        return False
    print('Previous ZIP timed out. Rebuilding the desktop and engine before repeating verification.')
    return True


def file_hash(stream):
    hasher = sha256()
    for block in iter(lambda: stream.read(1024 * 1024), b''):
        hasher.update(block)
    return hasher.hexdigest()


def prepare(root):
    dist = root/'dist'
    app = dist/'Privacier'
    worker = app/'onionshare'
    boot = dist/'onionshare-build-python'
    for folder in (dist, app):
        if not os.path.lexists(folder):
            return REBUILD
        check_path(folder)
        if not folder.is_dir():
            raise SystemExit('Unexpected build directory '+str(folder))
    for item in app.iterdir():
        if item.name.casefold() in STATE:
            raise SystemExit('Refusing to package application state in '+str(item))
    if (app/'startup.log').exists():
        return REBUILD
    # Include parent directories and outputs that dotnet publish or go build may update.
    for folder in (boot, app):
        if not os.path.lexists(folder):
            return REBUILD
        check_path(folder)
        for base, dirs, files in os.walk(folder, onerror=raise_error):
            for name in dirs + files:
                check_path(Path(base)/name)
    if (app/'version.txt').exists() and not failed_archive(dist, app):
        return REBUILD
    required = [app/n for n in (*NATIVE, 'Privacier.exe','data/directory.json','locales/languages.json')]
    required += [worker/n for n in (*COPIED, *PYTHON, 'packages/onionshare_cli/web/web.py',
                                    'packages/stem/control.py','packages/onionshare_cli/resources/wordlist.txt')]
    for file in required:
        if not file.is_file() or not file.stat().st_size:
            print('Incomplete build, missing',file.name)
            return REBUILD
    for parent, names in ((root/'onionshare', COPIED), (boot, PYTHON)):
        for name in names:
            if not (parent/name).is_file() or (worker/name).read_bytes() != (parent/name).read_bytes():
                print('OnionShare input changed or missing', name)
                return REBUILD
    oldest = min((app/n).stat().st_mtime_ns for n in NATIVE)
    if any((root/'native'/n).stat().st_mtime_ns > oldest for n in ('build.cmd','wfp.c','desktop.cpp')):
        print('Native sources are newer than the build.')
        return REBUILD
    return 0


def raise_error(error):
    raise error


if __name__ == '__main__':
    try:
        result = prepare(Path(__file__).resolve().parents[1])
    except PermissionError:
        # E.g. a scanner still has the previous bundle open for exclusive access.
        # Never reuse an output we could not inspect. Activation separately
        # guards against portable data, links and an occupied executable.
        print('Existing output busy. Preparing an isolated build.')
        result = REBUILD
    sys.exit(result)
