"""Assemble a Windows x64 runtime using the SHA-256 pinned archives only."""
import os
import hashlib
import json
from pathlib import Path
import shutil
import sys
import tarfile
import time
import urllib.request
import zipfile
import stat
import importlib.util

def load_policy():
    spec = importlib.util.spec_from_file_location("privacier_paths", Path(__file__).with_name("path_policy.py"))
    mod = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mod)
    return mod

policy = load_policy()

here = Path(__file__).resolve().parent
archives = json.loads((here/"runtime.lock.json").read_text("utf-8"))

def digest(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()

def get(item, cache):
    file = cache/policy.leaf(item["file"], False)
    if os.path.lexists(file):
        policy.inspect_entry(file)
    if file.is_file() and digest(file) == item["sha256"]:
        return file
    if not item["url"].startswith(("https://files.pythonhosted.org/", "https://www.python.org/")):
        raise ValueError(item["file"])
    for attempt in range(3):
        try:
            with urllib.request.urlopen(item["url"],timeout=60) as r, file.open("wb") as dst:
                shutil.copyfileobj(r,dst)
            break
        except OSError:
            if attempt == 2:
                raise
            time.sleep(2)
    if digest(file) != item["sha256"]:
        raise ValueError("SHA-256 mismatch for "+file.name)
    return file

def copy_member(base, name, source):
    *parts, leaf = policy.archive_name(name)
    base.mkdir(exist_ok=True)
    policy.inspect_entry(base)
    for part in parts:
        base = base / part
        base.mkdir(exist_ok=True)
        policy.inspect_entry(base)
    with (base / leaf).open("xb") as output:
        shutil.copyfileobj(source, output)

def checked_zip_members(z, wheel):
    # Validate every original name before creating even the first directory.
    # On Windows ZipInfo.filename can have normalized backslashes to slashes.
    files, directories, selected = set(), set(), []
    for entry in z.infolist():
        name = entry.orig_filename
        if (name != entry.filename or stat.S_ISLNK(entry.external_attr >> 16)
                or entry.external_attr & stat.FILE_ATTRIBUTE_REPARSE_POINT):
            raise ValueError("invalid ZIP member")
        parts = policy.archive_name(name.removesuffix("/"))
        key = tuple(part.casefold() for part in parts)
        if key in files or (not entry.is_dir() and key in directories):
            raise ValueError("conflicting ZIP member")
        for i in range(1, len(key)):
            if key[:i] in files:
                raise ValueError("ZIP parent is a file")
            directories.add(key[:i])
        if entry.is_dir():
            directories.add(key)
        else:
            files.add(key)
        # ZipFile.open checks the local header against the central index.
        # Do this before writing anything, including for filtered wheel files.
        try:
            with z.open(entry):
                pass
        except zipfile.BadZipFile as exc:
            raise ValueError("invalid ZIP local header") from exc
        if entry.is_dir() or (wheel and (".data/" in name or "/tests/" in name or "/test/" in name)):
            continue
        selected.append(entry)
    return selected

def unpack_zip(file, base, wheel=False):
    with zipfile.ZipFile(file) as z:
        for entry in checked_zip_members(z, wheel):
            with z.open(entry) as stream:
                copy_member(base, entry.orig_filename, stream)

def assemble(target,cache):
    cache.mkdir(exist_ok=True,parents=True)
    target.mkdir(exist_ok=False,parents=True)
    for item in archives:
        print("Verifying",item["file"],flush=True)
        file = get(item,cache)
        if file.name.endswith(".tar.gz"):
            # Stem is pure Python. Its archive has no official wheel.
            with tarfile.open(file) as src:
                for member in src:
                    if not member.isfile():
                        continue
                    name = member.name.removeprefix("stem-1.8.1/")
                    if name == "LICENSE":
                        name = "stem/LICENSE"
                    if not name.startswith("stem/") or ".." in name or "\\" in name:
                        continue
                    with src.extractfile(member) as stream:
                        copy_member(target/"packages", name, stream)
        elif file.suffix==".whl":
            unpack_zip(file, target/"packages", True)
        elif file.suffix==".zip" and file.name.startswith("python-"):
            unpack_zip(file, target)
        else:
            raise ValueError(file.name)
    (target/"python313._pth").write_text("python313.zip\n.\npackages\n",encoding="ascii")
    for name in ["worker.py","path_policy.py","brave_reader.py","runtime.lock.json","COPYING.txt","NOTICE.md","package.py"]:
        shutil.copyfile(here/name,target/name)
    for name in ["python.exe","python313.dll","packages/onionshare_cli/resources/wordlist.txt",
                 "packages/onionshare_cli/resources/templates/chat.html","packages/stem/control.py"]:
        if not (target/name).is_file():
            raise RuntimeError("Missing file "+name)

if __name__=="__main__":
    assemble(Path(sys.argv[1]).resolve(),Path(sys.argv[2]).resolve())
