"""Create and validate the portable archive from a clean Windows build."""
from hashlib import sha256
from pathlib import Path
from zipfile import ZipFile, ZIP_DEFLATED
import os
import re
import stat
import subprocess
import sys
import tempfile
import time

def digest(stream):
    result=sha256()
    for part in iter(lambda: stream.read(1<<20),b''):
        result.update(part)
    return result.hexdigest().upper()

def application(folder, name):
    if not re.fullmatch(r'Privacier(-new-[0-9]{1,5}-[0-9]{1,5})?', name):
        raise ValueError('Unexpected portable build directory')
    root = folder/name
    for path in (folder, root):
        info = path.lstat()
        if not stat.S_ISDIR(info.st_mode) or getattr(info, 'st_file_attributes', 0) & stat.FILE_ATTRIBUTE_REPARSE_POINT:
            raise ValueError('Unsafe portable build directory: '+str(path))
    return root


def pack(folder, app_name='Privacier'):
    root=application(folder, app_name)
    target=folder/'Privacier-Windows-x64.zip'
    files={}
    seen=set()
    for f in sorted(root.rglob('*')):
        rel=f.relative_to(root)
        first=rel.parts[0].lower()
        if first in {'settings.json','snapshot.json','startup.log','logs','components','tor-data','cache',
                    'pending-python.json','relay-state.json','versions','current-app.json','pending-app.json'}:
            raise ValueError('Build directory contains user state: '+first)
        if f.is_symlink() or getattr(f.stat(),'st_file_attributes',0)&stat.FILE_ATTRIBUTE_REPARSE_POINT:
            raise ValueError('Reparse point: '+str(f))
        if f.is_dir():
            continue
        name=rel.as_posix()
        if not f.is_file() or '..' in name or ':' in name or name.casefold() in seen or len(name)>205:
            raise ValueError('Unsafe path: '+name)
        files[name]=f
        seen.add(name.casefold())
    for needed in ('Privacier.exe','tsc-engine.exe','privacier-wfp.dll','Privacier-Recovery.exe',
                   'version.txt','locales/languages.json','data/directory.json','onionshare/python.exe','onionshare/worker.py','onionshare/path_policy.py','onionshare/brave_reader.py'):
        if needed not in files:
            raise ValueError('Missing build file: '+needed)
    print('Packing',len(files),'files...',flush=True)
    with tempfile.TemporaryDirectory(dir=folder) as tmp:
        build=Path(tmp)/target.name
        with ZipFile(build,'w',ZIP_DEFLATED,compresslevel=3) as z:
            for n,f in files.items():
                z.write(f,n)
        with ZipFile(build) as z:
            if z.namelist()!=list(files):
                raise ValueError('ZIP index mismatch')
            for n,f in files.items():
                with z.open(n) as inside,f.open('rb') as original:
                    if digest(inside)!=digest(original):
                        raise ValueError('ZIP content mismatch: '+n)
        with build.open('rb') as stream:
            checksum=digest(stream)
        build.replace(target)
        Path(str(target)+'.sha256').write_text(checksum+'\n',encoding='ascii')
        print('ZIP SHA-256',checksum,flush=True)


def run_logged(args, log, timeout=None):
    # Follow a regular file. A descendant holding a duplicate stderr handle
    # cannot keep us waiting for EOF after the direct child has exited.
    started = time.monotonic()
    with log.open('wb', buffering=0) as output, log.open('rb', buffering=0) as reader:
        def show_progress():
            remaining = os.fstat(output.fileno()).st_size - reader.tell()
            while remaining > 0:
                data = reader.read(min(65536, remaining))
                if not data:
                    break
                sys.stdout.buffer.write(data)
                sys.stdout.buffer.flush()
                remaining -= len(data)

        with subprocess.Popen(args, stdout=output, stderr=subprocess.STDOUT,
                              stdin=subprocess.DEVNULL) as child:
            try:
                while child.poll() is None:
                    show_progress()
                    delay = 0.2
                    if timeout is not None:
                        remaining = timeout - (time.monotonic() - started)
                        if remaining <= 0 and child.poll() is None:
                            child.kill()
                            child.wait()
                            output.write(f'\nDesktop PID {child.pid} timed out after {timeout}s.\n'.encode('ascii'))
                            show_progress()
                            return 124
                        delay = min(delay, max(0, remaining))
                    try:
                        child.wait(timeout=delay)
                    except subprocess.TimeoutExpired:
                        pass
                show_progress()
                return child.returncode
            except BaseException:
                if child.poll() is None:
                    child.kill()
                raise


if __name__=='__main__':
    dist = Path.cwd()/'dist'
    name = os.environ.get('PRIVACIER_BUILD_APP','Privacier')
    app = application(dist, name)
    if sys.argv[1:] == ['--test-desktop']:
        code = run_logged([str(app/'Privacier.exe'), '--self-test', '--test-progress'],
                          dist/'desktop.log', timeout=15*60)
        print('Desktop test exit code', code, flush=True)
        sys.exit(code)
    if sys.argv[1:] == ['--verify-archive']:
        package = dist/'Privacier-Windows-x64.zip'
        sys.exit(run_logged([str(app/'tsc-engine.exe'), '--verify-archive', str(package)], dist/'archive.log'))
    if sys.argv[1:]:
        raise SystemExit('Unexpected packaging option')
    pack(dist, name)
