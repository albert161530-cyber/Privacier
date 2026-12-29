using System.Text.Json;

namespace TorSystemController;

internal sealed partial class Dashboard
{
    readonly FlowLayoutPanel sharing=Panel();
    readonly string[] shareModes={"share","receive","chat","website"};
    readonly Button[] modeButtons={ButtonFor(""),ButtonFor(""),ButtonFor(""),ButtonFor("")};
    readonly Button shareFiles=ButtonFor(""), shareFolder=ButtonFor(""), shareStart=ButtonFor("",true),
        shareStop=ButtonFor(""), copyLink=ButtonFor(""), copyKey=ButtonFor(""), chatSend=ButtonFor("",true);
    readonly CheckBox sharePublic=Toggle(), shareKeep=Toggle();
    readonly Label shareHint=LabelFor(""), shareState=LabelFor(""), shareSize=LabelFor(""), accessNote=LabelFor("",9);
    readonly NumericUpDown shareLimit=new(){Minimum=1,Maximum=10240,Value=256,Width=90};
    readonly TextBox selection=new ThemeTextBox(){Width=445,ReadOnly=true,RightToLeft=RightToLeft.No};
    readonly TextBox shareUrl=new ThemeTextBox(){Width=535,ReadOnly=true,RightToLeft=RightToLeft.No};
    readonly TextBox chatHistory=new ThemeTextBox(){Width=690,Height=123,Multiline=true,ReadOnly=true,
        ScrollBars=ScrollBars.Vertical,BackColor=Ink,ForeColor=Color.White,BorderStyle=BorderStyle.FixedSingle};
    readonly TextBox chatInput=new ThemeTextBox(){Width=545,MaxLength=2000};
    FlowLayoutPanel pickShare=null!,shareOptions=null!,chatBar=null!,shareLinks=null!;
    string[] picked=Array.Empty<string>();
    string shareMode="share", shareSecret="", shareStateKey="share_idle";
    bool shareRunning, shareReady, shareStopping;
    int received;

