"""Extract the original, unmodified color glyphs. Only needed to regenerate assets on Debian."""
import json, gettext
from pathlib import Path
from zipfile import ZipFile, ZIP_STORED
from fontTools.ttLib import TTFont

base=Path(__file__).resolve().parents[1]/'desktop'
font=TTFont('/usr/share/fonts/truetype/noto/NotoColorEmoji.ttf')
cmap=font.getBestCmap()
abc={cmap[0x1f1e6+i]:chr(i+65) for i in range(26)}
flags={}
for lookup in font['GSUB'].table.LookupList.Lookup:
    for table in lookup.SubTable:
        for a,items in getattr(table,'ligatures',{}).items():
            for l in items:
                if a in abc and len(l.Component)==1 and l.Component[0] in abc:
                    flags[abc[a]+abc[l.Component[0]]]=l.LigGlyph
countryList=json.loads(Path('/usr/share/iso-codes/json/iso_3166-1.json').read_text())['3166-1']
tr=gettext.translation('iso_3166-1',localedir='/usr/share/locale',languages=['es']).gettext
codes={item['alpha_2']:item.get('common_name',item['name']) for item in countryList}
codes['XK']='Kosovo'
with ZipFile(base/'Flags.zip','w',ZIP_STORED) as z:
    for code in sorted(codes):
        data=font['CBDT'].strikeData[0][flags[code]].imageData
        assert data.startswith(b'\x89PNG')
        z.writestr(code+'.png',data)
    z.writestr('countries.json',json.dumps({k:[v,tr(v)] for k,v in sorted(codes.items())},ensure_ascii=False))
    z.writestr('iso-codes.txt',Path('/usr/share/doc/iso-codes/copyright').read_bytes())
    z.writestr('LGPL-2.1.txt',Path('/usr/share/common-licenses/LGPL-2.1').read_bytes())
    z.writestr('OFL.txt',Path('/usr/share/doc/fonts-noto-color-emoji/copyright').read_bytes())
print(len(codes),'flags')
