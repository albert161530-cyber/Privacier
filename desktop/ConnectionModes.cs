namespace TorSystemController;

internal sealed partial class Dashboard
{
    static readonly string[] routes={"tor","xray","tor-xray","xray-tor"};
    readonly ComboBox routePicker=new ThemeComboBox(){DropDownStyle=ComboBoxStyle.DropDownList};
    string pendingGroup="";
    string ExitInput=>expectedExit.Text.Trim().ToLowerInvariant();
    string XrayInput=>pendingGroup.Length>0?pendingGroup:xrayLink.Text.Trim();
    readonly ProfileInput xrayLink=new(){UseSystemPasswordChar=true,MaxLength=4096,ShortcutsEnabled=true};
    readonly TextBox expectedExit=new ThemeTextBox(){MaxLength=15};
    readonly CheckBox forgetXray=Toggle();
    readonly Label routeNote=LabelFor("");
    string SavedRoute=>string.IsNullOrEmpty(lastRendered?.RouteMode)?"tor":lastRendered!.RouteMode;
    string ChosenRoute=>routePicker.SelectedIndex>=0?routes[routePicker.SelectedIndex]:"tor";
    bool TorExit=>SavedRoute is "tor" or "xray-tor";
    bool OnionReady=>ClientReady && TorExit;
    static string RouteLabel(string route)=>route switch{
        "tor-xray"=>"Tor → Xray","xray-tor"=>"Xray → Tor","xray"=>"Xray",_=>"Tor"
    };
    bool RouteChanged=>ChosenRoute!=SavedRoute || XrayInput.Length>0 || forgetXray.Checked ||
        ExitInput!=(lastRendered?.XrayExitIP??"");
    void SetupRoutes(){
        routePicker.Width=D(238);xrayLink.Width=D(430);expectedExit.Width=D(173);
        foreach(string id in routes)routePicker.Items.Add(RouteLabel(id));
        routePicker.SelectedIndexChanged+=(_,_)=>UpdateRouteNote();
        forgetXray.CheckedChanged+=(_,_)=>{xrayLink.Enabled=expectedExit.Enabled=!forgetXray.Checked;};
        routeNote.ForeColor=Skin.Quiet;
        importedServer.ForeColor=Skin.Mint;
        importedServer.Visible=false;
        xrayLink.PasteProfile=()=>ImportProfile("paste");
        xrayLink.TextChanged+=(_,_)=>{
            pendingGroup="";
            xrayLink.PlaceholderText=T(lastRendered?.XraySecret=="stored"?"xray_keep":"xray_paste");
            importedServer.Visible=false;importedServer.Text="";
        };
    }
    void UpdateRouteNote(){
        routeNote.Text=T("route_"+ChosenRoute.Replace('-','_'));
        if(ChosenRoute!="tor")routeNote.Text+="  "+T("xray_scope");
    }
    void LoadRoutes(Preferences s){
        routePicker.SelectedIndex=Math.Max(0,Array.IndexOf(routes,s.RouteMode));
        routePicker.AccessibleName=T("route_title");
        pendingGroup="";
        importedServer.Visible=false;
        importedServer.Text="";
        xrayLink.Clear();
        xrayLink.PlaceholderText=T(s.XraySecret=="stored"?"xray_keep":"xray_paste");
        xrayLink.AccessibleName=T("xray_paste");
        expectedExit.AccessibleName=T("xray_ip");
        expectedExit.Text=s.XrayExitIP;
        expectedExit.PlaceholderText=T("xray_auto");
        forgetXray.Checked=false;
        forgetXray.Text=T("xray_forget");
        forgetXray.Visible=s.XraySecret=="stored";
        UpdateRouteNote();
    }
    void BuildRoutes(){
        AddSection(basic,T("route_title"),Row(routePicker),routeNote,
            Row(Caption(T("server_profile")),xrayLink),ImportButtons(),importedServer,
            Row(Caption(T("xray_ip")),expectedExit),
            forgetXray,Note(T("xray_hint")));
    }
    bool RouteCanSave(){
        string input=XrayInput;
        if(!forgetXray.Checked && input.Length>0 && !input.StartsWith("vless://",StringComparison.OrdinalIgnoreCase) &&
            !input.StartsWith("ss://",StringComparison.OrdinalIgnoreCase) && !input.StartsWith("vmess://",StringComparison.OrdinalIgnoreCase)){
            MessageBox.Show(this,T(input.StartsWith("warp://",StringComparison.OrdinalIgnoreCase)?"hid_warp":"hid_url"),T("profile_import_title"));
            return false;
        }
        if(ChosenRoute!="tor" && (nodeMode.SelectedIndex>0 || bridgeMode.SelectedIndex>0 ||
            policies[policy.SelectedIndex] is not ("auto" or "scoped"))){
            MessageBox.Show(this,T("xray_conflict"),"Xray");return false;
        }
        if(ChosenRoute!="tor" && (forgetXray.Checked || (lastRendered?.XraySecret!="stored" && input==""))){
            MessageBox.Show(this,T("xray_required"),"Xray");return false;
        }
        return true;
    }
}