    void InitSharing()
    {
        for(int i=0;i<modeButtons.Length;i++)
        {
            var index=i;
            modeButtons[i].Click+=(_,_)=>{
                if(shareRunning || shareMode==shareModes[index])return;
                shareMode=shareModes[index];
                ResetSharing();
            };
        }
        pickShare=Row(shareFiles,shareFolder,selection);
        shareOptions=Row(sharePublic,shareKeep,shareSize,shareLimit);
        shareLinks=Row(shareUrl,copyLink,copyKey);
        chatBar=Row(chatInput,chatSend);
        shareState.ForeColor=Mint;
        shareHint.ForeColor=Muted;
        accessNote.ForeColor=Muted;
        shareUrl.BackColor=Ink;shareUrl.ForeColor=Mint;
        AddSection(sharing,"",shareHeading,Row(modeButtons),shareHint,pickShare,shareOptions);
        AddSection(sharing,"",sessionHeading,Row(shareStart,shareStop,shareState),shareLinks,chatHistory,chatBar,accessNote);
        shareFiles.Click+=(_,_)=>{
            using var picker=new OpenFileDialog{Multiselect=true,CheckFileExists=true,Title=T("share_files")};
            if(picker.ShowDialog(this)==DialogResult.OK)SetSelection(picker.FileNames);
        };
        shareFolder.Click+=(_,_)=>{
            using var picker=new FolderBrowserDialog{Description=T("share_help_"+shareMode),UseDescriptionForTitle=true,
                ShowNewFolderButton=shareMode=="receive"};
            if(picker.ShowDialog(this)==DialogResult.OK)SetSelection(new[]{picker.SelectedPath});
        };
        shareStart.Click+=(_,_)=>BeginSharing();
        shareStop.Click+=(_,_)=>{
            if(shareRunning&&!shareStopping){shareStopping=true;UpdateSharing();ShareRequest("share_stop");}
        };
        sharePublic.CheckedChanged+=(_,_)=>UpdateSharing();
        copyLink.Click+=(_,_)=>CopyPrivate(shareUrl.Text);
        copyKey.Click+=(_,_)=>CopyPrivate(shareSecret);
        chatSend.Click+=(_,_)=>SendChat();
        chatInput.KeyDown+=(_,e)=>{if(e.KeyCode==Keys.Enter){e.SuppressKeyPress=true;SendChat();}};
    }
    void TranslateSharing()
    {
        for(int i=0;i<modeButtons.Length;i++)modeButtons[i].Text=T("share_mode_"+shareModes[i]);
        shareFiles.Text=T("share_files");shareFolder.Text=T("share_folder");
        shareStart.Text=T("share_start");shareStop.Text=T("share_stop");
        shareKeep.Text=T("share_keep");sharePublic.Text=T("share_public");
        shareSize.Text=T("share_limit_label");copyLink.Text=T("share_link");copyKey.Text=T("share_key");
        chatSend.Text=T("share_send");chatInput.PlaceholderText=T("chat_hint");
        selection.PlaceholderText=T("share_choose");
        UpdateSharing();
    }
    void SetSelection(string[] paths)
    {
        if(paths.Length>128){MessageBox.Show(this,T("share_error_selection"),Text);return;}
        picked=paths;
        selection.Text=paths.Length==1?paths[0]:string.Join("  ·  ",paths.Select(p=>Path.GetFileName(p)));
        shareStateKey="share_idle";
        UpdateSharing();
    }
    void BeginSharing()
    {
        if(!OnionReady || shareRunning)return;
        if(shareMode=="website"&&(picked.Length!=1||!File.Exists(Path.Combine(picked[0],"index.html")))){
            MessageBox.Show(this,T("onion_index_required"),Text);return;
        }
        var summary=T("share_help_"+shareMode)+"\n\n"+T(sharePublic.Checked?"share_warning_public":"share_warning_private");
        if(picked.Length>0)summary+="\n\n"+string.Join("\n",picked.Take(8));
        if(picked.Length>8)summary+="\n… ("+picked.Length+")";
        if(MessageBox.Show(this,summary,"OnionShare",MessageBoxButtons.YesNo,MessageBoxIcon.Warning,
            MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
        if(!OnionReady||shareRunning)return;
        shareRunning=true;
        shareStateKey="share_starting";
        received=0;
        UpdateSharing();
        ShareRequest("share_start",new{mode=shareMode,paths=picked,@public=sharePublic.Checked,
            keep=shareKeep.Checked,limit=(int)shareLimit.Value});
    }
    void ShareRequest(string action,object? share=null,string? message=null)
    {
        // A worker can be compressing a folder for minutes. Leave Stop and the
        // main emergency controls available throughout the operation.
        try{
            engine.StandardInput.WriteLine(JsonSerializer.Serialize(new{action,share,message}));
            engine.StandardInput.Flush();
        }
        catch(Exception){ResetSharing("share_error_worker");}
    }
    void SendChat()
    {
        var text=chatInput.Text.Trim();
        if(!shareReady||shareMode!="chat"||text.Length==0||shareStopping)return;
        ShareRequest("share_chat",message:text);
        chatInput.Clear();
    }
    void ResetSharing(string reason="share_idle")
    {
        shareRunning=shareReady=shareStopping=false;
        shareSecret="";
        shareUrl.Clear();chatHistory.Clear();chatInput.Clear();
        selection.Clear();picked=Array.Empty<string>();
        sharePublic.Checked=shareKeep.Checked=false;
        shareStateKey=reason;
        UpdateSharing();
    }
    void UpdateSharing()
    {
        bool choosing=!shareRunning;
        for(int i=0;i<modeButtons.Length;i++){
            var button=modeButtons[i];
            bool chosen=shareMode==shareModes[i];
            button.BackColor=chosen?Skin.Teal:Skin.Control;
            button.ForeColor=Skin.Text;
            button.Enabled=choosing||chosen;
        }
        shareHeading.Text=T("share_mode_"+shareMode);
        shareHint.Text=T("share_help_"+shareMode);
        shareHint.Visible=choosing;
        pickShare.Visible=choosing && shareMode!="chat";
        shareFiles.Visible=shareMode=="share";
        shareOptions.Visible=choosing;
        shareKeep.Visible=shareMode=="share";
        shareSize.Visible=shareLimit.Visible=shareMode=="receive";
        shareStart.Visible=choosing;
        shareStart.Enabled=choosing && OnionReady && (picked.Length>0||shareMode=="chat");
        shareStop.Visible=shareRunning;shareStop.Enabled=!shareStopping;
        shareLinks.Visible=shareReady;
        copyKey.Visible=shareSecret.Length!=0;
        chatHistory.Visible=chatBar.Visible=shareReady&&shareMode=="chat";
        accessNote.Text=T(sharePublic.Checked?"share_warning_public":"share_warning_private");
        accessNote.ForeColor=sharePublic.Checked?Skin.Amber:Muted;
        var key=shareStopping?"share_stopping":shareStateKey=="share_idle"&&!OnionReady?(TorExit?"share_error_connect":"onion_connect_first"):shareStateKey;
        shareState.ForeColor=key.StartsWith("share_error")?Skin.Coral:Mint;
        shareState.Text=T(key)+(key=="share_received"?" · "+received:"");
    }
    void ReceiveShare(EngineEvent ev)
    {
        if(closing||sealedNetwork||ended)return;
        if(ev.State=="share_error"){
            ResetSharing("share_error_"+ev.Detail);
            return;
        }
        if(!shareRunning)return;
        switch(ev.State){
            case "share_ready":
                var parts=ev.Detail.Split('\n',2);
                if(parts.Length!=2 || !System.Text.RegularExpressions.Regex.IsMatch(parts[0],@"^http://[a-z2-7]{56}\.onion/$") ||
                    (sharePublic.Checked?parts[1]!="":!System.Text.RegularExpressions.Regex.IsMatch(parts[1],@"^[A-Z2-7]{52}$"))){
                    ShareRequest("share_stop");ResetSharing("share_error_worker");return;
                }
                shareUrl.Text=parts[0];shareSecret=parts[1];
                shareReady=true;shareStateKey="share_ready";break;
            case "share_received": received++;shareStateKey="share_received";break;
            case "share_limit":shareStateKey="share_error_limit";break;
            case "share_progress":shareState.Text=T("share_transfer")+" · "+ev.Detail;return;
            case "share_message":
                if(shareReady&&shareMode=="chat"){
                    if(chatHistory.TextLength>24000)chatHistory.Text=chatHistory.Text[^16000..];
                    var safe=new string(ev.Detail.Where(c=>!char.IsControl(c)).ToArray());
                    chatHistory.AppendText(safe+Environment.NewLine);
                }
                return;
            case "share_chat_error":shareStateKey="share_chat_error";break;
            case "share_stopped":ResetSharing(ev.Detail=="complete"?"share_complete":"share_idle");return;
        }
        UpdateSharing();
    }
    void CheckBrowserState(string stage,bool allowLaunch,bool allowChanges)
    {
        if(launchButtons.Count!=5)
            throw new InvalidDataException($"Browser grid ({stage}) expected 5 tiles, got {launchButtons.Count}");
        if(onionBrowser.Enabled!=allowChanges)
            throw new InvalidDataException($"Onion selector ({stage}) Enabled={onionBrowser.Enabled}, expected {allowChanges}");
        foreach(var tile in launchButtons){
            bool expected=allowLaunch && tile.Installed && (!tile.RequiresTorExit || TorExit);
            if(tile.Enabled!=expected)
                throw new InvalidDataException($"Browser {tile.Text} ({stage}) Enabled={tile.Enabled}, expected {expected}, installed={tile.Installed}, ready={ClientReady}, panel={browser.Enabled}");
            if(tile.Width<=0 || tile.Width!=tile.Height)
                throw new InvalidDataException($"Browser {tile.Text} ({stage}) expected a square, got {tile.Width}x{tile.Height} at {tile.DeviceDpi} DPI");
        }
    }
    static void TestProfileImport(){
        const string id="00000000-0000-4000-8000-000000000001";
        string key=Convert.ToBase64String(Enumerable.Repeat((byte)1,32).ToArray()).TrimEnd('=');
        var vless=new{
            type="vless",tag="private tag",server="8.8.4.4",server_port=443,uuid=id,
            flow="xtls-rprx-vision",packet_encoding="xudp",
            tls=new{enabled=true,server_name="vpn.example.org",utls=new{enabled=true,fingerprint="chrome"},
                reality=new{enabled=true,public_key=key,short_id="0102abcd"}}
        };
        object skip=new{type="shadowsocks",password="private-password"};
        var outbounds=Enumerable.Repeat(skip,1347).ToArray();
        outbounds[0]=new{type="hysteria2",tls=new{insecure=true}};
        outbounds[29]=vless;
        outbounds[1346]=vless;
        string json=JsonSerializer.Serialize(new{outbounds});
        var result=ProfileImporter.Parse(json);
        if(result.Count!=1347 || result.Entries.Count!=2 || result.Entries[0].Index!=29 ||
           result.Entries[1].Index!=1346)throw new InvalidDataException("Mixed server catalog");
        var first=result.Entries[0];
        if(!first.Matches("#29") || first.Matches("#2") || !first.Matches("REALITY") ||
           !first.Link.Contains("security=reality") || !first.Link.Contains("pbk="+key) ||
           !first.Link.Contains("fp=chrome") || !first.Link.Contains("sid=0102abcd") ||
           !first.Link.Contains("flow=xtls-rprx-vision") || first.Link.Contains("private") ||
           first.ToString().Contains(key) || first.ToString().Contains(id) || first.ToString().Contains("private"))
            throw new InvalidDataException("Imported profile fields");
        object ss=new{type="shadowsocks",server="8.8.8.8",server_port=8443,method="aes-256-gcm",password="hidden+/=:test"};
        object vm=new{type="vmess",server="1.1.1.1",server_port=8444,uuid=id,security="auto",authenticated_length=true,packet_encoding="xudp"};
        object vmTls=new{type="vmess",server="8.8.4.4",server_port=443,uuid=id,security="auto",authenticated_length=true,tls=new{enabled=true,server_name="vpn.example.org"}};
        string mixed=JsonSerializer.Serialize(new{outbounds=new[]{ss,vm,vmTls,vless,ss}});
        var batch=ProfileImporter.Parse(mixed);
        var auto=ProfileImporter.Automatic(batch);
        if(batch.Entries.Count!=5 || auto==null || auto.Index!=-1 || auto.Link.Split('\n').Length!=4 ||
            !auto.Link.StartsWith("ss://") || auto.Label.Contains("hidden") ||
            ProfileImporter.Automatic(ProfileImporter.Parse(auto.Link))?.Link!=auto.Link)
            throw new InvalidDataException("Automatic profile import");
        var encodedList=Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes("warp://auto\nvmess://???\n"+auto.Link));
        if(ProfileImporter.Automatic(ProfileImporter.Parse(encodedList))?.Link!=auto.Link)
            throw new InvalidDataException("Mixed subscription import");
        var many=Enumerable.Range(1,1347).Select(i=>new{
            type="shadowsocks",server="8.8.8.8",server_port=10000+i,method="aes-128-gcm",password="test-password"});
        var large=ProfileImporter.Automatic(ProfileImporter.Parse(JsonSerializer.Serialize(new{outbounds=many})));
        if(large==null || large.Link.Length<=4096 || large.Link.Split('\n').Length!=1347 ||
            large.Label.Contains("test-password"))throw new InvalidDataException("Large clipboard import");
        foreach(var invalid in new[]{
            JsonSerializer.Serialize(ss).Replace("aes-256-gcm","rc4-md5"),
            JsonSerializer.Serialize(vm).Replace("auto","none"),
            JsonSerializer.Serialize(vmTls).Replace("\"enabled\":true","\"enabled\":true,\"insecure\":true"),
            batch.Entries[0].Link+"?plugin=example"
        })if(ProfileImporter.Parse(invalid).Entries.Count!=0)throw new InvalidDataException("Invalid encrypted profile accepted");
        string uri=first.Link;
        string links="warp://auto\n"+uri+"#private";
        string encoded=Convert.ToBase64String(System.Text.Encoding.UTF8.GetBytes(links));
        if(ProfileImporter.Parse(links).Entries.Count!=1 || ProfileImporter.Parse(encoded).Entries.Single().Link!=uri ||
            ProfileImporter.Parse($"vless://{id}@8.8.4.4:443?security=tls&type=tcp&sni=vpn.example.org").Entries.Count!=1)
            throw new InvalidDataException("Subscription links");
        string raw=JsonSerializer.Serialize(vless);
        foreach(var invalid in new[]{
            uri+"&sid=aa",uri+"&allowInsecure=1",uri.Replace("type=tcp","type=ws"),
            raw.Replace("8.8.4.4","127.0.0.1"),raw.Replace(key,"invalid"),
            raw.Replace("0102abcd","0"),raw.Replace("\"server_name\"","\"insecure\":true,\"server_name\""),
            raw.Replace("\"server_name\"","\"disable_sni\":true,\"server_name\""),
            raw.Replace("\"type\":\"vless\"","\"type\":\"vless\",\"detour\":\"warp\""),
            raw.Replace("vpn.example.org","example.onion"),raw.Replace("chrome","unsupported")
        })if(ProfileImporter.Parse(invalid).Entries.Count!=0)throw new InvalidDataException("Unsafe profile accepted");
        foreach(var address in new[]{"http://vpn.example.org","https://127.0.0.1/","https://192.168.0.1",
            "https://user@vpn.example.org/","https://test.onion/","file:///test","warp://auto"})
            if(ProfileImporter.Subscription(address)!=null)throw new InvalidDataException("Subscription URL restrictions");
        if(ProfileImporter.Subscription("hiddify://import/https://vpn.example.org/sub#name")?.AbsoluteUri!="https://vpn.example.org/sub")
            throw new InvalidDataException("HTTPS subscription import link");
    }

    internal void TestTorViews()
    {
        TestProfileImport();
        if(IsolatedOnionTarget("auto",true,true)!="Firefox" ||
           IsolatedOnionTarget("auto",false,true)!="TorBrowser" ||
           IsolatedOnionTarget("system",true,false)!="system" ||
           OnionTarget("system","http")!="system" || OnionTarget("system","https")!="system" ||
           OnionTarget("system","file")!="" ||
           IsolatedOnionTarget("Brave",true,true)!="Brave" ||
           IsolatedOnionTarget("auto",true,true,true)!="Firefox" ||
           IsolatedOnionTarget("auto",true,false,true)!="Firefox" ||
           IsolatedOnionTarget("auto",false,true,true)!="TorBrowser" ||
           IsolatedOnionTarget("auto",false,false,true)!="BraveReader" ||
           IsolatedOnionTarget("auto",false,false,true,true,true)!="Chrome" ||
           IsolatedOnionTarget("auto",false,false,true,false,true)!="Edge" ||
           IsolatedOnionTarget("Edge",true,true,true,true,true)!="Edge" ||
           IsolatedOnionTarget("auto",false,false,false)!="" ||
           IsolatedOnionTarget("Brave",true,true,true)!="Brave" ||
           IsolatedOnionTarget("BraveReader",false,false,true)!="BraveReader" ||
           IsolatedOnionTarget("TorBrowser",true,true)!="TorBrowser")
            throw new InvalidDataException("Isolated onion routing");
        string testHost=new string('b',56)+".onion";
        if(!TryOnion("https://sub."+testHost+":8443/story?id=1#p",out var complete) ||
           !complete.EndsWith(":8443/story?id=1#p") || TryOnion(testHost+".example",out _) ||
           TryOnion(testHost+"\n",out _) || TryOnion("file://"+testHost,out _))
            throw new InvalidDataException("Onion clipboard URL handling");
        if(!TryOnion(new string('a',56)+".onion/p?x=1",out var quick) || !quick.EndsWith("/p?x=1") ||
            TryOnion("https://example.org/",out _) || TryOnion("https://user@"+new string('a',56)+".onion",out _))
            throw new InvalidDataException("Onion shortcut validation");
        Render(new Preferences{Language="en",RouteMode="xray",XraySecret="stored",OnionBrowser="BraveProxy"});
        if(TorExit || ChosenRoute!="xray" || BrowserChoice()!="Brave" || xrayLink.TextLength!=0 || RouteChanged)
            throw new InvalidDataException("Xray preferences and Brave migration");
        Render(new Preferences{Language="en",RouteMode="xray-tor",CurlOnion=true});
        if(!curlOnion.Checked)throw new InvalidDataException("curl preference");
        if(!TorExit || ChosenRoute!="xray-tor")throw new InvalidDataException("Tor exit mode");
        foreach(string group in new[]{"game","stream","music"}){
            var presets=UdpProgram.For(group);
            if(presets.Length<6 || presets.Select(p=>p.Exe).Distinct(StringComparer.OrdinalIgnoreCase).Count()!=presets.Length)
                throw new InvalidDataException("UDP program catalog "+group);
            foreach(var app in presets){
                if(!app.Matches(@"C:\Apps\"+app.Exe.ToUpperInvariant()) || app.Matches(@"\\server\apps\"+app.Exe) ||
                   app.Matches(@"C:\Apps\other-"+app.Exe) || app.Matches(app.Exe) ||
                   app.Service!="" && !UdpService.Catalog.Any(s=>s.Group==group && s.Name==app.Service))
                    throw new InvalidDataException("UDP executable match "+app.Exe);
            }
        }
        if(!UdpProgram.SuggestedPort("game",7777,27015) || UdpProgram.SuggestedPort("game",53,27015) ||
            UdpProgram.SuggestedPort("game",853,27015) || UdpProgram.SuggestedPort("music",7777,443))
            throw new InvalidDataException("UDP preset port selection");
        if(UdpService.Catalog.Length!=6)throw new InvalidDataException("Service catalog");
        foreach(var preset in UdpService.Catalog){
            string media="edge."+preset.Media[0];
            var rules=preset.Rules(@"C:\Apps\Player.exe",new[]{media,media,media+".other.net","bad"+preset.Media[0]}).ToArray();
            if(rules.Length!=2 || rules[0].Host!=preset.Host || rules[1].Host!=media ||
                rules.Any(r=>r.Profile!=preset.Group || r.App=="" || r.Port!=443) ||
                preset.Rules("",Array.Empty<string>()).Any())
                throw new InvalidDataException("UDP preset "+preset.Name);
        }
        if(UdpSources.Parse("https://media.example.org:8443/list?token=private",443)!=new UdpEndpoint("media.example.org",8443) ||
           UdpSources.Parse("stun.example.net",3478)!=new UdpEndpoint("stun.example.net",3478) ||
           UdpSources.Parse("http://example.onion",443)!=null || UdpSources.Parse("192.168.0.5",26000)!=null ||
           UdpSources.Parse("https://user:secret@example.org/",443)!=null || UdpSources.Parse("9.9.9.9",53)!=null)
            throw new InvalidDataException("UDP URL parsing");
        Render(new Preferences{Language="en",KillSwitch="urgent",UDP="1.1.1.1:123,9.9.9.9:123"});
        if(udpRules.Count!=2 || udpProfile!="custom")throw new InvalidDataException("UDP import");
        Render(new Preferences{Language="en",KillSwitch="scoped",UDPProfile="calls",
            UDPRules=new(){new UdpRule("calls","","stun.example.org",3478)}});
        if(!automaticGuard || udpRules.Count!=1 || udpProfile!="calls" || udpDirty)throw new InvalidDataException("UDP profile");
        Render(new Preferences{Language="es",Country="DO",MoatCountry="CA",OnionBrowser="BraveTor"});
        if(CodeOf(country)!="DO" || CodeOf(mainCountry)!="DO" || CodeOf(moatCountry)!="CA" || BrowserChoice()!="Brave")
            throw new InvalidDataException("settings not restored");
        mainCountry.SelectedIndex=0;
        if(CodeOf(country)!="" || CodeOf(moatCountry)!="CA")throw new InvalidDataException("country selection");
        country.SelectedIndex=2;
        if(CodeOf(country)!=CodeOf(mainCountry))throw new InvalidDataException("country sync");
        country.SelectedIndex=0;
        if(Flags.Names.Count!=250 || languages.Keys.Any(k=>!Flags.Languages.TryGetValue(k,out var code) || Flags.ImageFor(code)==null))
            throw new InvalidDataException("flag resources");
        if(views.Length!=12 || !navIndex.Contains(11) || learning.Controls.Count==0)
            throw new InvalidDataException("learning");
        if(destinations.Length<48 || directoryTiles.Controls.Count!=destinations.Length)throw new InvalidDataException("directory");
        onionOnly.Checked=true;
        if(directoryTiles.Controls.Count!=destinations.Count(d=>d.Onion))throw new InvalidDataException("onion filter");
        query.Text="Obscurify";
        if(directoryTiles.Controls.Count!=1)throw new InvalidDataException("search");
        query.Clear();onionOnly.Checked=false;
        category.SelectedIndex=2;
        if(directoryTiles.Controls.Count!=destinations.Count(d=>d.Group=="news_title"))throw new InvalidDataException("news");
        category.SelectedIndex=0;
        foreach(int i in navIndex.Concat(new[]{5,8})){
            Navigate(i);
            if(current!=i || views[i].Parent!=workspace || navButtons.Count(b=>b.Selected)!=1)
                throw new InvalidDataException("navigation");
        }
        Navigate(3);
        if(directoryTiles.Controls[0].AccessibleName?.StartsWith("Reddit")!=true || directoryTiles.Controls[1].AccessibleName?.StartsWith("Proton Mail")!=true)
            throw new InvalidDataException("featured destinations");
        initialized=true;
        Receive(JsonSerializer.Serialize(new{state="locked",detail="firewall: TSC-Go-3-0 (IPv6)",settings=new Preferences()}));
        if(!unlock.Enabled||!sideConnect.Enabled||connect.Enabled||!detail.Text.Contains("TSC-Go-3-0")||!sealedNetwork)
            throw new InvalidDataException("lock and restore");
        Receive(JsonSerializer.Serialize(new{state="disconnected",detail="",settings=new Preferences()}));
        if(!connect.Enabled||sealedNetwork||!country.Enabled)throw new InvalidDataException("restored");
        CheckBrowserState("disconnected",false,true);
        Receive(JsonSerializer.Serialize(new{state="connected",detail="",settings=new Preferences()}));
        if(!torDirectory.Enabled||!publisher.Enabled||!publishOnion.Enabled||!sharing.Enabled||save.Enabled)
            throw new InvalidDataException("client controls");
        if(!onionClipboard.Enabled || onionShortcut.Checked || shortcutOwner!=IntPtr.Zero ||
            basic.Enabled || advanced.Enabled || security.Enabled || node.Enabled || country.Enabled ||
            routePicker.Enabled || xrayLink.Enabled || signIn.Enabled || !xrayLink.UseSystemPasswordChar)
            throw new InvalidDataException("Connected controls and clipboard defaults");
        CheckBrowserState("connected, directory selected",true,false);
        Navigate(2);
        FitForms();
        browser.PerformLayout();
        CheckBrowserState("connected, browser tab selected",true,false);
        Receive(JsonSerializer.Serialize(new{state="rechecking",detail="DNS / HTTPS"}));
        CheckBrowserState("rechecking",false,false);
        if(ClientReady || onionClipboard.Enabled || publishOnion.Enabled || !disconnect.Enabled)
            throw new InvalidDataException("temporary failure state");
        Receive(JsonSerializer.Serialize(new{state="connected",detail="",settings=new Preferences()}));
        if(!ClientReady || !publishOnion.Enabled)throw new InvalidDataException("recovered session");
        CheckBrowserState("recovered",true,false);
        shareMode="chat";UpdateSharing();
        if(!shareStart.Enabled)throw new InvalidDataException("chat start");
        shareRunning=true;
        ReceiveShare(new EngineEvent("share_ready","http://"+new string('a',56)+".onion/\n"+new string('A',52),null,null));
        if(!shareReady || shareSecret.Length!=52)throw new InvalidDataException("session");
        Receive(JsonSerializer.Serialize(new{state="disconnected",detail="",settings=new Preferences()}));
        if(shareSecret.Length!=0||shareRunning||publishOnion.Enabled||shareStart.Enabled)throw new InvalidDataException("disconnect");
        Receive(JsonSerializer.Serialize(new{state="connected",detail="",settings=new Preferences{NodeMode="relay"}}));
        if(publishOnion.Enabled||shareStart.Enabled||onionClipboard.Enabled)throw new InvalidDataException("relay");
        CheckBrowserState("relay",false,false);
    }
}
