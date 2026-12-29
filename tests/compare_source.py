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
    renames={'Resume.cmd': 'Compile.cmd', 'Compilar.cmd': 'Compile.cmd', 'native/Preparar.ps1': 'native/Prepare.ps1', 'COMPILAR.md': 'BUILDING.md', 'LEEME.md': 'USER_GUIDE.md', 'INSTALADOR.md': 'INSTALLER.md', 'VERIFICACION.md': 'VERIFICATION.md'}
    renames.update({'desktop/Hiddify.cs': 'desktop/ProfileImporter.cs', 'desktop/HiddifyDialog.cs': 'desktop/ProfileImportDialog.cs', 'desktop/HiddifyProtocols.cs': 'desktop/ProfileProtocols.cs'})
    renamed_labels={'hid_title': 'profile_import_title', 'onion_auto': 'onion_auto_proxy', 'onion_route_note': 'onion_order'}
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
        # Allow theme/layout changes, retaining the destination validation,
        # categories, ordering, filter logic, menu actions and copy behavior.
        def directory_contract(code):
            def block(start, end):
                return code.split(start,1)[1].split(end,1)[0]
            menu='new ContextMenuStrip{BackColor=Skin.Card,ForeColor=Skin.Text,ShowImageMargin=false}'
            return (code.split("internal sealed class SiteTile")[0],
                    block("readonly Destination[] destinations","    void InitDirectory()"),
                    block("    void BuildTorDirectory()", "    void ArrangeDirectory()"),
                    block("    void FilterDirectory()", "    void OpenDirectoryLink(").replace(menu,'Skin.Menu()'))
        assert directory_contract(original("desktop/Directory.cs"))==directory_contract(current("desktop/Directory.cs"))
    locations={r["Url"] for r in json.loads(current("desktop/data/directory.json"))}
    assert previous <= locations, previous-locations
    print(len(previous),"previous destinations retained")
    for path in names:
        if path.startswith("desktop/locales/"):
            assert {renamed_labels.get(key,key) for key in json.loads(original(path))} <= set(json.loads(current(path))),path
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
            if name=="engine/xray_windows_test.go" and "TestHiddifyReality" in tests:
                tests.remove("TestHiddifyReality")
                tests.add("TestProfileImportReality")
            assert tests<=set(re.findall("func (Test\\w+)",current(name)))
            old_tests.update(tests)
    print(len(old_tests),"original Go tests retained")
