using Microsoft.Win32;
using System.Runtime.InteropServices;
using System.Text.Json;

namespace TorSystemController;

// Only change an existing local DWORD under the selected hive. Never rewrite
// a profile, an URL block list or the rest of the Brave policy tree.
internal static class BravePolicy
{
    internal const string Key=@"SOFTWARE\Policies\BraveSoftware\Brave";
    const string Backup=@"Software\Privacier\BraveRestore";
    const string Value="TorDisabled";
    [DllImport("netapi32.dll",CharSet=CharSet.Unicode)]
    static extern int NetGetJoinInformation(string? server,out IntPtr name,out int status);
    [DllImport("netapi32.dll")]
    static extern int NetApiBufferFree(IntPtr buffer);
    internal static bool Managed(){
        var result=NetGetJoinInformation(null,out IntPtr name,out int status);
        if(name!=IntPtr.Zero)NetApiBufferFree(name);
        if(result!=0 || status==3)return true;
        using var enrollments=Registry.LocalMachine.OpenSubKey(@"SOFTWARE\Microsoft\Provisioning\OMADM\Accounts");
        using var cloudJoin=Registry.LocalMachine.OpenSubKey(@"SYSTEM\CurrentControlSet\Control\CloudDomainJoin\JoinInfo");
        return (enrollments?.SubKeyCount??0)>0 || (cloudJoin?.SubKeyCount??0)>0;
    }
    static RegistryKey Root(bool machine)=>machine?Registry.LocalMachine:Registry.CurrentUser;
    internal static string Hive(bool machine)=>machine?"HKLM":"HKCU";
    static int? Read(RegistryKey? key){
        object? raw=key?.GetValue(Value,null,RegistryValueOptions.DoNotExpandEnvironmentNames);
        if(raw==null)return null;
        if(raw is int n && (n==0 || n==1) && key!.GetValueKind(Value)==RegistryValueKind.DWord)return n;
        return -1;
    }
    internal static int? Read(bool machine){
        using var key=Root(machine).OpenSubKey(Key);
        return Read(key);
    }
    internal static bool Saved(bool machine){
        using var key=Registry.CurrentUser.OpenSubKey(Backup);
        return key?.GetValue(Hive(machine)) is int prior && prior==1;
    }
    internal static bool Change(bool machine,bool undo){
        if(Managed())return false;
        using var key=Root(machine).OpenSubKey(Key,writable:true);
        int expected=undo?0:1, target=undo?1:0;
        if(key==null || Read(key)!=expected || (undo&&!Saved(machine)))return false;
        using var backup=Registry.CurrentUser.CreateSubKey(Backup);
        if(!undo){
            backup.SetValue(Hive(machine),expected,RegistryValueKind.DWord);
            backup.Flush();
        }
        if(Read(key)!=expected)return false;
        key.SetValue(Value,target,RegistryValueKind.DWord);
        key.Flush();
        if(Read(key)!=target)return false;
        if(undo)backup.DeleteValue(Hive(machine),false);
        return true;
    }
}

