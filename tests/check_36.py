"""Offline source and resource checks. Needs only the standard library."""
from pathlib import Path
import json, re, zipfile
import xml.etree.ElementTree as ET

root=Path(__file__).resolve().parents[1]
ui=root/'desktop'
def src(file):
    return (root/file).read_text(encoding='utf-8')
def check(test,why):
    if not test: raise ValueError(why)
cs='\n'.join(p.read_text(encoding='utf-8') for p in ui.glob('*.cs'))
go=src('engine/main.go')
version=ET.parse(ui/'TorSystemController.csproj').findtext('PropertyGroup/Version')
check('const version = "'+version+'"' in go and 'echo '+version in src('Build.cmd'),'versions')
langs=json.loads(src('desktop/locales/languages.json'))
flags=dict(re.findall(r'\["([A-Za-z-]+)"\]="([A-Z]{2})"',src('desktop/FlagChoices.cs')))
check(len(langs)==58 and set(langs)==set(flags),'language flag map')
with zipfile.ZipFile(ui/'Flags.zip') as z:
    check(z.testzip() is None,'flag archive CRC')
    names=json.loads(z.read('countries.json'))
    check(len(names)==250 and set(flags.values())<=names.keys(),'region coverage')
    check('OFL.txt' in z.namelist(),'font attribution')
    for name,pair in names.items():
        check(all(pair) and len(pair)==2 and z.read(name+'.png')[:8]==b'\x89PNG\r\n\x1a\n',name)
print(len(langs),'languages and',len(names),'country and territory flags')
display=json.loads(src('desktop/data/display-names.json'))
check(set(display)==set(langs),'country catalog locales')
baseline=json.loads(src('desktop/locales/en.json'))
required=set('connect disconnect recover save diagnostics panic guard_auto settings language exit_auto dir_search only_onion open_short download_short server_profile profile_import_title translate onion_order onion_dns_ok onion_dns_problem onion_mapping_problem'.split())
required.update(prefix+str(i) for i in range(12) for prefix in ('page_', 'left_', 'desc_', 'under_'))
required.update('filter_'+str(i) for i in range(6))
for locale in langs:
    catalog=json.loads(src('desktop/locales/'+('zh' if locale=='zh-CN' else locale)+'.json'))
    check(required <= catalog.keys() <= baseline.keys(), locale+' missing or unknown labels '+str((required-catalog.keys())|(catalog.keys()-baseline.keys())))
    check(all(isinstance(v,str) and (v.strip() or k in ('under_3','under_5','under_8')) for k,v in catalog.items()),locale+' invalid blank label')
    check(all(display[locale].get(k) for k in names),locale+' country names')
    check(all(display[locale].get('lang_'+k) for k in langs),locale+' language names')
    check(not any(re.search(r'hiddify|autocensura|self-censorship',v,re.I) for v in catalog.values()),locale+' outdated terminology')
    if locale=='es':check(catalog['page_11']=='Aprendizaje anticensura','Spanish learning page')
print('58 localized navigation catalogs and country selectors OK')
for locale in ['en','es']:
    keys=json.loads(src('desktop/locales/'+locale+'.json'))
    for prefix in ('page_','desc_','left_','under_'):
        check(all(prefix+str(i) in keys for i in range(12)),prefix+locale)
    missing=set(re.findall(r'\bT\("([a-z0-9_]+)"\)',cs))-set(keys)
    check(not missing,locale+' missing labels '+str(missing))
    check('coming_soon' in keys and 'rechecking' in keys,locale)
for item in ('basic','advanced','node','security','learning','browser','publisher','sharing','donate'):
    check('AddSection('+item+',' in cs,'card layout '+item)
for item in ('logs','network'):
    check('DiagnosticFrame('+item+',' in cs,'diagnostic layout '+item)
for item in ['OnionBrowser','Country','MoatCountry','KillSwitch','Isolate','Cookies','Storage','Fingerprint','AutoConnect','TorUpdates']:
    check(item in cs and item in go,'IPC '+item)
for f in ['engine/browser_request.go','engine/browser_request_test.go','engine/health.go','engine/health_test.go','tools/portable.py']:
    check((root/f).is_file(),f)
print('12 views and 2 baseline catalogs OK. Version',version)
