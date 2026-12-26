"""Check a partial 3.7.0 build before publishing the desktop again."""
from pathlib import Path
import subprocess
from uuid import uuid4

def prepare(root):
    dist=root/'dist'
    app=dist/'Privacier'
    for name in ('tsc-engine.exe','privacier-wfp.dll','Privacier-Recovery.exe',
                 'onionshare/python.exe','onionshare/worker.py','onionshare/python313.dll'):
        if not (app/name).is_file() or not (app/name).stat().st_size:
            raise SystemExit('Cannot resume. Missing build file '+name)
    for name in ('settings.json','snapshot.json','components','logs','tor-data','cache',
                 'pending-python.json','relay-state.json','versions','current-app.json','pending-app.json'):
        if (app/name).exists():
            raise SystemExit('Refusing to package application state in '+str(app/name))
    log=app/'startup.log'
    if log.exists() and b'InvalidDataException: browser launch state' not in log.read_bytes():
        raise SystemExit('Unexpected startup.log in the build directory. Review it before resuming.')
    result=subprocess.run([str(app/'tsc-engine.exe'),'--self-test'],capture_output=True,timeout=60)
    if result.returncode or result.stdout.strip()!=b'TSC 3.7.0 64':
        print((result.stdout+result.stderr).decode('utf-8',errors='replace'))
        raise SystemExit('Resume requires a working Privacier 3.7.0 x64 engine.')
    if log.exists():
        saved=dist/('desktop-failure-'+uuid4().hex+'.log')
        log.rename(saved)
        print('Saved the earlier desktop failure in',saved)
    # ZIP extraction preserves timestamps. Force incremental builds to see the edits.
    for name in ('BrowserTile.cs','Sections.cs','Sharing.cs'):
        source=root/'desktop'/name
        if not source.is_file():
            raise SystemExit('Missing desktop source '+name)
        source.touch()
    print('Reusing the 3.7.0 engine, native components and local OnionShare runtime.')

if __name__=='__main__':
    prepare(Path(__file__).resolve().parents[1])