internal sealed partial class Dashboard
{
    readonly ComboBox onionBrowser=new(){Width=270,DropDownStyle=ComboBoxStyle.DropDownList};
    readonly ComboBox braveScope=new(){Width=222,DropDownStyle=ComboBoxStyle.DropDownList};
    readonly Label bravePolicyStatus=LabelFor("");
    readonly Button braveEnable=ButtonFor("",true),braveUndo=ButtonFor(""),braveRefresh=ButtonFor("");
    readonly List<BrowserTile> launchButtons=new();
    static readonly string[] onionApps={"BraveTor","Firefox","system","BraveProxy"};
    static bool BraveInstalled()=>BrowserTile.Locate("Brave")!=null;
    string BrowserChoice()=>onionBrowser.SelectedIndex is >=0 and <4?onionApps[onionBrowser.SelectedIndex]:"system";
    string BrowserLabel(string name)=>name switch{"BraveTor"=>"Brave · Tor","BraveProxy"=>T("brave_legacy"),"Firefox"=>"Firefox · SOCKS5",_=>T("default_browser")};
    void InitBrowsers(){
        braveScope.SelectedIndexChanged+=(_,_)=>{if(current==2)ReadBravePolicy();};
        braveRefresh.Click+=(_,_)=>ReadBravePolicy();
        braveEnable.Click+=(_,_)=>ChangeBrave(false);
        braveUndo.Click+=(_,_)=>ChangeBrave(true);
    }
    void BuildBrowser(Preferences s){
        launchButtons.Clear();
        foreach(string name in new[]{"BraveTor","Firefox","Brave","Chrome","Edge"}){
            var button=new BrowserTile(name,T("browser_missing"),D(120));
            button.Click+=(_,_)=>OpenIsolatedBrowser(name,"");
            launchButtons.Add(button);
        }
        AddSection(browser,T("browser_launch"),Row(launchButtons.ToArray()),Note(T("browser_info")));
        onionBrowser.Items.Clear();
        foreach(var name in onionApps)onionBrowser.Items.Add(BrowserLabel(name));
        int index=Array.IndexOf(onionApps,s.OnionBrowser);
        onionBrowser.SelectedIndex=index>=0?index:BraveInstalled()?0:2;
        AddSection(browser,T("onion_route"),Row(onionBrowser),Note(T("onion_route_note")));
        int scope=braveScope.SelectedIndex;
        braveScope.Items.Clear();
        braveScope.Items.AddRange(new object[]{T("brave_user")+" (HKCU)",T("brave_computer")+" (HKLM)"});
        if(scope<0){
            try{scope=BravePolicy.Read(true)==1 || BravePolicy.Saved(true)?1:0;}
            catch{scope=0;}
        }
        braveScope.SelectedIndex=scope;
        braveEnable.Text=T("brave_enable");braveUndo.Text=T("brave_restore");braveRefresh.Text=T("brave_refresh");
        braveEnable.Enabled=braveUndo.Enabled=false;
        AddSection(browser,T("brave_policy"),bravePolicyStatus,
            Row(braveScope,braveRefresh,braveEnable,braveUndo),Note(T("brave_policy_note")));
        AddSection(browser,T("browser_privacy"),Choices(Option(fingerprint),Option(cookies),Option(storage)),shortcuts);
        UpdateBrowserControls();
    }
    void UpdateBrowserControls(){
        foreach(var b in launchButtons)b.Enabled=ClientReady && b.Installed;
        onionBrowser.Enabled=shortcuts.Enabled=fingerprint.Enabled=cookies.Enabled=storage.Enabled=save.Enabled;
    }
    void ReadBravePolicy(){
        braveEnable.Enabled=braveUndo.Enabled=false;
        try{
            int? user=BravePolicy.Read(false),machine=BravePolicy.Read(true);
            bool managed=BravePolicy.Managed();
            string State(int? n)=>T(n switch{1=>"brave_blocked",0=>"brave_allowed",null=>"brave_default",_=>"brave_unknown"});
            bravePolicyStatus.Text=$"HKCU   {State(user)}      ·      HKLM   {State(machine)}"+
                (managed?"      ·      "+T("brave_managed"):"");
            bravePolicyStatus.ForeColor=user==1 || machine==1 || managed?Skin.Amber:Mint;
            bool system=braveScope.SelectedIndex==1;
            int? chosen=system?machine:user;
            braveEnable.Enabled=!managed && chosen==1;
            braveUndo.Enabled=!managed && chosen==0 && BravePolicy.Saved(system);
        }catch(Exception e){bravePolicyStatus.Text=e.Message;bravePolicyStatus.ForeColor=Color.Salmon;}
    }
    void ChangeBrave(bool undo){
        bool machine=braveScope.SelectedIndex==1;
        string address=BravePolicy.Hive(machine)+"\\"+BravePolicy.Key+"\\TorDisabled";
        string change=undo?"0 → 1":"1 → 0";
        if(MessageBox.Show(this,T(undo?"brave_undo_confirm":"brave_change_confirm")+"\n\n"+address+"\n"+change+
            "\n\n"+T(machine?"brave_all":"brave_one"),"Brave",MessageBoxButtons.YesNo,MessageBoxIcon.Warning,
            MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
        try{
            bool ok=BravePolicy.Change(machine,undo);
            MessageBox.Show(this,T(ok?"brave_changed":"brave_conflict"),"Brave");
        }catch(Exception e){MessageBox.Show(this,e.Message,"Brave",MessageBoxButtons.OK,MessageBoxIcon.Error);}
        ReadBravePolicy();
    }
    void OpenIsolatedBrowser(string name,string address){
        if(!ClientReady){MessageBox.Show(this,T("onion_connect_first"),Text);return;}
        try{
            if(name is "BraveTor" or "BraveProxy"){
                if((BravePolicy.Read(true)??BravePolicy.Read(false))==1 || (name=="BraveProxy" && BravePolicy.Managed())){
                    Navigate(2);MessageBox.Show(this,T("brave_restricted"),Text);return;
                }
                if(MessageBox.Show(this,T(name=="BraveTor"?"brave_tor_notice":"brave_proxy_notice"),BrowserLabel(name),MessageBoxButtons.OKCancel,
                    MessageBoxIcon.Information,MessageBoxDefaultButton.Button2)!=DialogResult.OK)return;
            }
            if(!ClientReady)return;
            engine.StandardInput.WriteLine(JsonSerializer.Serialize(new{action="open_browser",browser=name,message=address}));
            engine.StandardInput.Flush();
        }catch(Exception e){MessageBox.Show(this,e.Message,Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);}
    }
}
