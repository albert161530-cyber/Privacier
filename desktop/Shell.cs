namespace TorSystemController;

internal sealed partial class Dashboard
{
    readonly Surface rail=new(){BackColor=Skin.Rail},heading=new(){BackColor=Skin.Rail},
        footer=new(){BackColor=Skin.Rail},sessionBox=new(){Frame=true,BackColor=Skin.Card},
        workspace=new(),switcher=new(),alert=new(){Frame=true,BackColor=Skin.Card};
    readonly Brand brand=new();
    readonly Surface navigation=new(){AutoScroll=true,BackColor=Skin.Rail};
    readonly FlowLayoutPanel node=Panel(),security=Panel();
    readonly List<RailButton> navButtons=new();
    readonly int[] navIndex={0,3,2,1,9,4,10,7,11,6};
    readonly string[] navSymbols={"\uE80F","\uE774","\uE8B2","\uE8AB","\uE968","\uE898","\uEA18","\uE9D9","\uE736","\uEB51"};
    readonly Label checkPill=Small(9,true),pageTitle=Small(13,true),subtitle=Small(),meta=Small(),gate=Small(),
        destinationLabel=Small(),stamp=Small(),flag=Small(9,true),infoBar=Small(),statusDot=Small(11,true);
    readonly ActionButton sideConnect=new(){BackColor=Skin.Teal,Symbol="\uE7E8"};
    readonly Button logsTab=ButtonFor(""),networkTab=ButtonFor("");
    readonly ToolTip tips=new(){InitialDelay=350,AutoPopDelay=14000};
    Control[] views=Array.Empty<Control>();
    int current=0;
    string phase="loading";
    // Preserve the provider detail in the log. Keep the recovery instructions
    // readable in the limited space of the persistent status panel.
    string AlertMessage(string raw)
    {
        if(!raw.StartsWith("firewall:",StringComparison.OrdinalIgnoreCase))return raw;
        return T("firewall_failed")+"  ·  "+raw["firewall:".Length..].Trim();
    }
    bool startedLayout,arranging;
    int D(int v)=>LogicalToDeviceUnits(v);
    static Label Small(float size=9f,bool bold=false)=>new ThemeLabel(){
        AutoSize=false,AutoEllipsis=true,TextAlign=ContentAlignment.MiddleLeft,UseMnemonic=false,
        Font=new Font(bold?"Segoe UI Semibold":"Segoe UI",size),ForeColor=Skin.Quiet,Margin=Padding.Empty};
    static void PaintAction(Button b,string glyph){
        b.AutoSize=false;b.Padding=Padding.Empty;b.Margin=Padding.Empty;
        b.Font=new Font("Segoe UI Semibold",9);
        if(b is ActionButton a)a.Symbol=glyph;
    }
    protected override void OnHandleCreated(EventArgs e){
        base.OnHandleCreated(e);Skin.DarkFrame(Handle);
    }
    void InstallShell(Control logs)
    {
        DoubleBuffered=true;
        Icon=Icon.ExtractAssociatedIcon(Application.ExecutablePath);
        views=new Control[]{basic,advanced,browser,torDirectory,publisher,sharing,donate,DiagnosticFrame(logs,logHeading),DiagnosticFrame(network,networkHeading),node,security,learning};
        Controls.AddRange(new Control[]{rail,heading,alert,switcher,workspace,footer});
        rail.Controls.AddRange(new Control[]{brand,sessionBox,navigation,stamp});
        rail.Paint+=(_,e)=>{using var p=new Pen(Skin.Line);
            e.Graphics.DrawLine(p,rail.Width-1,0,rail.Width-1,rail.Height);
            e.Graphics.DrawLine(p,0,brand.Bottom,rail.Width,brand.Bottom);};
        heading.Paint+=(_,e)=>{using var p=new Pen(Skin.Line);e.Graphics.DrawLine(p,0,heading.Height-1,heading.Width,heading.Height-1);};
        footer.Paint+=(_,e)=>{using var p=new Pen(Skin.Line);e.Graphics.DrawLine(p,0,0,footer.Width,0);};
        sessionBox.Controls.AddRange(new Control[]{status,statusDot,sideConnect,gate,destinationLabel,country,bootstrap});
        status.AutoSize=false;status.AutoEllipsis=true;status.TextAlign=ContentAlignment.MiddleLeft;
        status.MaximumSize=Size.Empty;status.Font=new Font("Segoe UI Semibold",9.5f);
        statusDot.Text="●";statusDot.TextAlign=ContentAlignment.MiddleCenter;
        detail.AutoSize=false;detail.MaximumSize=Size.Empty;detail.AutoEllipsis=true;
        detail.Font=new Font("Segoe UI",9);detail.ForeColor=Skin.Text;detail.TextAlign=ContentAlignment.MiddleLeft;
        country.RightToLeft=RightToLeft.No;country.Font=new Font("Segoe UI",9);
        
        stamp.TextAlign=ContentAlignment.MiddleCenter;
        stamp.Text="WINDOWS  x64    /    v3.10.0";
        stamp.Font=new Font("Segoe UI Semibold",8);
        for(int j=0;j<navIndex.Length;j++){
            int index=navIndex[j];
            var b=new RailButton(navSymbols[j]);
            b.Click+=(_,_)=>Navigate(index);
            navigation.Controls.Add(b);navButtons.Add(b);
        }
        heading.Controls.AddRange(new Control[]{pageTitle,subtitle,connect,disconnect,repair,check,panic});
        pageTitle.ForeColor=Skin.Text;
        PaintAction(connect,"\uE7E8");PaintAction(disconnect,"\uE711");PaintAction(repair,"\uE90F");
        PaintAction(check,"\uE9D9");PaintAction(panic,"\uE7BA");PaintAction(unlock,"\uE785");
        PaintAction(save,"\uE74E");
        PaintAction(sideConnect,"\uE7E8");
        panic.BackColor=Skin.Danger;panic.Enabled=false;unlock.BackColor=Skin.Teal;unlock.Visible=false;
        checkPill.TextAlign=ContentAlignment.MiddleCenter;
        alert.Controls.AddRange(new Control[]{detail,unlock,checkPill});
        switcher.Controls.AddRange(new[]{toPublisher,toShare,logsTab,networkTab});
        foreach(Button b in switcher.Controls)PaintAction(b,"");
        logsTab.Click+=(_,_)=>Navigate(7);
        networkTab.Click+=(_,_)=>Navigate(8);
        footer.Controls.AddRange(new Control[]{infoBar,meta,flag,save});
        flag.TextAlign=ContentAlignment.MiddleCenter;meta.TextAlign=ContentAlignment.MiddleRight;
        foreach(var view in views){
            view.Visible=false;
            view.Dock=DockStyle.Fill;
            workspace.Controls.Add(view);
        }
        sideConnect.Click+=(_,_)=>{
            if(sealedNetwork)unlock.PerformClick();
            else if(active)disconnect.PerformClick();
            else connect.PerformClick();
        };
        Disposed+=(_,_)=>tips.Dispose();
        ClientSizeChanged+=(_,_)=>LayoutShell();
        startedLayout=true;
        Navigate(0);
    }
    void Navigate(int index){
        if(index<0||index>=views.Length)return;
        workspace.SuspendLayout();
        current=index;
        for(int i=0;i<views.Length;i++)views[i].Visible=i==index;
        views[index].BringToFront();
        workspace.ResumeLayout(true);
        for(int i=0;i<navButtons.Count;i++){
            var b=navButtons[i];
            int tab=navIndex[i];
            b.Selected=tab==(index switch{5=>4,8=>7,_=>index});
            b.Text=T("left_"+tab);
            b.Note=tab==3?destinations.Length+" "+T("sites_count"):T("under_"+tab);
            tips.SetToolTip(b,b.Text+" · "+b.Note);
            b.Invalidate();
        }
        pageTitle.Text=T("page_"+index);
        subtitle.Text=T("desc_"+index);
        tips.SetToolTip(pageTitle,pageTitle.Text);tips.SetToolTip(subtitle,subtitle.Text);
        switcher.Visible=index is 4 or 5 or 7 or 8;
        foreach(var (tab,btn) in new[]{(4,toPublisher),(5,toShare),(7,logsTab),(8,networkTab)}){
            btn.Visible=index is 4 or 5?tab is 4 or 5:tab is 7 or 8;
            btn.BackColor=index==tab?Skin.Teal:Skin.Control;btn.ForeColor=Skin.Text;
        }
        logsTab.Text=T("logs");networkTab.Text=T("network_title");
        if(index==7)ShowLogs();
        if(index==2)ReadBravePolicy();
        SyncShell();
    }
    void DisplayCountry(){
        destinationLabel.Text=!TorExit?RouteLabel(SavedRoute):T("country_short")+"  ·  "+(CodeOf(country)==""?T("exit_auto"):CodeOf(country));
        tips.SetToolTip(country,T("country")+" · "+T("save_country"));
    }
    void SyncShell(){
        if(!startedLayout || IsDisposed)return;
        bool warning=sealedNetwork || phase is "guard_error" or "restore_incomplete" or "prepare_failed" or "error" or "relay_error" or "route_refresh" ||phase.StartsWith("risk_");
        bool isNode=lastRendered?.NodeMode is "relay" or "bridge";
        if(active&&isNode&&!warning)status.Text=T("node_running");
        Color light=warning?Skin.Coral:active&&phase!="rechecking"?Mint:Skin.Amber;
        status.ForeColor=statusDot.ForeColor=light;
        tips.SetToolTip(status,status.Text+"\n"+detail.Text);
        sideConnect.Enabled=sealedNetwork?unlock.Enabled:active?disconnect.Enabled:connect.Enabled;
        sideConnect.Text=sealedNetwork?T("unlock"):active?T("disconnect"):isNode?T("start_node"):T("connect_vpn");
        sideConnect.BackColor=active&&!sealedNetwork?Skin.Control:Skin.Teal;
        gate.Text=sealedNetwork?status.Text:armed?"WFP  ·  "+T("guard_armed"):T("shield_short")+"  ·  "+T("guard_"+savedPolicy);
        gate.ForeColor=sealedNetwork?Skin.Coral:Muted;
        tips.SetToolTip(gate,gate.Text);
        DisplayCountry();
        connect.Text=isNode?T("start_node"):SavedRoute=="tor"?T("connect_tor"):T("connect")+" · "+RouteLabel(SavedRoute);
        flag.Text="●  "+(isNode?T("left_9"):SavedRoute=="tor"?T("client_mode"):RouteLabel(SavedRoute));
        flag.ForeColor=light;
        meta.Text=T("shield_short")+"  ·  "+T("guard_"+savedPolicy);
        infoBar.Text=current==3?routeHint.Text:current is 0 or 1 or 2 or 9 or 10?T("save_country"):
            active&&!warning?status.Text+"  ·  "+detail.Text:status.Text;
        if(phase=="saved" && detail.Text.Length==0)infoBar.Text=T("settings_saved");
        tips.SetToolTip(infoBar,current==3?T("grid_hint")+" "+T("directory_route_note"):infoBar.Text);
        bool retrying=!warning && phase=="rechecking";
        alert.BackColor=warning?Skin.RedWash:retrying?Skin.AmberWash:Skin.Card;
        alert.Stripe=warning?Skin.Coral:retrying?Skin.Amber:Color.Empty;
        detail.ForeColor=warning?Skin.Coral:retrying?Skin.Amber:Skin.Text;
        alert.Invalidate();
        checkPill.Text=phase=="verifying"?T("checking_exit"):status.Text;
        checkPill.BackColor=warning?Skin.RedChip:retrying?Skin.AmberChip:active?Skin.Soft:Skin.Control;
        checkPill.ForeColor=light;
        tips.SetToolTip(checkPill,checkPill.Text);
        alert.Visible=warning||busy||active||phase=="diagnostics"||phase=="saved"&&detail.Text.Length>0;
        tips.SetToolTip(detail,detail.Text);
        LayoutShell();
    }
    void LayoutShell(){
        if(!startedLayout||arranging||IsDisposed)return;
        arranging=true;
        try {
            int w=ClientSize.Width,h=ClientSize.Height;
            if(w<D(640)||h<D(365))return;
            int left=D(w<D(1120)?197:207),width=w-left,pad=D(w<D(1120)?13:18);
            int body=width-2*pad,baseY=D(66),foot=D(41);
            rail.SetBounds(0,0,left,h);
            brand.SetBounds(0,0,left-1,baseY-1);
            int x=D(11),cw=left-2*x;
            sessionBox.SetBounds(x,baseY+D(12),cw,Math.Max(D(151),D(124)+country.PreferredHeight));
            statusDot.SetBounds(D(8),D(8),D(24),D(26));
            status.SetBounds(D(32),D(8),cw-D(39),D(26));
            sideConnect.SetBounds(D(11),D(35),cw-D(22),D(28));
            bootstrap.SetBounds(D(11),D(67),cw-D(22),D(3));
            gate.SetBounds(D(12),D(72),cw-D(24),D(20));
            destinationLabel.SetBounds(D(12),D(92),cw-D(24),D(20));
            country.SetBounds(D(11),D(114),cw-D(22),country.PreferredHeight);
            stamp.SetBounds(0,h-foot,left-1,foot);
            int top=sessionBox.Bottom+D(11);
            int navH=h-top-foot;
            navigation.SetBounds(0,top,left-1,navH);
            int row=Math.Clamp(navH/navIndex.Length,D(40),D(48));
            int scroll=row*navIndex.Length>navH?SystemInformation.VerticalScrollBarWidth:0;
            int scrollTop=navigation.AutoScrollPosition.Y;
            navigation.SuspendLayout();
            for(int i=0;i<navButtons.Count;i++)navButtons[i].SetBounds(D(9),i*row+scrollTop,left-D(19)-scroll,row-D(2));
            navigation.ResumeLayout(true);
            var actions=new[]{connect,disconnect,repair,check,panic};
            int gap=D(8);
            int[] widths=actions.Select(b=>Math.Clamp(TextRenderer.MeasureText(b.Text,b.Font).Width+D(((ActionButton)b).Symbol==""?17:36),D(69),D(176))).ToArray();
            bool wrap=body-widths.Sum()-4*gap<D(345);
            if(wrap && widths.Sum()+4*gap>body){
                double scale=(body-4*gap)/(double)widths.Sum();
                for(int i=0;i<widths.Length;i++)widths[i]=(int)(widths[i]*scale);
            }
            int head=wrap?D(102):baseY;
            heading.SetBounds(left,0,width,head);
            int right=width-pad;
            for(int i=actions.Length-1;i>=0;i--){
                right-=widths[i];
                actions[i].SetBounds(right,wrap?D(60):D(18),widths[i],D(29));
                tips.SetToolTip(actions[i],actions[i].Text);
                right-=gap;
            }
            int titleWidth=wrap?body:right-pad-gap;
            pageTitle.SetBounds(pad,wrap?D(6):D(9),titleWidth,D(29));
            subtitle.SetBounds(pad,wrap?D(34):D(35),titleWidth,D(21));
            int y=head+D(12);
            if(alert.Visible){
                int ah=sealedNetwork?D(58):D(39);
                alert.SetBounds(left+pad,y,body,ah);
                int action=sealedNetwork?D(158):0;
                int badge=sealedNetwork || body<D(535)?0:Math.Clamp(TextRenderer.MeasureText(checkPill.Text,checkPill.Font).Width+D(14),D(75),D(210));
                checkPill.Visible=badge>0;
                int available=body-D(26)-action-badge-D(11);
                int message=badge>0?Math.Min(available,TextRenderer.MeasureText(detail.Text,detail.Font).Width+D(6)):body-D(26)-action;
                detail.SetBounds(D(13),D(3),Math.Max(1,message),ah-D(6));
                checkPill.SetBounds(detail.Right+D(9),(ah-D(21))/2,badge,D(21));
                unlock.SetBounds(body-action,(ah-D(33))/2,D(145),D(33));
                y+=ah+D(10);
            }
            if(current is 4 or 5 or 7 or 8){
                switcher.SetBounds(left+pad,y,body,D(38));
                foreach(var b in new[]{toPublisher,logsTab})b.SetBounds(0,0,D(154),D(31));
                foreach(var b in new[]{toShare,networkTab})b.SetBounds(D(163),0,D(154),D(31));
                y+=D(42);
            }
            workspace.SetBounds(left+pad,y,body,Math.Max(1,h-y-foot-D(9)));
            footer.SetBounds(left,h-foot,width,foot);
            save.SetBounds(width-pad-D(110),D(6),D(110),D(29));
            flag.SetBounds(save.Left-D(122),0,D(115),foot);
            int metaWidth=body<D(825)?0:D(244);
            meta.SetBounds(flag.Left-metaWidth-D(8),0,metaWidth,foot);
            infoBar.SetBounds(pad,0,Math.Max(1,meta.Left-pad-D(12)),foot);
            if(current==3)ArrangeDirectory();
        } finally {arranging=false;}
    }
}
