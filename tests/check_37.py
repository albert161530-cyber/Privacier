"""Privacier release wiring and catalog checks using only the standard library."""
import json
import re
from pathlib import Path

root=Path(__file__).resolve().parents[1]
def read(name):
    return (root/name).read_text(encoding='utf-8')
def verify(condition,label):
    if not condition:
        raise ValueError(label)

build=read('Build.cmd')
for name in ('README.md','BUILDING.md','USER_GUIDE.md','VERIFICATION.md','INSTALLER.md'):
    verify('copy /y '+name in build,name)
    for target in re.findall(r'\]\(([^:()]+\.md)\)',read(name)):
        verify((root/target).is_file(),target)
verify('native\\Prepare.ps1' in build and '--prepare' in read('Compile.cmd'),'build entry point')
verify('native\\desktop.cpp' in read('native/build.cmd'),'desktop launcher object')
en=set(re.findall(r'^LangString (\w+) ',read('installer/Strings.nsh'),re.M))
es=json.loads(read('installer/locales/es.json'))
verify(en==set(es),'installer message keys')
for name,value in es.items():
    for placeholder in ('$\\r','$\\n','${APPVER}','$PROGRAMFILES64','$INSTDIR'):
        value=value.replace(placeholder,'')
    verify(not any(c in value for c in '$\r\n"\0'),name)
for locale in ('en','es'):
    data=json.loads(read('desktop/locales/'+locale+'.json'))
    for profile in ('off','stream','music','game','calls','custom'):
        verify(data.get('udp_'+profile) and data.get('udp_hint_'+profile),profile)
    for label in ('browser_missing','browser_launch_error','guard_scoped','guard_scoped_info','udp_change'):
        verify(data.get(label),label)
main=read('engine/main.go')
ui=read('desktop/Program.cs')
for field in ('UDPProfile','UDPRules'):
    verify(field in ui and field in main,field)
verify('udp.Text' not in ui and 'ConfirmUdp()' in ui,'editor')
verify('BrowserTile(' in read('desktop/Browsers.cs') and 'Icon.Extract' in read('desktop/BrowserTile.cs'),'browser grid')
verify('GetNamedPipeClientProcessId' in read('desktop/BrowserLauncher.cs'),'browser reader identity')
verify('updateNotice("browser_approved"' in re.sub(r'\s+','',main),'browser approval')
verify('--pipe-probe' in main and '--pipe-probe' in read('desktop/BrowserLauncher.cs'),'browser pipe build check')
verify('requireStandardUser()' in read('engine/browser.go'),'elevation guard')
verify('GuardPermitScoped' in read('engine/guard.go') and 'FWPM_CONDITION_IP_REMOTE_PORT' in read('native/wfp.c'),'WFP scope')
verify('127.0.0.1:9053' in read('engine/udp.go'),'local Tor DNS')
print('Build paths, installer catalogs, browser launcher and UDP wiring OK')
