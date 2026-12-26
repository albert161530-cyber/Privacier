"""Assemble a Windows x64 runtime using the SHA-256 pinned archives only."""
import hashlib
import json
from pathlib import Path
import shutil
import sys
import tarfile
import time
import urllib.request
import zipfile

here = Path(__file__).resolve().parent
archives = json.loads((here/"runtime.lock.json").read_text("utf-8"))

def digest(file):
    return hashlib.sha256(file.read_bytes()).hexdigest()

def get(item, cache):
    file = cache/item["file"]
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
                    dest = target/"packages"/name
                    dest.parent.mkdir(exist_ok=True,parents=True)
                    dest.write_bytes(src.extractfile(member).read())
        elif file.suffix==".whl":
            with zipfile.ZipFile(file) as z:
                for name in z.namelist():
                    if ".data/" in name or name.endswith("/") or "/tests/" in name or "/test/" in name:
                        continue
                    if ".." in name or "\\" in name or ":" in name or name.startswith("/"):
                        raise ValueError(name)
                    z.extract(name,target/"packages")
        elif file.suffix==".zip" and file.name.startswith("python-"):
            with zipfile.ZipFile(file) as z:
                z.extractall(target)
        else:
            raise ValueError(file.name)
    (target/"python313._pth").write_text("python313.zip\n.\npackages\n",encoding="ascii")
    for name in ["worker.py","runtime.lock.json","COPYING.txt","NOTICE.md","package.py"]:
        shutil.copyfile(here/name,target/name)
    for name in ["python.exe","python313.dll","packages/onionshare_cli/resources/wordlist.txt",
                 "packages/onionshare_cli/resources/templates/chat.html","packages/stem/control.py"]:
        if not (target/name).is_file():
            raise RuntimeError("Missing file "+name)

if __name__=="__main__":
    assemble(Path(sys.argv[1]).resolve(),Path(sys.argv[2]).resolve())
