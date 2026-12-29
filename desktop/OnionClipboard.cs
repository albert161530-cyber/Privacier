using System.Runtime.InteropServices;

namespace TorSystemController;

internal sealed partial class Dashboard
{
    // One explicit hotkey, opt-in for this run. No clipboard listener, keyboard
    // hook, URL protocol registration, browser extension or local web server.
    const int OnionKeyId=0x513;
    const uint CtrlAltNoRepeat=0x0002|0x0001|0x4000;
    [DllImport("user32.dll",SetLastError=true)]
    static extern bool RegisterHotKey(IntPtr hwnd,int id,uint modifiers,uint key);
    [DllImport("user32.dll",SetLastError=true)]
    static extern bool UnregisterHotKey(IntPtr hwnd,int id);

    readonly CheckBox onionShortcut=Toggle();
    readonly Button onionClipboard=ButtonFor("",true);
    readonly Label shortcutStatus=LabelFor("",9);
    IntPtr shortcutOwner;
    bool showingOnionPrompt;

    void InitOnionShortcut(){
        onionClipboard.Click+=(_,_)=>OpenClipboardOnion();
        onionShortcut.CheckedChanged+=(_,_)=>SyncOnionShortcut();
        HandleCreated+=(_,_)=>SyncOnionShortcut();
        HandleDestroyed+=(_,_)=>ReleaseOnionShortcut();
    }
    void ReleaseOnionShortcut(){
        if(shortcutOwner==IntPtr.Zero)return;
        UnregisterHotKey(shortcutOwner,OnionKeyId);
        shortcutOwner=IntPtr.Zero;
    }
    void SyncOnionShortcut(){
        if(IsDisposed||Disposing)return;
        bool ready=OnionReady&&browser.Enabled;
        onionClipboard.Enabled=ready;
        if(!ready||!onionShortcut.Checked||!IsHandleCreated)ReleaseOnionShortcut();
        else if(shortcutOwner==IntPtr.Zero && RegisterHotKey(Handle,OnionKeyId,CtrlAltNoRepeat,(uint)Keys.O))
            shortcutOwner=Handle;
        bool conflict=ready&&onionShortcut.Checked&&IsHandleCreated&&shortcutOwner==IntPtr.Zero;
        shortcutStatus.Text=T(conflict?"onion_key_busy":"onion_key_note");
        shortcutStatus.ForeColor=conflict?Skin.Amber:Skin.Quiet;
    }
    protected override void WndProc(ref Message m){
        if(m.Msg==0x0312 && m.WParam==(IntPtr)OnionKeyId){ // WM_HOTKEY
            if(shortcutOwner!=IntPtr.Zero && m.HWnd==shortcutOwner && Enabled && Visible &&
                onionShortcut.Checked && OnionReady && browser.Enabled)OpenClipboardOnion();
            return;
        }
        base.WndProc(ref m);
    }

    // Honor an explicit choice even when unavailable. Report a missing browser
    // rather than silently moving a private address to a different application.
    internal static string IsolatedOnionTarget(string choice,bool hasFirefox,bool hasTorBrowser,bool hasBrave=false,bool hasChrome=false,bool hasEdge=false){
        if(choice=="system")return "system";
        if(choice is "Brave" or "BraveReader" or "Firefox" or "TorBrowser" or "Chrome" or "Edge")return choice;
        // Auto needs a full browser that accepts remote onion names. Brave's
        // regular profile can reject navigation before the SOCKS request.
        return hasFirefox?"Firefox":hasTorBrowser?"TorBrowser":hasChrome?"Chrome":hasEdge?"Edge":hasBrave?"BraveReader":"";
    }
    void OpenClipboardOnion(){
        if(showingOnionPrompt||!OnionReady||!browser.Enabled)return;
        showingOnionPrompt=true;
        try{
            string text;
            try{ text=Clipboard.GetText(TextDataFormat.UnicodeText); }
            catch(ExternalException){MessageBox.Show(this,T("onion_clip_busy"),Text);return;}
            if(!TryOnion(text,out var link)){
                MessageBox.Show(this,T("onion_invalid_address"),Text,MessageBoxButtons.OK,MessageBoxIcon.Information);
                return;
            }
            if(BrowserChoice()=="system"){
                OpenDirectoryLink(link);
                return;
            }
            string target=ResolveIsolated(BrowserChoice());
            if(target==""||BrowserTile.Locate(target=="BraveReader"?"Brave":target)==null){
                MessageBox.Show(this,T("browser_missing")+" · "+(target==""?"Firefox / Tor Browser / Chrome / Edge / Brave":BrowserLabel(target)),Text);
                return;
            }
            var uri=new Uri(link);
            if(WindowState==FormWindowState.Minimized)WindowState=FormWindowState.Normal;
            Activate();
            string prompt=T("onion_clip_confirm")+"\n\n"+BrowserLabel(target)+"\n"+uri.GetLeftPart(UriPartial.Authority);
            if(MessageBox.Show(this,prompt,Text,MessageBoxButtons.YesNo,MessageBoxIcon.Question,
                MessageBoxDefaultButton.Button2)==DialogResult.Yes && OnionReady && browser.Enabled)
                OpenIsolatedBrowser(target,link);
        }finally{showingOnionPrompt=false;}
    }
}
