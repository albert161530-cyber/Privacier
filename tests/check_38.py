"""Check the cross-language contracts without contacting any external service."""
from pathlib import Path
from urllib.parse import urlparse
import json
import re

root=Path(__file__).resolve().parents[1]
def read(name):
    return (root/name).read_text(encoding='utf-8')
def check(ok,message):
    if not ok:
        raise ValueError(message)

# Build.cmd runs go fmt before these checks. Match Go tokens, keeping quoted
# literals whole so that text from a log message cannot stand in for a call.
_GO_TOKEN = re.compile(r"""//[^\n]*|/\*.*?\*/|`[^`]*`|"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|\w+|\S""", re.S)

def go_tokens(source):
    return tuple(t for t in _GO_TOKEN.findall(source) if not t.startswith(('//','/*')))

def matches(tokens, expression):
    pattern = go_tokens(expression)
    return [i for i, token in enumerate(tokens)
            if token == pattern[0] and tokens[i:i+len(pattern)] == pattern]

def unique(tokens, expression):
    found = matches(tokens, expression)
    check(len(found) == 1, f'Auto order: expected one {expression}, found {len(found)}')
    return found[0]

def block(tokens, header):
    start = unique(tokens, header)
    depth = 0
    for end in range(start, len(tokens)):
        if tokens[end] == '{':
            depth += 1
        elif tokens[end] == '}':
            depth -= 1
            if depth == 0:
                return start, end
    raise ValueError('Auto order: missing block for '+header)

def check_auto_order(source):
    tokens = go_tokens(source)
    start, end = block(tokens, 'func (s *Session) start(')
    body = tokens[start:end+1]
    guard, guarded = block(body, 'if automaticProtection(prefs) {')
    permit = unique(body, 'permitTor(s.snapshot.Physical.Guid, nil)')
    check(guard < permit < guarded, 'Auto order: physical permit must be inside automatic protection')
    calls = matches(body, 's.connectProfile(ctx, candidates)')
    check(len(calls) == 2 and len(matches(body, 's.connectProfile(')) == 2,
          'Auto order: expected two profile calls using ctx and candidates')
    # Later code uses xrayFirst again to choose the firewall peers.
    before_socks = body[:unique(body, 'checkSocks(ctx, s.snapshot.ExpectExit)')]
    first, first_end = block(before_socks, 'if prefs.xrayFirst() {')
    ready = unique(body, 'waitLocalProxy(ctx, s.tor, prefs.torPort())')
    last, last_end = block(before_socks, 'if prefs.RouteMode == "tor-xray" {')
    check(guarded < first < calls[0] < first_end < ready < last < calls[1] < last_end,
          'Auto order: protect first, connect Xray-first routes, wait for Tor, then connect Tor-Xray')

routes=read('desktop/ConnectionModes.cs')
xray=read('engine/xray_windows.go')
main=read('engine/main.go')
ui=read('desktop/Program.cs')
for field in ('RouteMode','XraySecret','XrayExitIP'):
    check(field in ui and field in main,field)
for lang in ('en','es'):
    labels=json.loads(read('desktop/locales/'+lang+'.json'))
    for mode in ('tor','xray','tor-xray','xray-tor'):
        check('"'+mode+'"' in routes and '"'+mode+'"' in xray and labels.get('route_'+mode.replace('-','_')),mode)
check(re.search(r'const\s+xraySHA256\s*=\s*"[a-f0-9]{64}"',xray),'Xray digest')
check('CryptProtectData' in xray and 'CryptUnprotectData' in xray and 'stdin:' in xray,'Xray credentials')
check('dialerProxy' in xray and 'Socks5Proxy' in read('engine/session.go'),'chaining')
check('OpenShareReader' in read('native/desktop.cpp') and 'OpenShareReader' in read('desktop/ShareLauncher.cs'),'relay export')
check('--share-host' in read('engine/onionshare.go') and '--share-client' in ui and '--share-client' in read('native/desktop.cpp'),'worker launch')
check('IsUserAnAdmin' in read('onionshare/worker.py') and 'TokenElevation' in read('engine/worker_windows.go'),'worker privileges')
check('GetNamedPipeServerProcessId' in read('desktop/ShareLauncher.cs') and 'GetNamedPipeClientProcessId' in read('desktop/ShareLauncher.cs'),'worker identity')
browser=read('engine/browser.go')
buttons=read('desktop/Browsers.cs')
check('BuildOnionLaunch' in buttons and 'Launch("TorBrowser")' in buttons and 'Launch("Firefox")' in buttons,'Tor shortcut')
check('"--tor"' not in browser and 'braveTorArgs' not in browser and 'Launch("BraveTor")' not in buttons,'no second Tor')
for arg in ['--proxy-server=socks5://127.0.0.1:9050','--disable-quic','TOR_PROVIDER=none','TOR_SOCKS_PORT=9050']:
    check(arg in browser,arg)
