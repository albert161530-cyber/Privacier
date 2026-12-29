using System.Diagnostics;
using System.Security.Principal;
using System.Text;
using System.Text.Json;
using System.Text.Json.Serialization;

namespace TorSystemController;

internal static class Program
{
    internal static string FileAt(string relative) => Path.Combine(AppContext.BaseDirectory, relative);
    internal static readonly string Home = FindHome();
    static string FindHome()
    {
        var code = new DirectoryInfo(AppContext.BaseDirectory);
        if (code.Parent?.Name == "versions" && Version.TryParse(code.Name, out _) &&
            code.Parent.Parent is DirectoryInfo root && File.Exists(Path.Combine(root.FullName,"tsc-engine.exe")))
            return root.FullName;
        return code.FullName;
    }
    internal static string StateAt(string name) => Path.Combine(Home,name);

    // Only the original installation selects a release. A versioned UI starts its own engine.
    static bool Redirect(string mode)
    {
        if (!string.Equals(Path.TrimEndingDirectorySeparator(Home),
            Path.TrimEndingDirectorySeparator(AppContext.BaseDirectory),StringComparison.OrdinalIgnoreCase)) return false;
        try
        {
            using var selector = Process.Start(new ProcessStartInfo(FileAt("tsc-engine.exe"),
                mode == "repair" ? "select-repair" : "select") {
                UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,
                WorkingDirectory=Home
            })!;
            if (!selector.WaitForExit(300000)) {selector.Kill(true);return false;}
            var value=selector.StandardOutput.ReadToEnd().Trim();
            if(selector.ExitCode!=0 || !System.Text.RegularExpressions.Regex.IsMatch(value,@"^[0-9]+\.[0-9]+\.[0-9]+$"))return false;
            var directory=StateAt(Path.Combine("versions",value));
            var target=Path.Combine(directory,"Privacier.exe");
            if(!File.Exists(target))target=Path.Combine(directory,"TorSystemController.exe");
            if(!File.Exists(target))return false;
            Process.Start(new ProcessStartInfo(target) {
                WorkingDirectory=directory,UseShellExecute=false,Arguments=mode=="serve"?"":"--"+mode
            });
            return true;
        }
        catch(Exception ex)
        {
            File.AppendAllText(StateAt("startup.log"),$"{DateTime.Now:u} {ex}\n");
            return false;
        }
    }
    internal static Dictionary<string,string> ReadMap(string name) =>
        JsonSerializer.Deserialize<Dictionary<string,string>>(File.ReadAllText(FileAt(name)))!;
    // The build renders every locale once before packing. The extracted copy
    // and the update probe still load the catalogs and exercise real forms.
    static int DesktopSelfTest(bool startupOnly, bool progress)
    {
        var elapsed = Stopwatch.StartNew();
        void Report(string step)
        {
            if (progress)
                Console.Error.WriteLine($"Desktop [{elapsed.Elapsed.TotalSeconds:F1}s] {step}");
        }
        try
        {
            Report($"Checking dropdown and text field painting (PID {Environment.ProcessId}, {DateTime.UtcNow:O})");
            ApplicationConfiguration.Initialize();
            ThemePaintChecks.Run(startupOnly);
            Report("Initializing dashboard");
            using (var form = new Dashboard("manual"))
            {
                var labels = ReadMap("locales/languages.json");
                if (labels.Count != 58) throw new InvalidDataException($"Expected 58 languages, got {labels.Count}");
                foreach(var code in labels.Keys){
                    var resource=code=="zh-CN"?"zh":code;
                    var terms=ReadMap($"locales/{resource}.json");
                    for(int view=0;view<12;view++){
                        if(!terms.ContainsKey("left_"+view) || !terms.ContainsKey("page_"+view))
                            throw new InvalidDataException($"Missing view {view} in {code}");
                    }
                }
                if (startupOnly)
                {
                    Report("Checking 58 language choices, packaged catalogs and RTL layout");
                    foreach (var file in Directory.EnumerateFiles(FileAt("locales"), "*.json"))
                    {
                        if (ReadMap(Path.Combine("locales", Path.GetFileName(file))).Count == 0)
                            throw new InvalidDataException("Empty catalog " + Path.GetFileName(file));
                    }
                    // The constructor and TestTorViews also render English and Spanish.
                    form.Render(new Preferences { Language = "ar" });
                }
                else
                {
                    int index = 0;
                    foreach (var language in labels.Keys)
                    {
                        Report($"Rendering locale {++index}/{labels.Count} ({language})");
                        try { form.Render(new Preferences { Language = language }); }
                        catch (Exception ex) { throw new InvalidOperationException("Rendering locale " + language, ex); }
                    }
                }
                Report("Testing views, profile imports, routes and browser state");
                form.TestTorViews();
                Report("Testing native exports and browser pipe");
                BrowserLauncher.CheckBuild();
                Report("Checking donation data");
                if (ReadMap("data/donations.json").Count != 2) throw new InvalidDataException("Invalid data/donations.json");
                Report("Disposing dashboard");
            }
            Report("Desktop checks complete");
            return 0;
        }
        catch (Exception error)
        {
            try { Console.Error.WriteLine(error); } catch { }
            if (!Console.IsErrorRedirected)
            {
                try { File.AppendAllText(StateAt("startup.log"), $"{DateTime.Now:u} {error}\n"); } catch { }
            }
            return 1;
        }
    }

    [STAThread]
    static int Main(string[] args)
    {
        System.Runtime.InteropServices.NativeLibrary.SetDllImportResolver(typeof(Program).Assembly,
            (name,assembly,options)=>name=="privacier-wfp.dll"?
                System.Runtime.InteropServices.NativeLibrary.Load(FileAt(name)):IntPtr.Zero);
        if(args.Length>0 && (args[0]=="--share-host" || args[0]=="--share-client"))
            return ShareLauncher.Run(args);
        if (args.Contains("--self-test"))
        {
            bool progress = args.Contains("--test-progress");
            int status = DesktopSelfTest(args.Contains("--startup-only"), progress);
            // Finish disposal and error handling before exiting the dedicated
            // test process. The parent checks the OS exit code independently.
            if (progress) Console.Error.WriteLine($"Desktop PID {Environment.ProcessId} requesting exit {status} at {DateTime.UtcNow:O}");
            Console.Error.Flush();
            Environment.Exit(status);
            return status;
        }
        ApplicationConfiguration.Initialize();
        try
        {
            var mode = args.Contains("--repair") ? "repair" : args.Contains("--manual") ? "manual" : "serve";
            using var identity = WindowsIdentity.GetCurrent();
            if (!new WindowsPrincipal(identity).IsInRole(WindowsBuiltInRole.Administrator))
            {
                Process.Start(new ProcessStartInfo(Environment.ProcessPath!) {
                    UseShellExecute = true, Verb = "runas", WorkingDirectory = AppContext.BaseDirectory,
                    Arguments = (mode == "serve" ? "" : "--" + mode) + (args.Contains("--original")?" --original":"")
                });
                return 0;
            }
            if (!args.Contains("--original") && Redirect(mode))return 0;
            Application.Run(new Dashboard(mode));
            return 0;
        }
        catch (Exception error)
        {
            try { File.AppendAllText(StateAt("startup.log"), $"{DateTime.Now:u} {error}\n"); } catch { }
            MessageBox.Show(error.Message,"Privacier");
            return 1;
        }
    }
}

