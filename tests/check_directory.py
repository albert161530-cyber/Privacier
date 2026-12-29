"""Offline directory integrity checks. Endpoints are never contacted."""
import base64
import collections
import hashlib
import json
from pathlib import Path
import re
from urllib.parse import urlsplit

def verify(root):
    items = json.loads((root/"data/directory.json").read_text("utf8"))
    assert len({i["Url"] for i in items}) == len(items)
    assert len(items) >= 48
    assert {"Reddit","BBC News","Proton Mail","Obscurify AI","Venice AI","taz.de","Deutsche Welle",
            "The New York Times","ProPublica","Radio Free Europe / Radio Liberty","Tails","Orbot",
            "Tor Browser","OnionShare"} <= {i["Name"] for i in items}
    needed = {i[k] for i in items for k in ("Hint","Group")}
    for lang in ("en","es"):
        catalog=json.loads((root/"locales"/(lang+".json")).read_text("utf8"))
        assert needed <= set(catalog)
    source=(root.parent/'engine/system_dns_windows.go').read_text('utf8')
    probe=re.search(r'const onionProbeHost\s*=\s*"([a-z2-7]{56})\.onion"',source)
    assert probe, 'missing v3 probe'
    payload=base64.b32decode(probe[1].upper())
    assert payload[-1]==3 and hashlib.sha3_256(b".onion checksum"+payload[:32]+b"\x03").digest()[:2]==payload[32:34], 'invalid v3 probe'
    count=0
    for item in items:
        uri=urlsplit(item["Url"])
        assert uri.hostname and uri.username is None and uri.password is None
        assert not uri.fragment and not uri.port
        if uri.hostname.endswith(".onion"):
            assert uri.scheme in ("http","https")
            label=uri.hostname.split(".")[-2]
            assert re.fullmatch(r"[a-z2-7]{56}",label)
            data=base64.b32decode(label.upper())
            assert data[-1]==3
            assert hashlib.sha3_256(b".onion checksum"+data[:32]+b"\x03").digest()[:2]==data[32:34],item["Name"]
            count+=1
        else:
            assert uri.scheme=="https"
    print(len(items),"destinations,",count,"valid v3 checksums,",len(items)-count,"HTTPS web links")
    print(dict(collections.Counter(i["Group"] for i in items)))

if __name__=="__main__":
    verify(Path(__file__).resolve().parents[1]/"desktop")
