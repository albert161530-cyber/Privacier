using System.Drawing.Drawing2D;

namespace TorSystemController;

internal sealed class BrowserTile : ActionButton
{
    readonly Bitmap? logo;
    readonly bool onion;
    readonly string caption;
    internal bool Installed {get;}
    static readonly Dictionary<string,Bitmap> icons=new(StringComparer.OrdinalIgnoreCase);

    internal static string? Locate(string name){
        string relative=name switch{
            "Firefox"=>@"Mozilla Firefox\firefox.exe",
            "Chrome"=>@"Google\Chrome\Application\chrome.exe",
            "Edge"=>@"Microsoft\Edge\Application\msedge.exe",
            "Brave" or "BraveTor" or "BraveProxy"=>@"BraveSoftware\Brave-Browser\Application\brave.exe",
            _=>""
        };
        if(relative=="")return null;
        foreach(string key in new[]{"ProgramFiles","ProgramFiles(x86)","LOCALAPPDATA"}){
            var root=Environment.GetEnvironmentVariable(key);
            if(string.IsNullOrEmpty(root))continue;
            var path=Path.Combine(root,relative);
            if(File.Exists(path))return path;
        }
        return null;
    }
    static Bitmap? ReadIcon(string path){
        if(icons.TryGetValue(path,out var cached))return cached;
        try{
            System.Drawing.Icon? large=null;
            try { large=System.Drawing.Icon.ExtractIcon(path,0,64); }
            catch(Exception){ /* Older executables may only provide a small icon. */ }
            using var icon=large ?? System.Drawing.Icon.ExtractAssociatedIcon(path);
            if(icon!=null)return icons[path]=icon.ToBitmap();
        }catch(Exception){ /* The installation can disappear between discovery and drawing. */ }
        return null;
    }
    internal BrowserTile(string name,string missing,int side){
        onion=name=="BraveTor";
        Text=onion?"Brave · Tor":name;
        string? path=Locate(name);
        Installed=path!=null;
        if(path!=null)logo=ReadIcon(path);
        caption=!Installed?missing:onion?"Tor":"SOCKS5";
        AccessibleName=Text+" · "+caption;
        AccessibleDescription=path??missing;
        // The row wraps whole tiles. Keep the DPI-scaled square even on hidden tabs.
        AutoSize=false;
        var square=new Size(side,side);
        MinimumSize=square;
        MaximumSize=square;
        Size=square;
        Margin=new Padding(side/25);
        BackColor=onion?Skin.Soft:Skin.Control;
    }
    protected override void OnPaint(PaintEventArgs e){
        int D(int n)=>LogicalToDeviceUnits(n);
        var g=e.Graphics;
        bool focus=Enabled&&(hot||Focused);
        g.Clear(Skin.Card);
        Skin.Round(g,ClientRectangle,D(10),focus?Color.FromArgb(34,58,65):BackColor,
            focus?Skin.Mint:onion?Color.FromArgb(45,114,112):Skin.Line);
        var rect=new Rectangle((Width-D(44))/2,D(15),D(44),D(44));
        g.InterpolationMode=InterpolationMode.HighQualityBicubic;
        if(logo!=null)g.DrawImage(logo,rect);
        else {
            using var symbol=new Font("Segoe MDL2 Assets",D(28),FontStyle.Regular,GraphicsUnit.Pixel);
            TextRenderer.DrawText(g,"\uE774",symbol,rect,Skin.Quiet,Skin.Single|TextFormatFlags.HorizontalCenter);
        }
        if(onion)Skin.Logo(g,2,new Rectangle(rect.Right-D(14),rect.Bottom-D(15),D(23),D(23)));
        using var title=Skin.Face(D(14),true);
        using var note=Skin.Face(D(11));
        var centered=Skin.Single|TextFormatFlags.HorizontalCenter;
        TextRenderer.DrawText(g,Text,title,new Rectangle(3,D(65),Width-6,D(21)),Enabled?Skin.Text:Skin.Quiet,centered);
        TextRenderer.DrawText(g,caption,note,new Rectangle(3,D(87),Width-6,D(17)),!Installed?Skin.Amber:Enabled?Skin.Mint:Skin.Quiet,centered);
    }
}
