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
    readonly TextBox selection=new(){Width=445,ReadOnly=true,RightToLeft=RightToLeft.No};
    readonly TextBox shareUrl=new(){Width=535,ReadOnly=true,RightToLeft=RightToLeft.No};
    readonly TextBox chatHistory=new(){Width=690,Height=123,Multiline=true,ReadOnly=true,
        ScrollBars=ScrollBars.Vertical,BackColor=Ink,ForeColor=Color.White,BorderStyle=BorderStyle.FixedSingle};
    readonly TextBox chatInput=new(){Width=545,MaxLength=2000};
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
        if(!ClientReady || shareRunning)return;
        if(shareMode=="website"&&(picked.Length!=1||!File.Exists(Path.Combine(picked[0],"index.html")))){
            MessageBox.Show(this,T("onion_index_required"),Text);return;
        }
        var summary=T("share_help_"+shareMode)+"\n\n"+T(sharePublic.Checked?"share_warning_public":"share_warning_private");
        if(picked.Length>0)summary+="\n\n"+string.Join("\n",picked.Take(8));
        if(picked.Length>8)summary+="\n… ("+picked.Length+")";
        if(MessageBox.Show(this,summary,"OnionShare",MessageBoxButtons.YesNo,MessageBoxIcon.Warning,
            MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
        if(!ClientReady||shareRunning)return;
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
        shareStart.Enabled=choosing && ClientReady && (picked.Length>0||shareMode=="chat");
        shareStop.Visible=shareRunning;shareStop.Enabled=!shareStopping;
        shareLinks.Visible=shareReady;
        copyKey.Visible=shareSecret.Length!=0;
        chatHistory.Visible=chatBar.Visible=shareReady&&shareMode=="chat";
        accessNote.Text=T(sharePublic.Checked?"share_warning_public":"share_warning_private");
        accessNote.ForeColor=sharePublic.Checked?Color.Orange:Muted;
        var key=shareStopping?"share_stopping":shareStateKey=="share_idle"&&!ClientReady?"share_error_connect":shareStateKey;
        shareState.ForeColor=key.StartsWith("share_error")?Color.Salmon:Mint;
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
            bool expected=allowLaunch && tile.Installed;
            if(tile.Enabled!=expected)
                throw new InvalidDataException($"Browser {tile.Text} ({stage}) Enabled={tile.Enabled}, expected {expected}, installed={tile.Installed}, ready={ClientReady}, panel={browser.Enabled}");
            if(tile.Width<=0 || tile.Width!=tile.Height)
                throw new InvalidDataException($"Browser {tile.Text} ({stage}) expected a square, got {tile.Width}x{tile.Height} at {tile.DeviceDpi} DPI");
        }
    }
    internal void TestTorViews()
    {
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
        if(CodeOf(country)!="DO" || CodeOf(mainCountry)!="DO" || CodeOf(moatCountry)!="CA" || BrowserChoice()!="BraveTor")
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
        CheckBrowserState("connected, directory selected",true,false);
        Navigate(2);
        FitForms();
        browser.PerformLayout();
        CheckBrowserState("connected, browser tab selected",true,false);
        Receive(JsonSerializer.Serialize(new{state="rechecking",detail="DNS / HTTPS"}));
        CheckBrowserState("rechecking",false,false);
        if(ClientReady || publishOnion.Enabled || !disconnect.Enabled)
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
        if(publishOnion.Enabled||shareStart.Enabled)throw new InvalidDataException("relay");
        CheckBrowserState("relay",false,false);
    }
}
