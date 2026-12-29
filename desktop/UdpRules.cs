using System.Diagnostics;
using System.Net;
using System.Runtime.InteropServices;

namespace TorSystemController;

internal sealed record UdpRule(string Profile,string App,string Host,int Port);
internal sealed record AppChoice(string Path,string Label)
{
    public override string ToString()=>Label;
}
internal sealed record UdpEndpoint(string Host,int Port)
{
    public override string ToString()=>Host+":"+Port;
}

internal static class UdpSources
{
    [DllImport("privacier-wfp.dll",ExactSpelling=true,CharSet=CharSet.Unicode)]
    [DefaultDllImportSearchPaths(DllImportSearchPath.AssemblyDirectory | DllImportSearchPath.System32)]
    static extern uint RecentUDP(string path,[Out] uint[] pairs,uint capacity,out uint count);

    internal static IEnumerable<AppChoice> Running(ISet<string>? names=null){
        var apps=new Dictionary<string,AppChoice>(StringComparer.OrdinalIgnoreCase);
        using var self=Process.GetCurrentProcess();
        int session=self.SessionId;
        foreach(var p in Process.GetProcesses()){
            using(p){
                try{
                    if(p.SessionId!=session || (names!=null && !names.Contains(p.ProcessName)))continue;
                    var file=p.MainModule?.FileName;
                    if(file==null || file.StartsWith(@"\\") || !file.EndsWith(".exe",StringComparison.OrdinalIgnoreCase))continue;
                    apps.TryAdd(file,new AppChoice(file,Path.GetFileName(file)+"  ·  "+file));
                }catch(Exception){ /* The process has exited or has protected metadata. */ }
            }
        }
        return apps.Values.OrderBy(a=>a.Label,StringComparer.OrdinalIgnoreCase);
    }
    internal static List<UdpEndpoint> FromHistory(string path){
        var list=new List<UdpEndpoint>();
        uint[] data=new uint[128];
        if(RecentUDP(path,data,64,out var count)!=0)return list;
        for(int i=0;i<Math.Min(64,(int)count);i++){
            uint ip=data[2*i];
            string host=$"{ip>>24}.{(ip>>16)&255}.{(ip>>8)&255}.{ip&255}";
            int port=(int)data[2*i+1];
            if(Parse(host,port) is UdpEndpoint ep)list.Add(ep);
        }
        return list;
    }
    internal static UdpEndpoint? Parse(string input,int port){
        string raw=input.Trim();
        if(raw.Length==0 || raw.Length>4096 || raw.IndexOfAny(new[]{'\r','\n','\t','\\'})>=0)return null;
        bool url=raw.Contains("://");
        if(!Uri.TryCreate(url?raw:"https://"+raw,UriKind.Absolute,out var u) ||
            u.Scheme is not ("https" or "http" or "udp") || u.UserInfo!="" || u.IsLoopback)return null;
        string host;
        try{host=u.IdnHost.TrimEnd('.').ToLowerInvariant();}catch(UriFormatException){return null;}
        if(host.Length==0 || host.Length>253)return null;
        if(IPAddress.TryParse(host,out var address)){
            var a=address.GetAddressBytes();
            if(a.Length!=4 || a[0] is 0 or 10 or 127 or >=224 ||
                a[0]==100 && a[1] is >=64 and <=127 ||
                a[0]==169 && a[1]==254 || a[0]==172 && a[1] is >=16 and <=31 ||
                a[0]==192 && (a[1]==168 || a[1]==0 && a[2] is 0 or 2 || a[1]==88 && a[2]==99) ||
                a[0]==198 && (a[1] is 18 or 19 || a[1]==51 && a[2]==100) ||
                a[0]==203 && a[1]==0 && a[2]==113)return null;
            host=address.ToString();
        }else{
            var labels=host.Split('.');
            if(labels.Length<2 || labels[^1] is "onion" or "local" or "localhost" or "internal" or "invalid" or "test" or "example" or "arpa" or "home" or "lan" ||
               labels[^1].Length<2 || !char.IsAsciiLetter(labels[^1][0]) ||
               labels.Any(s=>s.Length is 0 or >63 || s.StartsWith('-') || s.EndsWith('-') ||
                            s.Any(c=>!char.IsAsciiLetterOrDigit(c)&&c!='-')))return null;
        }
        // An explicit port in the original address takes precedence over the preset.
        string authority=(url?raw[(raw.IndexOf("://",StringComparison.Ordinal)+3)..]:raw).Split('/','?','#')[0];
        if(authority.Contains(':')){
            if(!int.TryParse(authority.Split(':')[^1],out port))return null;
        }
        return port is <1 or >65535 or 53 or 853?null:new(host,port);
    }
}

