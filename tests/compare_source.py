"""Run with the previous source ZIP as the sole argument. No extraction."""
import json
from pathlib import Path
import re
import sys
from zipfile import ZipFile

root=Path(__file__).resolve().parents[1]
def current(file):
    return (root/file).read_text(encoding="utf-8")

with ZipFile(sys.argv[1]) as src:
    def original(file):
        return src.read(file).decode("utf-8")
    names={f.filename for f in src.infolist() if not f.is_dir()}
    renames={'Compilar.cmd': 'Compile.cmd', 'native/Preparar.ps1': 'native/Prepare.ps1', 'COMPILAR.md': 'BUILDING.md', 'LEEME.md': 'USER_GUIDE.md', 'INSTALADOR.md': 'INSTALLER.md', 'VERIFICACION.md': 'VERIFICATION.md'}
    missing=[f for f in names if not (root/renames.get(f,f)).is_file()]
    assert not missing,missing
    changed=sorted(f for f in names if (root/renames.get(f,f)).read_bytes()!=src.read(f))
    print(len(names),"original files retained,",len(names)-len(changed),"byte-identical.")
    print("Modified:",", ".join(changed))
    old=original("desktop/Program.cs")
    new=current("desktop/Program.cs")
    previous=set(re.findall(r'OpenDirectoryLink\("(https?://[^"]+)"',old))
    if 'desktop/data/directory.json' in names:
        previous.update(r["Url"] for r in json.loads(original('desktop/data/directory.json')))
        assert json.loads(original('desktop/data/directory.json'))==json.loads(current('desktop/data/directory.json'))
        old_grid=original("desktop/Directory.cs").split("    void OpenDirectoryLink(")[0]
        assert old_grid==current("desktop/Directory.cs").split("    void OpenDirectoryLink(")[0]
    locations={r["Url"] for r in json.loads(current("desktop/data/directory.json"))}
    assert previous <= locations, previous-locations
    print(len(previous),"previous destinations retained")
    for path in names:
        if path.startswith("desktop/locales/"):
            assert set(json.loads(original(path))) <= set(json.loads(current(path))),path
    for pattern in [r'public \w+ (\w+) *\{get;set;\}', r'Send\("([a-z_]+)"',r'T\("([a-z_]+)"']:
        before=set(re.findall(pattern,old))
        after=set(re.findall(pattern,new+current("desktop/Directory.cs")+current("desktop/Sharing.cs")))
        # Directory labels now live in the catalog or the tooltip.
        if pattern.startswith("T"):
            after.update(json.loads(current("desktop/locales/en.json")))
        assert before<=after, before-after
        print(len(before),"original names / actions / labels retained")
    for symbol in ["policies","bridgeModes","moatTransports","nodeModes","languagePriority"]:
        pattern=r'\b'+symbol+r'=\{[^}]+\}'
        if symbol=="policies" and re.search(pattern,new).group()!=re.search(pattern,old).group():
            assert re.search(pattern,new).group().startswith(re.search(pattern,old).group()[:-1]+","),symbol
        else:
            assert re.search(pattern,old).group()==re.search(pattern,new).group(),symbol
    old_tests=set()
    for name in names:
        if name.endswith("_test.go"):
            tests=set(re.findall("func (Test\\w+)",original(name)))
            assert tests<=set(re.findall("func (Test\\w+)",current(name)))
            old_tests.update(tests)
    print(len(old_tests),"original Go tests retained")
