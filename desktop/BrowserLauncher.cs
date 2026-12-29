using Microsoft.Win32.SafeHandles;
using System.Diagnostics;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Text;
using System.Text.Json;

namespace TorSystemController;

internal static class BrowserLauncher
{
    [DllImport("privacier-wfp.dll", ExactSpelling=true, CharSet=CharSet.Unicode)]
    [DefaultDllImportSearchPaths(DllImportSearchPath.AssemblyDirectory | DllImportSearchPath.System32)]
    static extern int OpenBrowserReader(string engine,string folder,string id);

    [DllImport("kernel32.dll",SetLastError=true)]
    static extern bool GetNamedPipeClientProcessId(SafePipeHandle pipe,out uint pid);

    internal static void CheckBuild(){
        var module=NativeLibrary.Load(Program.FileAt("privacier-wfp.dll"));
        try {
            _=NativeLibrary.GetExport(module,nameof(OpenBrowserReader));
            _=NativeLibrary.GetExport(module,"RecentUDP");
            _=NativeLibrary.GetExport(module,"OpenShareReader");
        }
        finally { NativeLibrary.Free(module); }
        // Avoid depending on either a WinForms message loop or an interactive
        // Explorer session on build runners. Test both ends of the actual pipe.
        Task.Run(()=>SendAsync("Privacier-IPC-1",()=>true,true)).GetAwaiter().GetResult();
    }

    // Use a one-shot, read-only channel. Windows checks the desktop client's
    // session and image before Privacier passes an address to the reader.
    internal static async Task SendAsync(string request,Func<bool> ready,bool probe=false){
        byte[] payload=Encoding.UTF8.GetBytes(request);
        if(payload.Length is 0 or >32768)throw new InvalidDataException("Browser request size");
        string id=Guid.NewGuid().ToString("N");
        var acl=new PipeSecurity();
        using var owner=WindowsIdentity.GetCurrent();
        acl.AddAccessRule(new PipeAccessRule(owner.User!,PipeAccessRights.FullControl,AccessControlType.Allow));
        acl.AddAccessRule(new PipeAccessRule(new SecurityIdentifier(WellKnownSidType.InteractiveSid,null),
            PipeAccessRights.Read | PipeAccessRights.Synchronize,AccessControlType.Allow));
        acl.AddAccessRule(new PipeAccessRule(new SecurityIdentifier(WellKnownSidType.NetworkSid,null),
            PipeAccessRights.FullControl,AccessControlType.Deny));
        using var pipe=NamedPipeServerStreamAcl.Create("Privacier-Browser-"+id,PipeDirection.Out,1,
            PipeTransmissionMode.Byte,PipeOptions.Asynchronous,0,65536,acl);
        string exe=Program.FileAt("tsc-engine.exe");
        using var testChild=probe?Process.Start(new ProcessStartInfo(exe,"--pipe-probe "+id){
            UseShellExecute=false,CreateNoWindow=true,WorkingDirectory=AppContext.BaseDirectory
        }):null;
        if(!probe)Marshal.ThrowExceptionForHR(OpenBrowserReader(exe,AppContext.BaseDirectory,id));
        else if(testChild==null)throw new IOException("Browser pipe probe failed to start");
        using var timeout=new CancellationTokenSource(TimeSpan.FromSeconds(15));
        await pipe.WaitForConnectionAsync(timeout.Token);
        if(!GetNamedPipeClientProcessId(pipe.SafePipeHandle,out uint pid))
            throw new System.ComponentModel.Win32Exception(Marshal.GetLastWin32Error());
        using var child=Process.GetProcessById(checked((int)pid));
        using var self=Process.GetCurrentProcess();
        bool expected=testChild!=null ? child.Id==testChild.Id :
            string.Equals(child.MainModule?.FileName,exe,StringComparison.OrdinalIgnoreCase);
        if(child.SessionId!=self.SessionId || !expected)
            throw new UnauthorizedAccessException("Unexpected browser reader");
        if(!ready())return;
        await pipe.WriteAsync(payload.AsMemory(),timeout.Token);
        if(testChild==null){
            // Keep the writer alive until the reader has consumed the address.
            // Avoid a second launch if the child closes immediately after reading.
            try { await Task.Run(pipe.WaitForPipeDrain).WaitAsync(timeout.Token); }
            catch(IOException){ }
            catch(OperationCanceledException){ }
        }else{
            await testChild.WaitForExitAsync(timeout.Token);
            if(testChild.ExitCode!=0)throw new IOException("Browser pipe probe failed");
        }
    }
}

internal sealed partial class Dashboard
{
    async void LaunchApproved(string request){
        if(!ClientReady)return;
        try { await BrowserLauncher.SendAsync(request,()=>!IsDisposed && ClientReady); }
        catch(Exception ex){
            if(IsDisposed || !ClientReady)return;
            // The original linked-token path is still available on desktops
            // without Explorer. The engine repeats the session and URL checks.
            try {
                using var data=JsonDocument.Parse(request);
                var body=data.RootElement;
                engine.StandardInput.WriteLine(JsonSerializer.Serialize(new{
                    action="open_browser",browser=body.GetProperty("Name").GetString(),
                    message=body.GetProperty("Address").GetString(),linked=true,
                    shellError=ex.HResult
                }));
                engine.StandardInput.Flush();
            }catch(Exception error){ MessageBox.Show(this,error.Message,Text); }
        }
    }
}
