"""Create and validate the portable archive from a clean Windows build."""
from hashlib import sha256
from pathlib import Path
from zipfile import ZipFile, ZIP_DEFLATED
import os
import stat
import tempfile

def digest(stream):
    result=sha256()
    for part in iter(lambda: stream.read(1<<20),b''):
        result.update(part)
    return result.hexdigest().upper()

def pack(folder):
    root=folder/'Privacier'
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
                   'version.txt','locales/languages.json','data/directory.json','onionshare/python.exe','onionshare/worker.py'):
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

if __name__=='__main__':
    pack(Path('dist').resolve())