internal sealed class Preferences
{
    public string RouteMode {get;set;} = "tor";
    public string XraySecret {get;set;} = "";
    public string XrayExitIP {get;set;} = "";
    public string OnionBrowser {get;set;} = "";
    public string Language {get;set;} = "en";
    public string KillSwitch {get;set;} = "auto";
    public string Adapter {get;set;} = "AUTO";
    public string Country {get;set;} = "";
    public string BridgeMode {get;set;} = "direct";
    public string Bridges {get;set;} = "";
    public string MoatCountry {get;set;} = "";
    public string MoatTransport {get;set;} = "auto";
    public string NodeMode {get;set;} = "off";
    public string NodeNickname {get;set;} = "PrivacierRelay";
    public string NodeContact {get;set;} = "";
    public string LyrebirdPath {get;set;} = "";
    public int ORPort {get;set;} = 11443;
    public int Obfs4Port {get;set;} = 11444;
    public string UDP {get;set;} = "";
    public string UDPProfile {get;set;} = "off";
    public List<UdpRule>? UDPRules {get;set;}
    public bool AutoStart {get;set;}
    public bool AutoConnect {get;set;}
    public bool CurlOnion {get;set;}
    public bool Isolate {get;set;} = true;
    public bool Cookies {get;set;} = true;
    public bool Storage {get;set;} = true;
    public bool Fingerprint {get;set;} = true;
    public bool TorUpdates {get;set;} = true;
    public bool AppUpdates {get;set;} = true;
    public bool Translate {get;set;}
}
internal record EngineEvent(
    [property:JsonPropertyName("state")] string State,
    [property:JsonPropertyName("detail")] string Detail,
    [property:JsonPropertyName("settings")] Preferences? Settings,
    [property:JsonPropertyName("paused")] string? Paused);

// A non-activating, silent banner does not depend on Windows notification sounds.
internal sealed class RiskBanner : Form
{
    protected override bool ShowWithoutActivation => true;
    protected override CreateParams CreateParams {
        get { var p=base.CreateParams; p.ExStyle|=0x08000000; return p; }
    }
    readonly System.Windows.Forms.Timer timer=new(){Interval=9000};
    internal RiskBanner(string text){
        FormBorderStyle=FormBorderStyle.None;ShowInTaskbar=false;TopMost=true;
        BackColor=Skin.RedWash;StartPosition=FormStartPosition.Manual;
        ClientSize=new Size(395,120);
        var bounds=Screen.PrimaryScreen!.WorkingArea;
        Location=new Point(bounds.Right-Width-18,bounds.Bottom-Height-18);
        Controls.Add(new ThemeLabel{Text=text,Font=new Font("Segoe UI",11,FontStyle.Bold),Dock=DockStyle.Fill,
            ForeColor=Color.White,Padding=new Padding(15),TextAlign=ContentAlignment.MiddleLeft});
        timer.Tick+=(_,_)=>Close();FormClosed+=(_,_)=>timer.Dispose();timer.Start();
    }
}

internal sealed record LanguageOption(string Code, string Native, string Localized)
{
    public string Label => Native==Localized?$"{Native} ({Code})":$"{Native}  |  {Localized} ({Code})";
    public override string ToString() => Label;
}

internal sealed partial class Dashboard : Form
{
    static readonly Color Ink=Skin.Ink,Card=Skin.Card,Mint=Skin.Mint,Muted=Skin.Quiet;
    readonly Dictionary<string,string> languages = Program.ReadMap("locales/languages.json");
    readonly Dictionary<string,string> words = Program.ReadMap("locales/en.json");
    readonly Process engine = new();
    readonly string mode;
    readonly Label status = LabelFor("…",24), detail = LabelFor("",10);
    readonly Button connect = ButtonFor("",true), disconnect = ButtonFor(""), repair = ButtonFor(""),
        save = ButtonFor("",true), check = ButtonFor(""), shortcuts = ButtonFor("");
    static readonly string[] policies={"auto","urgent","silent","gui","scoped"};
    readonly ComboBox policy=new ThemeComboBox(){Width=340,DropDownStyle=ComboBoxStyle.DropDownList};
    readonly Button panic=ButtonFor("Kill switch"),unlock=ButtonFor("");
    readonly Label policyInfo=LabelFor("");
    bool sealedNetwork,automaticGuard,armed;