check('browserExecutable(name)' in browser and 'TorBrowser' in read('engine/browser_request.go'),'Tor Browser launch')
check('realitySettings' in xray and '"password"' in xray and 'xrayShortID' in xray,'REALITY settings')
importer=read('desktop/ProfileImporter.cs')
dialog=read('desktop/ProfileImportDialog.cs')
for field in ('server_port','public_key','short_id','server_name','uuid','utls','insecure'):
    check('"'+field+'"' in importer,field)
check('ImportButtons()' in routes and 'ProfileImporter.Parse(' in dialog and 'xrayLink.Text=selected.Link' in dialog,'import action')
check('AllowAutoRedirect=false' in importer and 'ConnectCallback=ConnectPublic' in importer and 'hid_disclosure' in dialog,'HTTPS import')
check('TestProfileImport' in read('desktop/Sharing.cs'),'desktop profile tests')
check('Testing views, profile imports, routes and browser state' in ui and
      'Caption(T("server_profile"))' in routes and 'T("profile_import_title")' in dialog,
      'profile import labels')
check('hiddify://import/' in importer and 'hiddify://import/https://' in read('desktop/Sharing.cs'),
      'existing subscription link format')
for source in [ui, routes, dialog, importer, read('desktop/Sharing.cs'), read('engine/xray_profiles_windows.go'),
               read('desktop/locales/en.json'), read('desktop/locales/es.json')]:
    check('hiddify' not in source.lower().replace('hiddify://',''), 'profile branding outside the URI scheme')
programs=read('desktop/UdpServices.cs')
want={'stream':{'Netflix','Paramount+','Disney+'},'music':{'Spotify','Apple Music','YouTube Music'}}
items=re.findall(r'new\("(stream|music)","([^"]+)","[^"]+","([^"]+)",new\[\]\{([^}]+)\}',programs)
check(len(items)==6,'UDP service count')
for group,names in want.items():
    check({name for kind,name,host,media in items if group==kind}==names,group)
for group,name,host,media in items:
    for server in [host,*json.loads('['+media+']')]:
        check(re.fullmatch('[a-z0-9.-]+',server) and urlparse('https://'+server).hostname==server and
              '.' in server and not server.endswith(('.local','.onion')),name)
print('Four routes, six media presets, Brave and OnionShare contracts OK')

profiles=read('engine/xray_profiles_windows.go')
protocols=read('desktop/ProfileProtocols.cs')
auto=read('engine/xray_auto_windows.go')
session=read('engine/session.go')
for protocol in ('vmess','shadowsocks','aes-256-gcm','aes-128-gcm','chacha20-ietf-poly1305'):
    check(protocol in profiles and protocol in protocols,protocol)
check('AuthenticatedLength' in xray and 'authenticated_length' in protocols,'VMess length option')
check('ProfileImporter.Automatic(' in dialog and 'pendingGroup=selected.Link' in dialog and 'XrayInput' in ui,'Clipboard group')
check('Clipboard.GetText()' in dialog and 'Keys.Control|Keys.V' in dialog and '0x0302' in dialog,'Paste')
check('parseCatalog(string(raw)' in xray and 'parseCatalog(s.XraySecret' in xray,'vault')
check('probeProfile' in auto and 'waitLocalProxy' in auto and 'http.ProxyURL(local)' in auto and 'InsecureSkipVerify' not in auto,'protected auto')
check_auto_order(session)
setup=read('installer/Privacier.nsi')
update=go_tokens(read('installer/payload/upgrade.go'))
check('Invoke upgrade' in setup and 'Invoke install' in setup and 'm.Upgrade(' in read('installer/cmd/maint/main_windows.go'),'registered upgrades')
check(matches(update,'Status(root, inspect)') and matches(update,'os.Rename(backup, root)')
      and not matches(update,'os.RemoveAll(root)'), 'rollback')
check('SavePreviousBuild.ps1' in read('Build.cmd') and 'Rename-Item' in read('tools/SavePreviousBuild.ps1'),'build replacement')
print('Clipboard, Auto, protocol mapping and installer update wiring OK')