internal sealed partial class Dashboard
{
    readonly List<UdpRule> udpRules=new();
    string udpProfile="off";
    bool udpDirty;
    Action resetUdp=()=>{};
    static readonly string[] udpProfiles={"off","custom","stream","music","game","calls"};
    static (int Port,string[] Hosts,string[] Apps) Suggestions(string name)=>name switch{
        "stream"=>(443,new[]{"www.youtube.com","www.twitch.tv","www.netflix.com","www.paramountplus.com","www.disneyplus.com"},UdpProgram.For("stream").Select(p=>Path.GetFileNameWithoutExtension(p.Exe)).ToArray()),
        "music"=>(443,new[]{"open.spotify.com","music.apple.com","music.youtube.com"},UdpProgram.For("music").Select(p=>Path.GetFileNameWithoutExtension(p.Exe)).ToArray()),
        "game"=>(27015,Array.Empty<string>(),UdpProgram.For("game").Select(p=>Path.GetFileNameWithoutExtension(p.Exe)).ToArray()),
        "calls"=>(3478,Array.Empty<string>(),new[]{"discord","zoom","ms-teams","signal"}),
        _=>(3478,Array.Empty<string>(),Array.Empty<string>())
    };
    void LoadUdp(Preferences settings){
        udpRules.Clear();
        if(settings.UDPRules!=null)udpRules.AddRange(settings.UDPRules);
        udpProfile=udpProfiles.Contains(settings.UDPProfile)?settings.UDPProfile:"off";
        if(!string.IsNullOrWhiteSpace(settings.UDP)){
            udpProfile="custom";
            foreach(string part in settings.UDP.Split(',',StringSplitOptions.RemoveEmptyEntries|StringSplitOptions.TrimEntries)){
                if(IPEndPoint.TryParse(part,out var ip))
                    udpRules.Add(new("custom","",ip.Address.ToString(),ip.Port));
            }
        }
        udpDirty=false;
    }

