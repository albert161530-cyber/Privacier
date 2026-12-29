"""Offline UI checks. Run without a Windows session or a live connection."""
import json
import re
from pathlib import Path

root = Path(__file__).resolve().parents[1]
def read(name):
    return (root / 'desktop' / name).read_text(encoding='utf-8')

def check(condition, why):
    if not condition:
        raise ValueError(why)

skin = read('Skin.cs')
palette = {name: tuple(map(int, rgb.split(','))) for name, rgb in
           re.findall(r'\b(\w+)=Color\.FromArgb\(([0-9,]+)\)', skin)}
palette['White'] = (255, 255, 255)

def luminance(name):
    def linear(component):
        x = component / 255.
        return x / 12.92 if x <= 0.04045 else ((x + .055) / 1.055) ** 2.4
    r, g, b = map(linear, palette[name])
    return .2126 * r + .7152 * g + .0722 * b

def contrast(fg, bg):
    a, b = sorted((luminance(fg), luminance(bg)))
    return (b + .05) / (a + .05)

pairs = {
    'Text': 'Ink Rail Card Field Control Hover Soft Teal Danger',
    'Quiet': 'Ink Rail Card Field Control Soft Hover Locked',
    'Disabled': 'Locked Field Card Rail',
    'Mint': 'Ink Rail Card Field Soft Control Hover',
    'Amber': 'Card Rail Control AmberWash AmberChip',
    'Coral': 'Card Rail RedWash RedChip',
    'White': 'Teal Danger'
}
ratios = {(fg, bg): contrast(fg, bg) for fg, bgs in pairs.items() for bg in bgs.split()}
for (fg, bg), ratio in ratios.items():
    check(ratio >= 4.5, f'{fg} / {bg} contrast {ratio:.2f}')
print(f'{len(ratios)} text and surface combinations, minimum {min(ratios.values()):.2f}:1')
cs = '\n'.join(p.read_text(encoding='utf-8') for p in (root / 'desktop').glob('*.cs'))
# Require the shared factories to cover new and dynamically rebuilt sections.
check(not re.search(r'\bnew\s+(?:Label|ComboBox|TextBox|ListBox|CheckBox)\s*[({]', cs),
      'a control bypassed the shared theme')
check('new ThemeLabel' in read('Shell.cs') and 'new ThemeLabel' in read('Program.cs'),
      'shell or card labels')
check('class AccentCheck : CheckBox' in skin and 'GetPreferredSize' in skin, 'switch layout')
check('basic.Enabled=advanced.Enabled=node.Enabled=security.Enabled=country.Enabled=save.Enabled' in cs,
      'connection lock')
theme = read('ThemeControls.cs')
check('if(Enabled)base.OnPaint(e)' in theme and 'Font,r,ForeColor,format' in theme,
      'disabled text painter')
check('UseSystemPasswordChar||PasswordChar' in theme and 'UseSystemPasswordChar=true' in read('ConnectionModes.cs'),
      'secret field')
check('Flags.ImageFor' in theme and 'DropDownStyle==ComboBoxStyle.DropDownList' in theme,
      'owner drawn picker faces')
# Flat ComboBox can replace WParam during painting. Both overlays must keep
# the original target and dispose their Graphics even on an early return.
for name, end in (('ThemeComboBox', 'ThemeListBox'), ('ThemeTextBox', 'EditFrame')):
    block = theme.split('class '+name+' :', 1)[1].split('class '+end+' :', 1)[0]
    paint = re.sub(r'\s+', '', block.split('override void WndProc', 1)[1])
    steps = ['ThemePaint.IsPaint(m.Msg)', 'ThemePaint.HasTarget(m)', 'varnative=m;',
             'base.WndProc(refnative);', 'm.Result=native.Result;', 'usingvarg=ThemePaint.Open(this,m);']
    positions = [paint.find(step) for step in steps]
    check(min(positions) >= 0 and positions == sorted(positions), name+' lost original paint target')
    check('Graphics.FromHdc' not in block and 'catch' not in paint, name+' unsafe paint handling')
check('control.CreateGraphics()' in theme and 'request.HWnd != control.Handle' in theme and
      'HasTarget(request) ? Graphics.FromHdc(request.WParam)' in theme, 'screen and caller DC lifetimes')
probe = read('ThemePaintChecks.cs')
check('ThemePaintChecks.Run(startupOnly);' in read('Program.cs') and
      all(s in probe for s in ('ThemePaint.WM_PAINT', 'ThemePaint.WM_PRINTCLIENT',
                                'WindowTarget.OnMessage', 'graphics.ReleaseHdc(target)',
                                'request.WParam != target')), 'WinForms paint check missing')
print('Dropdown and edit paint targets and Windows test wiring OK')
check('IsolatedOnionTarget' in read('Browsers.cs'), 'isolated default route')
clip = read('OnionClipboard.cs')
check(clip.count('Clipboard.GetText(')==1 and 'AddClipboardFormatListener' not in cs, 'clipboard opt-in')
check('!OnionReady' in clip and 'TryOnion(text,out var link)' in clip and 'OpenIsolatedBrowser(target,link)' in clip,
      'clipboard validation and launch')
check('Process.Start' not in clip and 'RegisterHotKey(' in clip and 'UnregisterHotKey(' in clip, 'hotkey lifetime')
for path in ['en', 'es']:
    catalog = json.loads(read(f'locales/{path}.json'))
    for key in ['onion_key','onion_key_note','onion_key_busy','onion_clip_open','onion_clip_confirm','onion_clip_busy']:
        check(catalog.get(key), f'{path} missing {key}')
print('Shared styles, connection lock, masking and clipboard wiring OK')

check('new SearchField(query)' in read('Directory.cs') and
      'new SearchField(languageSearch)' in read('Program.cs') and
      'IconBounds' in theme and 'gap < search.D(6)' in probe and
      'CheckArtwork();' in probe and 'Skin.Logo(g, id' in probe,
      'DPI search spacing or artwork visibility checks missing')

check('OpenDirectoryLink(link)' in read('Browsers.cs') and 'Keys.Enter' in read('Browsers.cs')
      and 'OnionTarget(BrowserChoice(),uri.Scheme)' in read('Directory.cs'),
      'Quick open must use the same route as directory links')
