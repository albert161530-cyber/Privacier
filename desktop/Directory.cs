using System.Diagnostics;
using System.Text.Json;
using System.Text.RegularExpressions;

namespace TorSystemController;

internal sealed record Destination(string Group, string Mark, string Name, string Hint, string Url)
{
    public bool Onion => new Uri(Url).Host.EndsWith(".onion",StringComparison.OrdinalIgnoreCase);
    public static Destination[] ReadAll()
    {
        var sites=JsonSerializer.Deserialize<Destination[]>(File.ReadAllText(Program.FileAt("data/directory.json")))!;
        var unique=new HashSet<string>();
        foreach(var site in sites)
        {
            if(!Uri.TryCreate(site.Url,UriKind.Absolute,out var link) || link.UserInfo.Length>0 ||
               !unique.Add(site.Url) || !(site.Onion ? link.Scheme is "http" or "https" &&
                 Regex.IsMatch(link.Host,@"^(?:[a-z0-9-]+\.)*[a-z2-7]{56}\.onion$") : link.Scheme=="https"))
                throw new InvalidDataException("Invalid directory entry " + site.Name);
        }
        return sites;
    }
}

internal sealed class SiteTile : ActionButton
{
    readonly int art;
    readonly string name,caption,description,action;
    readonly Color tint;
    public SiteTile(Destination site,int index,string label,string note,string actionText)
    {
        art=index;
        name=site.Name=="Radio Free Europe / Radio Liberty"?"Radio Free Europe / RL":site.Name;
        caption=label;
        tint=site.Onion?Skin.Mint:site.Group=="downloads_title"?Color.FromArgb(202,176,255):Color.FromArgb(133,202,241);
        description=note;action=actionText;
        AccessibleName=site.Name+" · "+caption;
        AccessibleDescription=note+" · "+action;
        Margin=Padding.Empty;
    }
    protected override void OnPaint(PaintEventArgs e)
    {
        int D(int v)=>LogicalToDeviceUnits(v);
        var g=e.Graphics;
        g.Clear(Skin.Ink);
        bool selected=Enabled&&(hot||Focused);
        Skin.Round(g,ClientRectangle,D(9),selected?Color.FromArgb(32,43,54):Skin.Card,selected?Skin.Mint:Skin.Line);
        int x=D(12),pic=D(35),a=x+pic+D(9);
        Skin.Logo(g,art,new Rectangle(x,x,pic,pic));
        using var title=Skin.Face(D(14),true);
        using var secondary=Skin.Face(D(11));
        using var body=Skin.Face(D(11));
        var fg=Enabled?Skin.Text:Skin.Quiet;
        TextRenderer.DrawText(g,name,title,new Rectangle(a,x-D(2),Width-a-x,D(21)),fg,Skin.Single);
        TextRenderer.DrawText(g,caption,secondary,new Rectangle(a,x+D(18),Width-a-x,D(17)),Enabled?tint:Skin.Quiet,Skin.Single);
        var row=new Rectangle(x,D(52),Width-2*x,Height-D(82));
        TextRenderer.DrawText(g,description,body,row,Color.FromArgb(194,205,218),TextFormatFlags.WordBreak|TextFormatFlags.EndEllipsis|TextFormatFlags.NoPrefix|TextFormatFlags.NoPadding);
        int w=Math.Min(Width-2*x,TextRenderer.MeasureText(g,action,secondary).Width+D(12));
        var button=new Rectangle(Width-x-w,Height-D(31),w,D(22));
        Skin.Round(g,button,D(5),selected?Skin.Teal:Color.FromArgb(34,51,63),selected?Skin.Mint:Color.FromArgb(60,79,92));
        TextRenderer.DrawText(g,action,secondary,button,fg,Skin.Single|TextFormatFlags.HorizontalCenter);

    }
}