    readonly FlowLayoutPanel basic = Panel(), advanced = Panel(), browser = Panel(), publisher = Panel(), donate = Panel();
    readonly TextBox onionFolder = new ThemeTextBox(){Width=520,ReadOnly=true};
    readonly Button chooseOnionFolder = ButtonFor(""), publishOnion = ButtonFor("",true),
        stopOnion = ButtonFor(""), copyOnion = ButtonFor("");
    readonly Label onionStatus = LabelFor("");
    readonly TextBox customOnionAddress = new ThemeTextBox(){Width=520,PlaceholderText="http://… .onion/"};
    readonly Button openCustomOnion = ButtonFor("");
    bool onionSiteRunning;
    string currentOnionAddress = "";
    readonly SearchField languageField;
    readonly TextBox languageSearch = new ThemeTextBox(){Width=355,PlaceholderText="Search by language or code"};
    readonly ComboBox language = new ThemeComboBox(){DropDownStyle=ComboBoxStyle.DropDownList,Width=285};
    string dnsCheck="", dnsStats="", networkReport="";
    void ShowNetworkReport() => network.Text=(dnsCheck==""?"":T(dnsCheck)+Environment.NewLine+dnsStats+Environment.NewLine+Environment.NewLine)+networkReport;
    readonly TextBox network = new ThemeTextBox(){ReadOnly=true,Multiline=true,WordWrap=false,ScrollBars=ScrollBars.Both,Dock=DockStyle.Fill,BackColor=Card,ForeColor=Muted,Font=new Font("Consolas",10)};
    readonly ComboBox bridgeMode = new ThemeComboBox(){Width=310,DropDownStyle=ComboBoxStyle.DropDownList};
    readonly TextBox bridges = new ThemeTextBox(){Width=620,Height=90,Multiline=true,ScrollBars=ScrollBars.Vertical};
    readonly ComboBox moatTransport = new ThemeComboBox(){Width=200,DropDownStyle=ComboBoxStyle.DropDownList};
    readonly ComboBox nodeMode = new ThemeComboBox(){Width=200,DropDownStyle=ComboBoxStyle.DropDownList};
    readonly TextBox nodeNickname = new ThemeTextBox(){Width=200,MaxLength=19,Text="PrivacierRelay"};
    readonly TextBox nodeContact = new ThemeTextBox(){Width=300,MaxLength=254};
    readonly TextBox lyrebirdPath = new ThemeTextBox(){Width=420};
    readonly Button pickLyrebird = ButtonFor("Browse");
    readonly TextBox orPort = new ThemeTextBox(){Width=90,Text="11443",MaxLength=5};
    readonly TextBox obfs4Port = new ThemeTextBox(){Width=90,Text="11444",MaxLength=5};
    static readonly string[] bridgeModes={"direct","moat","manual"};
    static readonly string[] moatTransports={"auto","vanilla","obfs4","snowflake","webtunnel","meek_lite"};
    static readonly string[] nodeModes={"off","relay","bridge"};
    static readonly string[] languagePriority={"en","es","zh-CN","zh-TW","hi","ar","pt","fr","ru","bn","ur","id","de","ja","ko","tr","vi","fa","it","uk","pl","nl","ms","tl","th","sw","ta","te","mr","pa","kk","uz","az","ca","he","el","ro","cs","sv","no","da","fi","hu","bg","sr","hr","sk","sl","lt","lv","et","be","my","ka","hy","ku","ps","am"};
    static readonly Dictionary<string,string> languageEnglish=new(){
        ["en"]="English",["es"]="Spanish",["zh-CN"]="Chinese (Simplified)",["zh-TW"]="Chinese (Traditional)",["hi"]="Hindi",["ar"]="Arabic",["pt"]="Portuguese",["ru"]="Russian",["fr"]="French",["de"]="German",["ja"]="Japanese",["ko"]="Korean",["fa"]="Persian / Farsi",["tr"]="Turkish",["it"]="Italian",["id"]="Indonesian",["vi"]="Vietnamese",["uk"]="Ukrainian",["pl"]="Polish",["nl"]="Dutch",["th"]="Thai",["bn"]="Bengali",["ur"]="Urdu",["ms"]="Malay",["tl"]="Filipino / Tagalog",["ro"]="Romanian",["cs"]="Czech",["sv"]="Swedish",["el"]="Greek",["hu"]="Hungarian",["he"]="Hebrew",["fi"]="Finnish",["da"]="Danish",["no"]="Norwegian",["my"]="Burmese",["kk"]="Kazakh",["be"]="Belarusian",["sr"]="Serbian",["hr"]="Croatian",["bg"]="Bulgarian",["sk"]="Slovak",["lt"]="Lithuanian",["lv"]="Latvian",["et"]="Estonian",["sl"]="Slovenian",["sw"]="Swahili",["ta"]="Tamil",["te"]="Telugu",["mr"]="Marathi",["pa"]="Punjabi",["uz"]="Uzbek",["az"]="Azerbaijani",["ka"]="Georgian",["hy"]="Armenian",["ca"]="Catalan",["ku"]="Kurdish",["ps"]="Pashto",["am"]="Amharic"};
    readonly TextBox adapter = new ThemeTextBox(){Width=310};
    readonly CheckBox curlOnion = Toggle(), signIn = Toggle(), automatic = Toggle(), isolate = Toggle(), cookies = Toggle(),
        storage = Toggle(), fingerprint = Toggle(), torUpdates = Toggle(), appUpdates = Toggle(), translate = Toggle();
    readonly Button retry = ButtonFor("Tor"), refreshLog = ButtonFor("↻");
    readonly ComboBox logSource = new ThemeComboBox(){DropDownStyle=ComboBoxStyle.DropDownList,Width=315};
    readonly System.Windows.Forms.ProgressBar bootstrap = new(){Width=620,Height=8,Maximum=100,Visible=false};
    readonly TextBox journal = new ThemeTextBox(){Multiline=true,ReadOnly=true,Dock=DockStyle.Fill,ScrollBars=ScrollBars.Vertical,
        BackColor=Card,ForeColor=Muted,BorderStyle=BorderStyle.None};
    bool initialized, closing, ended, active, busy, verifiedClient;
    bool ClientReady => verifiedClient && active && !sealedNetwork && !busy && !closing && !ended;
    Preferences? lastRendered;
    string T(string key) => words.GetValueOrDefault(key,key);
    static Label LabelFor(string text,float size=9.5f) => new ThemeLabel(){Text=text,AutoSize=true,MaximumSize=new Size(775,0),
        Font=new Font("Segoe UI",size,size>11?FontStyle.Bold:FontStyle.Regular),ForeColor=Skin.Text,
        Margin=new Padding(7,6,7,6)};
    static Button ButtonFor(string text,bool primary=false)
    {
        var b=new ActionButton { Text=text,AutoSize=true,Height=34,Padding=new Padding(10,4,10,4),FlatStyle=FlatStyle.Flat,
            BackColor=primary?Skin.Teal:Skin.Control,ForeColor=Skin.Text,
            Cursor=Cursors.Hand,Margin=new Padding(5) };
        b.FlatAppearance.BorderSize=0;
        return b;
    }
    static CheckBox Box()=>new AccentCheck();
    static CheckBox Toggle()=>new AccentCheck();
    static FlowLayoutPanel Panel()=>new(){Dock=DockStyle.Fill,BackColor=Ink,FlowDirection=FlowDirection.TopDown,
        AutoScroll=true,WrapContents=false,Padding=Padding.Empty};
    static FlowLayoutPanel Row(params Control[] items)
    {
        var row=new FlowLayoutPanel{AutoSize=true,AutoSizeMode=AutoSizeMode.GrowAndShrink,WrapContents=true,Margin=new Padding(1)};
        foreach(var item in items)row.Controls.Add(EditFrame.Wrap(item));
        return row;
    }
    public Dashboard(string startMode)
    {
        mode=startMode;
        Text="Privacier   •   Tor + Xray VPN   •   v3.10.0";
        AutoScaleMode=AutoScaleMode.None;
        BackColor=Ink; ForeColor=Skin.Text; Font=new Font("Segoe UI",9.5f);
        StartPosition=FormStartPosition.CenterScreen;
        var area=Screen.PrimaryScreen!.WorkingArea;
        MinimumSize=new Size(Math.Min(D(885),area.Width),Math.Min(D(570),area.Height));
        ClientSize=new Size(Math.Min(D(1370),area.Width-D(24)),Math.Min(D(810),area.Height-D(47)));
        if(area.Width<=D(1410) || area.Height<=D(825))WindowState=FormWindowState.Maximized;
        foreach(Control c in new Control[]{languageSearch,language,mainCountry,onionBrowser,braveScope,adapter,bridgeMode,bridges,moatCountry,moatTransport,nodeMode,
          nodeNickname,nodeContact,lyrebirdPath,orPort,obfs4Port,logSource,policy,onionFolder,customOnionAddress,shareLimit,
          chatInput,chatHistory,selection,shareUrl}) c.Width=D(c.Width);
        bridges.Height=D(90);chatHistory.Height=D(123);
        var logs = new TableLayoutPanel{Dock=DockStyle.Fill,BackColor=Card,Padding=new Padding(D(10)),RowCount=2,ColumnCount=1};
        logs.RowStyles.Add(new RowStyle(SizeType.AutoSize));
        logs.RowStyles.Add(new RowStyle(SizeType.Percent,100));
        logs.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));
        logSource.Items.AddRange(new object[]{"*.log","controller.log","tor.log","tor-verify.log","tor-internal.log","tun2socks.log","network-recovery-error.log","startup.log","components.lock.json"});
        logSource.SelectedIndex=0;
        logs.Controls.Add(Row(logSource,refreshLog),0,0);
        logs.Controls.Add(journal,0,1);
        logSource.SelectedIndexChanged+=(_,_)=>ShowLogs();
        refreshLog.Click+=(_,_)=>ShowLogs();
        retry.Click+=(_,_)=>Send("retry");
        refreshLog.Text="↻";
        journal.Font=new Font("Consolas",9.5f);journal.WordWrap=true;
        network.BorderStyle=BorderStyle.None;
        languageSearch.Font=new Font("Segoe UI",9);
        languageField=new SearchField(languageSearch){Size=new Size(D(360),D(28))};
        SetupFlags();
        SetupRoutes();
        InitBrowsers();
        InitDirectory();
        InitSharing();
        InstallShell(logs);
        panic.Click+=(_,_)=>Send("panic");
        unlock.Click+=(_,_)=>ReleaseNetwork();
        policy.SelectedIndexChanged+=(_,_)=>{
            policyInfo.Text=T(policy.SelectedIndex switch{0=>"guard_auto_info",4=>"guard_scoped_info",_=>"guard_notice_info"});
            policyInfo.ForeColor=policy.SelectedIndex is 0 or 4?Mint:Skin.Amber;
        };
        languageSearch.TextChanged+=(_,_)=>UpdateLanguageChoices(language.SelectedItem is LanguageOption current?current.Code:"en");
        UpdateLanguageChoices("en");
        pickLyrebird.Click+=(_,_)=>{
            using var picker=new OpenFileDialog{Title=T("lyrebird_path"),Filter="Lyrebird executable (lyrebird.exe)|lyrebird.exe|Executable files (*.exe)|*.exe",CheckFileExists=true};
            if(picker.ShowDialog(this)==DialogResult.OK)lyrebirdPath.Text=picker.FileName;
        };
        connect.Click+=(_,_)=>{
            if(RouteChanged || curlOnion.Checked!=(lastRendered?.CurlOnion??false) || udpDirty || policy.SelectedIndex<0||policies[policy.SelectedIndex]!=savedPolicy ||
                nodeMode.SelectedIndex<0 || nodeModes[nodeMode.SelectedIndex]!=(string.IsNullOrEmpty(lastRendered?.NodeMode)?"off":lastRendered.NodeMode) ||
                !string.Equals(CodeOf(country),lastRendered?.Country??"",StringComparison.OrdinalIgnoreCase)){
                MessageBox.Show(T("save_first"),Text);return;
            }
            if(nodeMode.SelectedIndex>0 && nodeModes[nodeMode.SelectedIndex]!="off"){
                var kind=nodeModes[nodeMode.SelectedIndex];
                var warning=kind=="bridge"?T("node_bridge_warning"):T("node_relay_warning");
                if(MessageBox.Show(this,warning,Text,MessageBoxButtons.YesNo,MessageBoxIcon.Warning,MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
            }
            Send("connect");
        };
        disconnect.Click+=(_,_)=>{if(armed)ReleaseNetwork();else Send("disconnect");};
        check.Click+=(_,_)=>{Navigate(8);Send("check");};
        repair.Click+=(_,_)=>Send("repair");
        shortcuts.Click+=(_,_)=>Send("shortcuts");
        chooseOnionFolder.Click+=(_,_)=>SelectOnionFolder();
        publishOnion.Click+=(_,_)=>BeginOnionPublish();
        stopOnion.Click+=(_,_)=>StopOnionPublish();
        copyOnion.Click+=(_,_)=>CopyPrivate(currentOnionAddress);
        openCustomOnion.Click+=(_,_)=>OpenCustomOnion();
        save.Click+=(_,_)=>SavePreferences();
        Render(new Preferences());
        ResizeEnd+=(_,_)=>FitForms();
        workspace.SizeChanged+=(_,_)=>FitForms();
        Shown+=(_,_)=>StartEngine();
        FormClosing+=OnClosing;
        EnableControls(false);SyncShell();
    }
    string savedPolicy="auto";
    void ReleaseNetwork(){
        if(MessageBox.Show(this,T("release_confirm"),Text,MessageBoxButtons.YesNo,MessageBoxIcon.Warning,
            MessageBoxDefaultButton.Button2)==DialogResult.Yes)Send("unlock");
    }
    internal void Render(Preferences s)
    {
        lastRendered=s;
        if(s.Language=="zh")s.Language="zh-CN";
        if(!languages.ContainsKey(s.Language))s.Language="en";
        bool rightToLeft=s.Language is "ar" or "fa" or "ur" or "he" or "ku" or "ps";
        RightToLeft=rightToLeft?System.Windows.Forms.RightToLeft.Yes:System.Windows.Forms.RightToLeft.No;
        workspace.RightToLeft=RightToLeft;
        directoryTiles.RightToLeft=RightToLeft.No;
        languageSearch.RightToLeft=RightToLeft;
        language.RightToLeft=RightToLeft;
        words.Clear();
        foreach(var pair in Program.ReadMap("locales/en.json"))words[pair.Key]=pair.Value;
        string catalogCode=s.Language=="zh-CN"?"zh":s.Language;
        var catalog=Program.ReadMap($"locales/{catalogCode}.json");
        // Cache entries are optional. They can only fill gaps in this exact
        // locale and never replace packaged corrections or introduce keys.
        var cache=Program.StateAt($"translation-{s.Language}.json");
        if(s.Translate && File.Exists(cache)){
            try{
                if(new FileInfo(cache).Length<=2_000_000){
                    var saved=Program.ReadMap(cache);
                    if(saved!=null)foreach(var pair in saved)
                        if(!catalog.ContainsKey(pair.Key) && words.ContainsKey(pair.Key)
                           && !string.IsNullOrWhiteSpace(pair.Value) && pair.Value.Length<=2000
                           && !pair.Value.Contains('\0') && !pair.Value.StartsWith("MYMEMORY WARNING",StringComparison.OrdinalIgnoreCase))
                            words[pair.Key]=pair.Value;
                }
            }catch(Exception ex) when(ex is IOException or JsonException or UnauthorizedAccessException){
                // A damaged optional cache cannot prevent startup.
            }
        }
        foreach(var pair in catalog)words[pair.Key]=pair.Value;
        ShowNetworkReport();
        refreshLog.AccessibleName=T("refresh_log");
        ResetSections();
        LoadRoutes(s);
        pickLyrebird.Text=T("browse");connect.Text=T("connect");disconnect.Text=T("disconnect");check.Text=T("diagnostics");
        repair.Text=T("recover");save.Text=T("save");shortcuts.Text=T("shortcuts");
        languageSearch.Clear();languageSearch.PlaceholderText=T("language_search");UpdateLanguageChoices(s.Language);adapter.Text=s.Adapter;FillCountries(s);LoadUdp(s);
        void Set(CheckBox box,string key,bool value){box.Text=T(key);box.Checked=value;}
        Set(curlOnion,"curl_onion",s.CurlOnion);
        Set(signIn,"auto_start",s.AutoStart);Set(automatic,"auto_connect",s.AutoConnect);Set(isolate,"isolate",s.Isolate);
        Set(cookies,"cookies",s.Cookies);Set(storage,"storage",s.Storage);Set(fingerprint,"fingerprint",s.Fingerprint);
        Set(torUpdates,"check_updates",s.TorUpdates);Set(appUpdates,"app_updates",s.AppUpdates);Set(translate,"translate",s.Translate);
        savedPolicy=policies.Contains(s.KillSwitch)?s.KillSwitch:"auto";
        automaticGuard=savedPolicy is "auto" or "scoped";
        policy.Items.Clear();
        foreach(var key in policies)policy.Items.Add(T("guard_"+key));
        policy.SelectedIndex=Array.IndexOf(policies,savedPolicy);
        panic.Text=T("panic");unlock.Text=T("unlock");
        var standard=ButtonFor(T("standard"));var strict=ButtonFor(T("strict"));
        void Preset(bool value){cookies.Checked=storage.Checked=fingerprint.Checked=value;resetUdp();isolate.Checked=true;}
        standard.Click+=(_,_)=>Preset(false);strict.Click+=(_,_)=>Preset(true);
        bridgeMode.Items.Clear();
        foreach(var key in bridgeModes)bridgeMode.Items.Add(T("bridge_"+key));
        bridgeMode.SelectedIndex=Math.Max(0,Array.IndexOf(bridgeModes,s.BridgeMode));
        bridges.Text=s.Bridges;
        moatTransport.Items.Clear();foreach(var value in moatTransports)moatTransport.Items.Add(value switch{"meek_lite"=>"meek_lite (Meek)","auto"=>T("exit_auto")+" (Moat)","vanilla"=>"Vanilla",_=>value});
        moatTransport.SelectedIndex=Math.Max(0,Array.IndexOf(moatTransports,s.MoatTransport));
        nodeMode.Items.Clear();foreach(var value in nodeModes)nodeMode.Items.Add(value switch{"off"=>T("node_off"),"relay"=>T("node_relay"),_=>T("node_bridge")});
        nodeMode.SelectedIndex=Math.Max(0,Array.IndexOf(nodeModes,s.NodeMode));
        nodeNickname.Text=string.IsNullOrWhiteSpace(s.NodeNickname)?"PrivacierRelay":s.NodeNickname;
        nodeContact.Text=s.NodeContact;lyrebirdPath.Text=s.LyrebirdPath;orPort.Text=(s.ORPort<1?11443:s.ORPort).ToString();
        obfs4Port.Text=(s.Obfs4Port<1?11444:s.Obfs4Port).ToString();
        var importButton=ButtonFor(T("import_python"));
        importButton.Click+=(_,_)=>{
            using var picker=new FolderBrowserDialog{Description=T("import_python"),ShowNewFolderButton=false};
            if(picker.ShowDialog(this)!=DialogResult.OK)return;
            if(MessageBox.Show(this,T("import_warning")+"\n"+picker.SelectedPath,Text,MessageBoxButtons.YesNo,MessageBoxIcon.Warning,MessageBoxDefaultButton.Button2)==DialogResult.Yes)
                Send("import",null,picker.SelectedPath);
        };

        var repository=new LinkLabel{Text="GitHub · AlbertoRosarioRochitts/Privacier",AutoSize=true,LinkColor=Mint,ActiveLinkColor=Mint,VisitedLinkColor=Mint,DisabledLinkColor=Skin.Quiet};
        repository.LinkClicked+=(_,_)=>Process.Start(new ProcessStartInfo("https://github.com/AlbertoRosarioRochitts/Privacier"){UseShellExecute=true});
        BuildSettings(importButton,repository,standard,strict);
        BuildBrowser(s);
        BuildPublisher();
        BuildTorDirectory();
        TranslateSharing();
        foreach(var pair in Program.ReadMap("data/donations.json"))
        {
            var address=pair.Value.Split(':')[1].Split('?')[0];
            var copy=ButtonFor(T("copy")+" · "+T("address"));var uri=ButtonFor(T("copy")+" · URI");
            copy.Click+=(_,_)=>Clipboard.SetText(address);uri.Click+=(_,_)=>Clipboard.SetText(pair.Value);
            AddSection(donate,pair.Key,new ThemeTextBox{ReadOnly=true,Text=address,Width=D(730)},Row(copy,uri));
        }
        AddSection(donate,T("payment_note"),Note(T("pay_info")));
        Skin.Style(this);FitForms();
        Navigate(current);
    }
    void SelectOnionFolder()
    {
        if(!OnionReady){MessageBox.Show(this,T("onion_connect_first"),Text,MessageBoxButtons.OK,MessageBoxIcon.Information);return;}
        using var picker=new FolderBrowserDialog{Description=T("onion_choose_folder"),UseDescriptionForTitle=true,ShowNewFolderButton=false};
        if(picker.ShowDialog(this)!=DialogResult.OK)return;
        if(!File.Exists(Path.Combine(picker.SelectedPath,"index.html"))){
            MessageBox.Show(this,T("onion_index_required"),Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);return;
        }
        onionFolder.Text=picker.SelectedPath;
    }
    void BeginOnionPublish()
    {
        if(!OnionReady){MessageBox.Show(this,T("onion_connect_first"),Text,MessageBoxButtons.OK,MessageBoxIcon.Information);return;}
        if(onionSiteRunning){MessageBox.Show(this,T("onion_already_running"),Text);return;}
        var folder=onionFolder.Text.Trim();
        if(folder.Length==0){SelectOnionFolder();folder=onionFolder.Text.Trim();}
        if(folder.Length==0)return;
        if(!File.Exists(Path.Combine(folder,"index.html"))){
            MessageBox.Show(this,T("onion_index_required"),Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);return;
        }
        if(MessageBox.Show(this,T("onion_publish_warning")+"\n\n"+folder,Text,
            MessageBoxButtons.YesNo,MessageBoxIcon.Warning,MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
        Send("publish_site",siteFolder:folder);
    }
    void StopOnionPublish()
    {
        if(onionSiteRunning)Send("stop_site");
    }
    void OpenCustomOnion()
    {
        var address=customOnionAddress.Text.Trim();
        if(!TryOnion(address,out var link)){
            MessageBox.Show(this,T("onion_invalid_address"),Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);return;
        }
        OpenDirectoryLink(link);
    }
    void UpdateOnionUi()
    {
        onionStatus.Text=onionSiteRunning?T("onion_live")+"\n"+currentOnionAddress:T("onion_idle");
        stopOnion.Enabled=onionSiteRunning;
        copyOnion.Enabled=onionSiteRunning&&!string.IsNullOrWhiteSpace(currentOnionAddress);
        publishOnion.Enabled=OnionReady&&!onionSiteRunning;
        chooseOnionFolder.Enabled=OnionReady&&!onionSiteRunning;
    }
    void BuildPublisher()
    {
        chooseOnionFolder.Text=T("onion_choose_folder_button");
        publishOnion.Text=T("onion_publish");stopOnion.Text=T("onion_stop");copyOnion.Text=T("copy_onion_address");
        AddSection(publisher,T("onion_publish_title"),Note(T("onion_publish_info")),onionFolder,
            Row(chooseOnionFolder,publishOnion,stopOnion,copyOnion),onionStatus);
        openCustomOnion.Text=T("open_onion");
        AddSection(publisher,T("custom_onion_title"),Row(customOnionAddress,openCustomOnion));
        UpdateOnionUi();
    }
    void SavePreferences()
    {
        if(policy.SelectedIndex<0||language.SelectedItem is not LanguageOption selectedLanguage||bridgeMode.SelectedIndex<0||
            moatTransport.SelectedIndex<0||nodeMode.SelectedIndex<0){MessageBox.Show(T("save"),Text);return;}
        if(!int.TryParse(orPort.Text,out var parsedOrPort)||!int.TryParse(obfs4Port.Text,out var parsedObfsPort)){
            MessageBox.Show(T("node_invalid_ports"),Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);return;
        }
        if(!RouteCanSave() || !ConfirmUdp())return;
        Send("save",new Preferences{RouteMode=ChosenRoute,XraySecret=forgetXray.Checked?"forget":XrayInput,XrayExitIP=ExitInput,OnionBrowser=BrowserChoice(),KillSwitch=policies[policy.SelectedIndex],Language=selectedLanguage.Code,
            BridgeMode=bridgeModes[bridgeMode.SelectedIndex],Bridges=bridges.Text,MoatCountry=CodeOf(moatCountry),
            MoatTransport=moatTransports[moatTransport.SelectedIndex],NodeMode=nodeModes[nodeMode.SelectedIndex],NodeNickname=nodeNickname.Text.Trim(),
            NodeContact=nodeContact.Text.Trim(),LyrebirdPath=lyrebirdPath.Text.Trim(),ORPort=parsedOrPort,Obfs4Port=parsedObfsPort,Adapter=adapter.Text.Trim(),Country=CodeOf(country),UDPProfile=udpProfile,UDPRules=udpRules.ToList(),AutoStart=signIn.Checked,
            AutoConnect=automatic.Checked,CurlOnion=curlOnion.Checked,Isolate=isolate.Checked,Cookies=cookies.Checked,Storage=storage.Checked,
            Fingerprint=fingerprint.Checked,TorUpdates=torUpdates.Checked,AppUpdates=appUpdates.Checked,Translate=translate.Checked});
    }
    void UpdateLanguageChoices(string selectedCode)
    {
        if(!IsHandleCreated && language.IsDisposed)return;
        var query=languageSearch.Text.Trim();
        var codes=languagePriority.Where(languages.ContainsKey).Concat(languages.Keys.Except(languagePriority));
        language.BeginUpdate();
        language.Items.Clear();
        foreach(var code in codes){
            var native=languages[code];var english=languageEnglish.GetValueOrDefault(code,code);
            var localized=Flags.LocalName(lastRendered?.Language??"en","lang_"+code,english);
            if(query.Length>0 && !native.Contains(query,StringComparison.CurrentCultureIgnoreCase) &&
                !localized.Contains(query,StringComparison.CurrentCultureIgnoreCase) &&
                !english.Contains(query,StringComparison.CurrentCultureIgnoreCase) && !code.Contains(query,StringComparison.OrdinalIgnoreCase))continue;
            language.Items.Add(new LanguageOption(code,native,localized));
        }
        var found=Enumerable.Range(0,language.Items.Count).Select(i=>language.Items[i]).OfType<LanguageOption>().FirstOrDefault(x=>x.Code==selectedCode);
        if(found!=null)language.SelectedItem=found;else if(language.Items.Count>0)language.SelectedIndex=0;
        language.EndUpdate();
    }
    void ShowLogs()
    {
        if(logSource.SelectedItem is not string selected)return;
        var output=new StringBuilder();
        foreach(string name in logSource.Items)
        {
            if(selected=="*.log" ? !name.EndsWith(".log")||name==selected : name!=selected)continue;
            string file=Program.StateAt(name is "startup.log" or "components.lock.json" ? name : "logs/"+name);
            if(!File.Exists(file))continue;
            if(selected=="*.log")output.AppendLine($"===== {name} =====");
            try
            {
                using var stream=new FileStream(file,FileMode.Open,FileAccess.Read,FileShare.ReadWrite|FileShare.Delete);
                long end=stream.Length;
                stream.Position=Math.Max(0,end-524288);
                var data=new byte[(int)(end-stream.Position)];
                int count=stream.ReadAtLeast(data,data.Length,throwOnEndOfStream:false);
                string tail=Encoding.UTF8.GetString(data,0,count);
                int start=tail.Length;
                for(int n=0;start>0&&n<120000;n++){
                    start--;
                    if(start>0&&char.IsSurrogatePair(tail,start-1))start--;
                }
                output.AppendLine(tail[start..]);
            }
            catch(Exception error) when(error is IOException or UnauthorizedAccessException){output.AppendLine(error.Message);}
        }
        journal.Text=output.ToString().ReplaceLineEndings();
        journal.SelectionStart=journal.Text.Length;journal.ScrollToCaret();
    }
    void EnableControls(bool enabled)
    {
        busy=!enabled;
        unlock.Enabled=enabled;
        panic.Enabled=initialized&&!sealedNetwork&&!closing;
        connect.Enabled=enabled&&!active&&!sealedNetwork;
        disconnect.Enabled=enabled&&active;
        repair.Enabled=enabled&&!active;
        check.Enabled=enabled;
        save.Enabled=enabled&&!active;
        basic.Enabled=advanced.Enabled=node.Enabled=security.Enabled=country.Enabled=save.Enabled;
        browser.Enabled=enabled&&!sealedNetwork;
        UpdateBrowserControls();
        torDirectory.Enabled=publisher.Enabled=sharing.Enabled=enabled&&!sealedNetwork;
        UpdateSharing();
        UpdateOnionUi();
        SyncShell();
    }
    void StartEngine()
    {
        engine.StartInfo=new ProcessStartInfo(Program.FileAt("tsc-engine.exe"), mode){
            WorkingDirectory=AppContext.BaseDirectory,UseShellExecute=false,CreateNoWindow=true,
            RedirectStandardInput=true,RedirectStandardOutput=true,
            StandardInputEncoding=new UTF8Encoding(false),StandardOutputEncoding=Encoding.UTF8};
        engine.OutputDataReceived+=(_,e)=>{
            if(IsDisposed||!IsHandleCreated)return;
            BeginInvoke((Action)(()=>Receive(e.Data)));
        };
        try {engine.Start();engine.BeginOutputReadLine();}
        catch(Exception ex){ended=true;MessageBox.Show(ex.Message);Close();}
    }
    void Send(string action,Preferences? settings=null,string? folder=null,string? siteFolder=null)
    {
        EnableControls(false);
        try {engine.StandardInput.WriteLine(JsonSerializer.Serialize(new{action,settings,folder,site_folder=siteFolder}));engine.StandardInput.Flush();}
        catch(Exception e){detail.Text=e.Message;ended=true;Close();}
    }
    void Receive(string? line)
    {
        try { ReceiveEvent(line); }
        finally { if(!IsDisposed && !closing)SyncShell(); }
    }
    void ReceiveEvent(string? line)
    {
        if(line==null){
            ResetSharing();
            ended=true;
            if(!closing&&initialized&&!automaticGuard&&(savedPolicy=="silent"||savedPolicy=="gui")){
                phase="error";
                status.Text=T("guard_risk");status.ForeColor=Skin.Coral;
                detail.Text=T("engine_stopped");
                EnableControls(false);panic.Enabled=false;
                if(savedPolicy=="silent")new RiskBanner(Text+"\n"+status.Text).Show();
                return;
            }
            if(!closing)MessageBox.Show(T("engine_stopped"),Text);
            Close();return;
        }
        if (string.IsNullOrWhiteSpace(line)) return;
        var ev=JsonSerializer.Deserialize<EngineEvent>(line)!;
        if(ev.State.StartsWith("share_",StringComparison.Ordinal)){ReceiveShare(ev);return;}
        if(ev.State=="browser_approved"){LaunchApproved(ev.Detail);return;}
        if(ev.State is "onion_dns_ok" or "onion_mapping_problem" or "onion_dns_problem"){
            bool changed=dnsCheck!=ev.State;
            dnsCheck=ev.State;
            dnsStats=ev.Detail;
            ShowNetworkReport();
            if(changed && dnsCheck!="onion_dns_ok" && !closing)
                MessageBox.Show(this,T(dnsCheck),Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);
            return;
        }
        if(ev.State is "curl_unavailable" or "curl_cleanup"){
            if(!closing)MessageBox.Show(this,T(ev.State),Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);
            return;
        }
        if(ev.State=="browser_error"){
            var reason=ev.Detail.Split('|',2);
            MessageBox.Show(this,T(reason[0])+(reason.Length>1?"\n\n"+reason[1]:""),Text);return;
        }
        if(ev.State=="rechecking"){
            if(!active||sealedNetwork)return;
            verifiedClient=false;phase=ev.State;
            status.Text=T("rechecking");detail.Text=T("recheck_note")+"  ·  "+ev.Detail;
            UpdateBrowserControls();UpdateSharing();UpdateOnionUi();return;
        }
        if(ev.State=="onion_site"){
            onionSiteRunning=true;currentOnionAddress=ev.Detail;UpdateOnionUi();EnableControls(true);return;
        }
        if(ev.State=="onion_site_stopped"){
            onionSiteRunning=false;currentOnionAddress="";UpdateOnionUi();EnableControls(true);return;
        }
        if(ev.State=="onion_site_error"){
            onionSiteRunning=false;currentOnionAddress="";
            MessageBox.Show(this,ev.Detail,Text,MessageBoxButtons.OK,MessageBoxIcon.Warning);EnableControls(true);return;
        }
        if(ev.State is "panel" or "network" or "diagnostics"){
            networkReport=ev.Detail.ReplaceLineEndings();ShowNetworkReport();
            if(ev.State!="diagnostics")return;
        }
        if(ev.State=="translations_ready"){
            if(lastRendered!=null && lastRendered.Translate && lastRendered.Language==ev.Detail && !closing)
                translate.Text=T("translate")+"   ·   "+T("save")+" ↻";
            return;
        }
        if(ev.State is "restart" or "update_failed")
        {
            if(!closing)MessageBox.Show(T(ev.State)+"\n"+ev.Detail,Text);
            return;
        }
        if(ev.State=="risk_detail"){
            phase=ev.State;
            status.Text=T("guard_risk");status.ForeColor=Skin.Coral;
            detail.Text=ev.Detail.Length>180?ev.Detail[..180]:ev.Detail;
            return;
        }
        if(ev.Settings==null)return;
        if(ev.State!="checking")phase=ev.State;
        if(ev.State is "prepare" or "disconnected" or "locked" or "restoring" or "guard_error" or "restore_incomplete"){
            dnsCheck=dnsStats="";ShowNetworkReport();
        }
        if(ev.State is "disconnected" or "locked" or "guard_error" or "restore_incomplete" or "restoring"){
            ResetSharing();
            onionSiteRunning=false;currentOnionAddress="";UpdateOnionUi();
        }
        if(ev.State=="connected")verifiedClient=ev.Settings.NodeMode is "" or "off";
        else if(ev.State.StartsWith("risk_") || ev.State is "disconnected" or "locked" or "guard_error" or "restore_incomplete" or "restoring" or "prepare" or "relay_error")verifiedClient=false;
        if(ev.State=="checking"){active=true;EnableControls(true);return;}
        if(!initialized||ev.State=="saved"&&ev.Detail==""){Render(ev.Settings);initialized=true;}
        if(ev.State=="arming")armed=true;
        if(ev.State=="disconnected"){armed=sealedNetwork=false;unlock.Visible=false;}
        if((ev.State is "locked" or "guard_error") || (ev.State=="restore_incomplete"&&(armed||sealedNetwork))){
            sealedNetwork=true;
            closing=false;active=false;
            EnableControls(false);busy=false;
            unlock.Visible=unlock.Enabled=true;
            panic.Enabled=ev.State=="guard_error";
            status.Text=T(ev.State);status.ForeColor=Skin.Coral;
            detail.Text=status.Text+"  ·  "+AlertMessage(ev.Detail);
            bootstrap.Visible=false;
            if(ev.State=="guard_error")MessageBox.Show(T("guard_error")+"\n"+detail.Text,Text,MessageBoxButtons.OK,MessageBoxIcon.Error);
            return;
        }
        retry.Visible=!string.IsNullOrEmpty(ev.Paused);
        retry.Text=T("retry_tor")+" "+ev.Paused;
        bootstrap.Visible=ev.State=="starting_tor";
        bootstrap.Value=int.TryParse(ev.Detail.TrimEnd('%'),out int percent)?Math.Clamp(percent,0,100):0;
        status.Text=T(ev.State is "saved" or "diagnostics"?"status_disconnected":ev.State);
        if(ev.State=="connected" && SavedRoute!="tor")status.Text=T("route_active")+" · "+RouteLabel(SavedRoute);
        if(ev.State=="diagnostics")ev=ev with {Detail=T("diagnostics")};
        if(ev.State is "prepare_failed" or "error")ev=ev with {Detail=AlertMessage(ev.Detail)};
        detail.Text=ev.Detail.Length>180?ev.Detail[..180]+"…":ev.Detail;
        if(ev.Detail.Length==0) detail.Text=ev.State switch {
            "prepare"=>T("prepare_detail"), "disconnected"=>T("status_detail"),
            "restoring"=>T("recovery_running_detail"), _=>"" };
        status.ForeColor=ev.State=="connected"?Mint:Color.White;
        if(ev.State.StartsWith("risk_")||ev.State=="route_refresh"){
            active=true;EnableControls(true);
            status.Text=T("guard_risk");status.ForeColor=Skin.Coral;
            if(ev.State=="risk_silent")new RiskBanner(Text+"\n"+status.Text).Show();
            if(ev.State=="risk_urgent"&&!closing){
                if(WindowState==FormWindowState.Minimized)WindowState=FormWindowState.Normal;
                Activate();TopMost=true;
                try{
                    if(MessageBox.Show(this,status.Text+"\n"+detail.Text+"\n\n"+T("panic")+"?",Text,
                        MessageBoxButtons.YesNo,MessageBoxIcon.Error)==DialogResult.Yes)Send("panic");
                }finally{TopMost=false;}
            }
            return;
        }
        if(ev.State is "arming" or "starting_tor" or "prepare" or "creating_tunnel" or "activating_routes" or "verifying" or "restoring"){
            EnableControls(false);return;
        }
        active=ev.State is "connected" or "route_refresh";
        EnableControls(true);
        if(ev.State=="restore_incomplete"){closing=false;EnableControls(false);repair.Enabled=true;busy=false;}
        if(!closing&&ev.State=="fallback")
        {
            if(MessageBox.Show(ev.Detail+"\n"+T("fallback"),"Tor",MessageBoxButtons.YesNo)==DialogResult.Yes)
                Send("previous");
            else status.Text=T("prepare_failed");
        }
        if(ev.State is "error" or "prepare_failed" or "restore_incomplete")MessageBox.Show(ev.Detail,Text);
    }
    void OnClosing(object? sender,FormClosingEventArgs e)
    {
        if(ended)return;
        e.Cancel=true;
        if(closing)return;
        if((armed||sealedNetwork||(busy&&automaticGuard))&&MessageBox.Show(T("guard_close"),Text,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
        if(!armed&&!sealedNetwork&&(active||busy&&!automaticGuard)&&MessageBox.Show(T("exit_confirm"),Text,MessageBoxButtons.YesNo)!=DialogResult.Yes)return;
        closing=true;Send("quit");
    }
}