    void BuildUdp(){
        var buttons=new Dictionary<string,Button>();
        var hint=Note("");
        var state=Caption("");
        var targets=new ThemeComboBox{Width=D(310),DropDownStyle=ComboBoxStyle.DropDown,MaxLength=4096,AccessibleName=T("udp_target")};
        var port=new NumericUpDown{Width=D(86),Minimum=1,Maximum=65535,AccessibleName="UDP"};
        var app=new ThemeComboBox{Width=D(370),DropDownWidth=D(650),DropDownStyle=ComboBoxStyle.DropDownList,AccessibleName=T("udp_process")};
        var running=ButtonFor(T("udp_process"));
        var file=ButtonFor(T("udp_file"));
        var recent=ButtonFor(T("udp_recent"));
        var detect=ButtonFor(T("udp_detect"));
        var list=new ThemeListBox{Height=D(90),IntegralHeight=false,HorizontalScrollbar=true,
            BackColor=Skin.Rail,ForeColor=Skin.Text,BorderStyle=BorderStyle.FixedSingle,AccessibleName=T("udp_list")};
        var add=ButtonFor(T("udp_add"),true);
        var remove=ButtonFor(T("udp_remove"));
        var clear=ButtonFor(T("udp_clear"));
        var edit=ButtonFor(T("udp_edit"));
        var details=Note("");
        var all=new AppChoice("",T("udp_any"));
        var services=new Dictionary<UdpService,Button>();
        var addService=Row();
        var serviceNote=Note(T("udp_service_note"));
        var programBar=Row();
        var programNote=Note(T("udp_program_note"));
        var installed=new List<AppChoice>();
        var chooser=Row(Caption(T("udp_process_label")),app,running,file,recent,detect);
        var entry=Row(Caption(T("udp_target")),targets,Caption("UDP"),port,add);
        var actions=Row(edit,remove,clear);
        var warning=Note(T("udp_warning"));
        warning.ForeColor=Skin.Amber;
        var interaction=new Control[]{chooser,entry,actions,list,details,warning};
        AppChoice SelectedApp()=>app.SelectedItem as AppChoice??all;
        UdpRule[] Group()=>udpRules.Where(r=>r.Profile==udpProfile).ToArray();
        void LoadApps(string chosen,bool refresh){
            app.Items.Clear();
            app.Items.Add(all);
            var favorites=Suggestions(udpProfile).Apps;
            var seen=new HashSet<string>(StringComparer.OrdinalIgnoreCase);
            foreach(var item in installed)
                if(seen.Add(item.Path))app.Items.Add(item);
            if(refresh){
                foreach(var choice in UdpSources.Running().OrderByDescending(c=>
                    favorites.Contains(Path.GetFileNameWithoutExtension(c.Path),StringComparer.OrdinalIgnoreCase)))
                    if(seen.Add(choice.Path))app.Items.Add(choice);
            }
            int at=app.Items.Cast<AppChoice>().ToList().FindIndex(x=>string.Equals(x.Path,chosen,StringComparison.OrdinalIgnoreCase));
            if(at<0)at=app.Items.Add(new AppChoice(chosen,Path.GetFileName(chosen)+"  ·  "+chosen));
            app.SelectedIndex=at;
        }
        UdpRule? editing=null;
        void ShowPrograms(string group){
            while(programBar.Controls.Count>0)programBar.Controls[0].Dispose();
            var programs=UdpProgram.For(group);
            programNote.Visible=programBar.Visible=programs.Length!=0;
            installed=UdpProgram.Installed(group,udpRules);
            foreach(var program in programs){
                var found=installed.Where(p=>program.Matches(p.Path)).ToArray();
                var tile=ButtonFor((found.Length>0?"✓  ":"")+program.Title);
                tile.AccessibleName=program.Title+"  "+program.Exe;
                tile.BackColor=found.Length>0?Skin.Soft:Skin.Control;
                tile.Click+=async (_,_)=>{
                    if(active || busy || group!=udpProfile || !addService.Enabled)return;
                    found=installed.Where(p=>program.Matches(p.Path) && File.Exists(p.Path)).ToArray();
                    var choice=found.Length==1?found[0]:null;
                    if(choice==null){
                        using var picker=new OpenFileDialog{Title=program.Title+" · "+program.Exe,FileName=program.Exe,
                            Filter=program.Title+" ("+program.Exe+")|"+program.Exe,CheckFileExists=true};
                        if(found.Length>0)picker.InitialDirectory=Path.GetDirectoryName(found[0].Path);
                        if(picker.ShowDialog(this)!=DialogResult.OK || !program.Matches(picker.FileName))return;
                        choice=new(picker.FileName,program.Exe+"  ·  "+picker.FileName);
                        if(!installed.Any(a=>a.Path.Equals(choice.Path,StringComparison.OrdinalIgnoreCase)))installed.Add(choice);
                        tile.Text="✓  "+program.Title;
                        tile.BackColor=Skin.Soft;
                    }
                    if(active || busy || group!=udpProfile || tile.IsDisposed)return;
                    editing=null;add.Text=T("udp_add");
                    targets.SelectedIndex=-1;targets.Text="";
                    port.Value=Suggestions(group).Port;
                    LoadApps(choice.Path,false);
                    RefreshList();
                    var service=UdpService.Catalog.FirstOrDefault(x=>x.Group==group && x.Name==program.Service);
                    if(service!=null)await ApplyService(service,choice);
                    else recent.PerformClick();
                };
                programBar.Controls.Add(tile);
            }
        }
        void RefreshList(){
            list.Items.Clear();
            var rules=Group();
            foreach(var rule in rules){
                string program=rule.App==""?T("udp_any"):Path.GetFileName(rule.App);
                list.Items.Add($"  {program}    →    {rule.Host}    ·    UDP {rule.Port}     {rule.App}");
            }
            list.FitContent();
            state.Text=T("udp_list")+"   ·   "+rules.Length+" / 12";
            edit.Enabled=remove.Enabled=false;
            clear.Enabled=rules.Length!=0;
            add.Enabled=rules.Length<12 || list.SelectedIndex>=0;
            foreach(var pair in services){
                var preset=pair.Key;
                bool selected=rules.Any(r=>r.Port==UdpService.Port && r.App!="" && preset.Matches(r.Host));
                pair.Value.BackColor=selected?Skin.Teal:Skin.Control;
                pair.Value.Text=(selected?"✓  ":"+  ")+preset.Name;
                pair.Value.Enabled=rules.Length<12;
            }
            foreach(var pair in buttons){
                int n=udpRules.Count(r=>r.Profile==pair.Key);
                pair.Value.Text=T("udp_"+pair.Key)+(n>0?"  ·  "+n:"");
                pair.Value.BackColor=pair.Key==udpProfile?Skin.Teal:Skin.Control;
            }
            FitForms();
        }
        recent.Enabled=false;
        void SelectProfile(string name){
            udpProfile=name;
            editing=null;
            add.Text=T("udp_add");
            var preset=Suggestions(name);
            targets.Items.Clear();targets.Text="";
            targets.Items.AddRange(preset.Hosts);
            port.Value=preset.Port;
            ShowPrograms(name);
            LoadApps(installed.FirstOrDefault()?.Path??"",false);
            if(installed.Count==0)details.Text=T("udp_detail");
            hint.Text=T("udp_hint_"+name);
            bool on=name!="off";
            detect.Visible=preset.Apps.Length>0;
            foreach(var c in interaction)c.Visible=on;
            state.Visible=on;
            bool media=name is "stream" or "music";
            addService.Visible=serviceNote.Visible=media;
            foreach(var pair in services)pair.Value.Visible=pair.Key.Group==name;
            RefreshList();
        }
        async Task ApplyService(UdpService service,AppChoice program){
            if(program.Path=="" || !File.Exists(program.Path)){details.Text=T("udp_quic");return;}
            addService.Enabled=false;
            try{
                var cached=await service.CachedMedia();
                if(addService.IsDisposed || !security.Enabled || udpProfile!=service.Group || active || busy)return;
                var rows=Group();
                var candidates=service.Rules(program.Path,cached).Where(r=>!rows.Any(existing=>
                    r.Port==existing.Port && r.Host.Equals(existing.Host,StringComparison.OrdinalIgnoreCase) &&
                    (existing.App=="" || r.App.Equals(existing.App,StringComparison.OrdinalIgnoreCase)))).Take(Math.Max(0,12-rows.Length)).ToList();
                if(candidates.Count==0){details.Text=T("udp_duplicate");return;}
                var preview=service.Name+"  ·  UDP 443\n"+program.Path+"\n\n"+string.Join("\n",candidates.Select(r=>r.Host));
                if(MessageBox.Show(this,preview+"\n\n"+T("udp_service_review"),T("udp_title"),
                    MessageBoxButtons.YesNo,MessageBoxIcon.Warning,MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
                if(addService.IsDisposed || !security.Enabled || udpProfile!=service.Group || active || busy)return;
                udpRules.AddRange(candidates);
                LoadApps(program.Path,false);
                FinishEdit();
                details.Text=service.Name+"   ·   "+program.Path;
            }finally{if(!addService.IsDisposed)addService.Enabled=true;}
        }
        foreach(var service in UdpService.Catalog){
            var button=ButtonFor(service.Name);
            services.Add(service,button);
            addService.Controls.Add(button);
            button.Click+=(_,_)=>{
                var menu=Skin.Menu();
                var seen=new HashSet<string>(StringComparer.OrdinalIgnoreCase);
                foreach(var choice in new[]{SelectedApp()}.Concat(service.Applications())){
                    if(choice.Path=="" || !seen.Add(choice.Path))continue;
                    menu.Items.Add(choice.Label,null,async (_,_)=>await ApplyService(service,choice));
                }
                menu.Items.Add(T("udp_file")+"…",null,async (_,_)=>{
                    using var dlg=new OpenFileDialog{Filter=T("udp_file")+" (*.exe)|*.exe",CheckFileExists=true};
                    if(dlg.ShowDialog(this)==DialogResult.OK)
                        await ApplyService(service,new AppChoice(dlg.FileName,Path.GetFileName(dlg.FileName)));
                });
                menu.Closed+=(_,_)=>{if(IsHandleCreated && !IsDisposed)BeginInvoke(new Action(menu.Dispose));else menu.Dispose();};
                menu.Show(button,0,button.Height);
            };
        }
        foreach(string name in udpProfiles){
            var button=ButtonFor("");
            button.Click+=(_,_)=>{if(udpProfile!=name)udpDirty=true;SelectProfile(name);};
            buttons[name]=button;
        }
        resetUdp=()=>{udpDirty=udpDirty || udpProfile!="off";SelectProfile("off");};
        running.Click+=(_,_)=>{
            string chosen=SelectedApp().Path;
            ShowPrograms(udpProfile);
            LoadApps(chosen,true);
            FitForms();
            app.DroppedDown=true;
        };
        file.Click+=(_,_)=>{
            using var picker=new OpenFileDialog{Filter=T("udp_file")+" (*.exe)|*.exe",CheckFileExists=true,Multiselect=false};
            if(picker.ShowDialog(this)==DialogResult.OK)LoadApps(picker.FileName,false);
        };
        app.SelectedIndexChanged+=(_,_)=>{
            recent.Enabled=SelectedApp().Path!="";
            details.Text=recent.Enabled?SelectedApp().Path:T("udp_detail");
        };
        detect.Click+=async (_,_)=>{
            string group=udpProfile;
            var suggested=Suggestions(group);
            detect.Enabled=false;
            try{
                var proposals=await Task.Run(()=>{
                    var found=new List<UdpRule>();
                    foreach(var process in UdpSources.Running().Where(p=>
                        suggested.Apps.Contains(Path.GetFileNameWithoutExtension(p.Path),StringComparer.OrdinalIgnoreCase)).Take(8)){
                        foreach(var ep in UdpSources.FromHistory(process.Path)){
                            if(UdpProgram.SuggestedPort(group,ep.Port,suggested.Port))found.Add(new UdpRule(group,process.Path,ep.Host,ep.Port));
                        }
                    }
                    return found;
                });
                if(detect.IsDisposed || group!=udpProfile || !security.Enabled || active || busy)return;
                var candidates=proposals.Where(r=>!Group().Any(row=>row.Host==r.Host && row.Port==r.Port &&
                    (row.App=="" || r.App.Equals(row.App,StringComparison.OrdinalIgnoreCase)))).Distinct().Take(12-Group().Length).ToList();
                if(candidates.Count==0){details.Text=T("udp_empty");return;}
                string preview=string.Join("\n",candidates.Select(r=>r.App+"  →  "+r.Host+":"+r.Port));
                if(MessageBox.Show(this,T("udp_review")+"\n\n"+preview,"UDP",MessageBoxButtons.YesNo,
                    MessageBoxIcon.Question,MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
                if(detect.IsDisposed || group!=udpProfile || !security.Enabled || active || busy)return;
                udpRules.AddRange(candidates);
                FinishEdit();
            }catch(Exception){if(!details.IsDisposed)details.Text=T("udp_empty");}
            finally{if(!detect.IsDisposed)detect.Enabled=true;}
        };
        recent.Click+=async (_,_)=>{
            string program=SelectedApp().Path,group=udpProfile;
            recent.Enabled=false;
            try{
                var endpoints=await Task.Run(()=>UdpSources.FromHistory(program));
                if(targets.IsDisposed || group!=udpProfile || program!=SelectedApp().Path)return;
                targets.Items.Clear();
                targets.Items.AddRange(endpoints.Cast<object>().ToArray());
                targets.Items.AddRange(Suggestions(group).Hosts);
                details.Text=T(endpoints.Count==0?"udp_empty":"udp_recent_note");
                if(endpoints.Count>0)targets.DroppedDown=true;
            }catch(Exception){if(!details.IsDisposed)details.Text=T("udp_empty");}
            finally{if(!recent.IsDisposed)recent.Enabled=SelectedApp().Path!="";}
        };
        targets.SelectionChangeCommitted+=(_,_)=>{
            if(targets.SelectedItem is UdpEndpoint item)port.Value=item.Port;
            else port.Value=Suggestions(udpProfile).Port;
        };
        list.SelectedIndexChanged+=(_,_)=>edit.Enabled=remove.Enabled=list.SelectedIndex>=0;
        edit.Click+=(_,_)=>{
            if(list.SelectedIndex<0)return;
            editing=Group()[list.SelectedIndex];
            LoadApps(editing.App,false);
            targets.Text=editing.Host;
            port.Value=Math.Clamp(editing.Port,1,65535);
            add.Text=T("udp_replace");add.Enabled=true;
            targets.Focus();
        };
        void FinishEdit(){
            editing=null;
            targets.Text="";targets.SelectedIndex=-1;
            add.Text=T("udp_add");
            udpDirty=true;
            RefreshList();
        }
        add.Click+=(_,_)=>{
            var endpoint=UdpSources.Parse(targets.Text,(int)port.Value);
            if(endpoint==null){MessageBox.Show(this,T("udp_invalid"),"UDP");return;}
            string program=SelectedApp().Path;
            if(endpoint.Port==443 && program==""){MessageBox.Show(this,T("udp_quic"),"UDP");return;}
            var rule=new UdpRule(udpProfile,program,endpoint.Host,endpoint.Port);
            if(Group().Any(r=>r!=editing && r.Host==rule.Host && r.Port==rule.Port &&
                (program=="" || r.App=="" || r.App.Equals(program,StringComparison.OrdinalIgnoreCase)))){
                MessageBox.Show(this,T("udp_duplicate"),"UDP");return;
            }
            if(editing!=null)udpRules.Remove(editing);
            udpRules.Add(rule);
            FinishEdit();
        };
        remove.Click+=(_,_)=>{
            if(list.SelectedIndex<0)return;
            udpRules.Remove(Group()[list.SelectedIndex]);
            FinishEdit();
        };
        clear.Click+=(_,_)=>{
            udpRules.RemoveAll(r=>r.Profile==udpProfile);
            FinishEdit();
        };
        AddSection(security,T("udp_title"),Row(buttons.Values.ToArray()),hint,programNote,programBar,addService,serviceNote,chooser,entry,details,state,list,actions,warning);
        SelectProfile(udpProfile);
    }

    bool ConfirmUdp(){
        var selected=udpRules.Where(r=>r.Profile==udpProfile).ToArray();
        if(selected.Length==0){
            if(udpProfile!="off" && udpDirty)
                return MessageBox.Show(this,T("udp_none"),"UDP",MessageBoxButtons.YesNo,MessageBoxIcon.Information,
                    MessageBoxDefaultButton.Button2)==DialogResult.Yes;
            return true;
        }
        bool scoped=policy.SelectedIndex==0 || selected.Any(r=>r.App!="");
        bool change=scoped && policies[policy.SelectedIndex]!="scoped";
        string message=T("direct")+"\n\n"+T("udp_"+udpProfile)+"\n"+
            string.Join("\n",selected.Select(r=>(r.App==""?T("udp_any"):Path.GetFileName(r.App))+"  →  "+r.Host+":"+r.Port))+
            (change?"\n\n"+T("udp_change"):"");
        if(MessageBox.Show(this,message,"UDP",MessageBoxButtons.YesNo,MessageBoxIcon.Warning,MessageBoxDefaultButton.Button2)!=DialogResult.Yes)
            return false;
        if(change)policy.SelectedIndex=Array.IndexOf(policies,"scoped");
        return true;
    }
}