internal sealed class TileFlow : FlowLayoutPanel
{
    public TileFlow(){DoubleBuffered=true;AutoScroll=true;WrapContents=true;BackColor=Skin.Ink;Margin=Padding.Empty;Padding=Padding.Empty;}
}
internal sealed partial class Dashboard
{
    readonly Surface torDirectory=new(),filters=new(){Frame=true,BackColor=Skin.Card};
    readonly TileFlow directoryTiles=new();
    readonly TextBox query=new(){MaxLength=120,BorderStyle=BorderStyle.None};
    readonly ComboBox category=new(){DropDownStyle=ComboBoxStyle.DropDownList,DropDownWidth=365};
    readonly CheckBox onionOnly=Box();
    readonly Label matchCount=Small(),routeHint=Small(),noMatches=LabelFor("");
    readonly Label findSymbol=Small();
    readonly Surface searchBox=new(){Frame=true,BackColor=Color.FromArgb(20,27,36)};
    readonly Button toPublisher=ButtonFor(""),toShare=ButtonFor("OnionShare",true);
    readonly Destination[] destinations=Destination.ReadAll();
    readonly ToolTip siteTip=new(){AutoPopDelay=12000,InitialDelay=400};
    readonly string[] categories={"all_sites","services_title","news_title","ai_title","downloads_title","anticensorship_title"};
    readonly List<ActionButton> chips=new();
    readonly int[] featured={0,1,12,16,13,17,19,15,4,3,6,26,25,31,32,33};
    bool filtering,sizing;
    void InitDirectory()
    {
        torDirectory.Controls.AddRange(new Control[]{filters,directoryTiles});
        filters.Controls.AddRange(new Control[]{searchBox,category,onionOnly,matchCount});
        searchBox.Controls.AddRange(new Control[]{query,findSymbol});
        findSymbol.Font=new Font("Segoe MDL2 Assets",9);
        findSymbol.Text="\uE721";findSymbol.ForeColor=Muted;
        findSymbol.Click+=(_,_)=>query.Focus();
        query.Font=category.Font=onionOnly.Font=new Font("Segoe UI",9);
        query.RightToLeft=RightToLeft.No;
        category.DropDownWidth=D(380);
        matchCount.ForeColor=Mint;matchCount.TextAlign=ContentAlignment.MiddleRight;
        for(int i=0;i<categories.Length;i++){
            int index=i;
            var btn=new ActionButton{Pill=true,Font=new Font("Segoe UI",8.25f)};
            btn.Click+=(_,_)=>category.SelectedIndex=index;
            filters.Controls.Add(btn);chips.Add(btn);
        }
        toPublisher.Click+=(_,_)=>Navigate(4);
        toShare.Click+=(_,_)=>Navigate(5);
        query.TextChanged+=(_,_)=>FilterDirectory();
        category.SelectedIndexChanged+=(_,_)=>FilterDirectory();
        onionOnly.CheckedChanged+=(_,_)=>FilterDirectory();
        torDirectory.SizeChanged+=(_,_)=>ArrangeDirectory();
        directoryTiles.SizeChanged+=(_,_)=>SizeTiles();
        Disposed+=(_,_)=>siteTip.Dispose();
    }
    void BuildTorDirectory()
    {
        filtering=true;
        int old=Math.Max(0,category.SelectedIndex);
        category.Items.Clear();
        category.Items.AddRange(categories.Select((k,i)=>i==0?T(k)+" ("+destinations.Length+")":T(k)).ToArray());
        category.SelectedIndex=old;
        query.PlaceholderText=query.AccessibleName=T("dir_search");
        category.AccessibleName=T("all_sites");
        onionOnly.Text=T("only_onion");
        toPublisher.Text=T("publish_tab");
        routeHint.Text=T("grid_hint");
        for(int i=0;i<chips.Count;i++)chips[i].Text=T("filter_"+i);
        filtering=false;
        FilterDirectory();
    }
    void ArrangeDirectory(){
        int w=torDirectory.ClientSize.Width,h=torDirectory.ClientSize.Height;
        if(w<D(350)||h<D(120))return;
        bool narrow=w<D(640);
        int x=D(13),y=D(11),line=D(29);
        int field=Math.Clamp(w*28/100,D(155),D(320)),combo=Math.Clamp(w/5,D(150),D(232));
        if(narrow){field=(w-3*x)/2;combo=w-3*x-field;}
        searchBox.SetBounds(x,y,field,line);
        findSymbol.SetBounds(D(9),0,D(17),line);
        query.SetBounds(D(28),(line-query.PreferredHeight)/2,field-D(37),query.PreferredHeight);
        category.SetBounds(2*x+field,y+(line-category.PreferredHeight)/2,combo,category.PreferredHeight);
        if(narrow)y+=line+D(4);
        int limit=w-x-D(75);
        onionOnly.AutoSize=false;
        int start=narrow?x:3*x+field+combo;
        onionOnly.SetBounds(start,y,Math.Max(D(95),limit-start),line);
        matchCount.SetBounds(limit,y,D(75),line);
        int left=x;
        y+=line+D(7);
        foreach(var chip in chips){
            int size=Math.Min(w-2*x,TextRenderer.MeasureText(chip.Text,chip.Font).Width+D(16));
            if(left+size>w-x){left=x;y+=D(27);}
            chip.SetBounds(left,y,size,D(23));left+=size+D(7);
        }
        int bottom=y+D(34);
        filters.SetBounds(0,0,w,bottom);
        directoryTiles.SetBounds(0,bottom+D(8),w,Math.Max(1,h-bottom-D(8)));
        SizeTiles();
    }
    void SizeTiles()
    {
        if(sizing || filtering || directoryTiles.Controls.Count==0 || directoryTiles.Controls.Contains(noMatches))return;
        int available=directoryTiles.Width-SystemInformation.VerticalScrollBarWidth-D(2);
        if(available<D(170))return;
        int cols=Math.Clamp((available+D(12))/D(237),1,4);
        int slot=available/cols;
        int high=Math.Clamp(directoryTiles.Height/4-D(12),D(109),D(150));
        int gap=D(12);
        if(directoryTiles.Controls[0].Size==new Size(slot-gap,high))return;
        sizing=true;
        directoryTiles.SuspendLayout();
        try {
            foreach(Control tile in directoryTiles.Controls){
                tile.Margin=new Padding(0,D(5),gap,D(7));
                tile.Size=new Size(slot-gap,high);
            }
        } finally {directoryTiles.ResumeLayout(true);sizing=false;}
    }
    void FilterDirectory()
    {
        if(filtering)return;
        int selected=category.SelectedIndex;
        var key=query.Text.Trim();
        directoryTiles.SuspendLayout();
        filtering=true;
        try {
            directoryTiles.AutoScrollPosition=Point.Empty;
            directoryTiles.Controls.Remove(noMatches);
            siteTip.RemoveAll();
            siteTip.SetToolTip(routeHint,T("directory_route_note")+" "+T("onion_disclaimer"));
            while(directoryTiles.Controls.Count>0)directoryTiles.Controls[0].Dispose();
            for(int i=0;i<chips.Count;i++){
                chips[i].BackColor=selected==i?Skin.Soft:Skin.Rail;
                chips[i].ForeColor=selected==i?Mint:Skin.Quiet;
                siteTip.SetToolTip(chips[i],T(categories[i]));
            }
            foreach(var i in featured.Concat(Enumerable.Range(0,destinations.Length)).Distinct()){
                if(i>=destinations.Length)continue;
                var site=destinations[i];
                if(selected>0 && site.Group!=categories[selected] || onionOnly.Checked&&!site.Onion)continue;
                string hint=words.GetValueOrDefault("site_note_"+i,T(site.Hint));
                bool native=site.Name=="OnionShare";
                string kind=native?T("integrated"):site.Onion?".onion":"HTTPS";
                int group=Array.IndexOf(categories,site.Group);
                string tag=words.GetValueOrDefault("site_kind_"+i,T("filter_"+group));
                if(!(site.Name+" "+hint+" "+tag+" "+T(site.Hint)+" "+T(site.Group)+" "+site.Url).Contains(key,StringComparison.OrdinalIgnoreCase))continue;
                var tile=new SiteTile(site,i,kind+"  ·  "+tag,hint,T(!native&&group==4?"download_short":"open_short"));
                tile.Click+=(_,_)=>{if(native)Navigate(5);else OpenDirectoryLink(site.Url);};
                siteTip.SetToolTip(tile,site.Name+"  ·  "+T(site.Group)+"\n"+hint+"\n"+site.Url+(native?"\n"+T("native_menu"):""));
                var menu=new ContextMenuStrip{BackColor=Skin.Card,ForeColor=Skin.Text,ShowImageMargin=false};
                if(native)menu.Items.Add("OnionShare",null,(_,_)=>Navigate(5));
                menu.Items.Add(T("copy"),null,(_,_)=>CopyPrivate(site.Url));
                menu.Items.Add(T(native?"official_download":"open_link"),null,(_,_)=>OpenDirectoryLink(site.Url));
                tile.ContextMenuStrip=menu;
                tile.Disposed+=(_,_)=>menu.Dispose();
                directoryTiles.Controls.Add(tile);
            }
            matchCount.Text=$"{directoryTiles.Controls.Count} / {destinations.Length}";
            if(directoryTiles.Controls.Count==0){noMatches.Text=T("no_sites");directoryTiles.Controls.Add(noMatches);}
        } finally {filtering=false; directoryTiles.ResumeLayout(true);}
        ArrangeDirectory();
    }

    void CopyPrivate(string value)
    {
        if(value.Length==0)return;
        try {Clipboard.SetText(value);}
        catch(Exception ex){MessageBox.Show(this,ex.Message,Text);}
    }
    void OpenDirectoryLink(string address)
    {
        if(!Uri.TryCreate(address,UriKind.Absolute,out var uri)||uri.UserInfo.Length!=0||uri.Scheme is not ("http" or "https"))return;
        bool onion=uri.Host.EndsWith(".onion",StringComparison.OrdinalIgnoreCase);
        if(onion)
        {
            if(!ClientReady){MessageBox.Show(this,T("onion_connect_first"),Text);return;}
            // Many system browsers refuse .onion even with Tor DNS forwarding.
            string target=BrowserChoice();
            string prompt=target=="system"?T("open_onion_prompt"):T("open_isolated")+"  ·  "+BrowserLabel(target);
            var answer=MessageBox.Show(this,prompt+"\n\n"+uri.Host,Text,MessageBoxButtons.YesNoCancel,
                MessageBoxIcon.Question,MessageBoxDefaultButton.Button2);
            if(answer==DialogResult.No){CopyPrivate(uri.AbsoluteUri);return;}
            if(answer!=DialogResult.Yes || !ClientReady)return;
            if(target!="system"){OpenIsolatedBrowser(target,uri.AbsoluteUri);return;}
        }
        try{Process.Start(new ProcessStartInfo(uri.AbsoluteUri){UseShellExecute=true});}
        catch(Exception ex){MessageBox.Show(this,ex.Message,Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);}
    }
}
