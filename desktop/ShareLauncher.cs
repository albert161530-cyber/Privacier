using System.Diagnostics;
using System.IO.Pipes;
using System.Runtime.InteropServices;
using System.Security.AccessControl;
using System.Security.Principal;
using System.Text;
using System.Text.Json;
using Microsoft.Win32.SafeHandles;

namespace TorSystemController;

// Only this relay and random pipe ID cross Explorer. The worker always runs
// from the package as the interactive user and receives its spec over stdin.
internal static class ShareLauncher
{
    [DllImport("privacier-wfp.dll",ExactSpelling=true,CharSet=CharSet.Unicode)]
    static extern int OpenShareReader(string exe,string folder,string id);
    [DllImport("kernel32.dll",SetLastError=true)]
    static extern bool GetNamedPipeClientProcessId(SafePipeHandle pipe,out uint pid);
    [DllImport("kernel32.dll",SetLastError=true)]
    static extern bool GetNamedPipeServerProcessId(SafePipeHandle pipe,out uint pid);
    [DllImport("kernel32.dll",CharSet=CharSet.Unicode,SetLastError=true)]
    static extern bool QueryFullProcessImageName(SafeProcessHandle process,int flags,StringBuilder name,ref int size);
    [DllImport("kernel32.dll",SetLastError=true)]
    static extern SafeProcessHandle OpenProcess(uint access,bool inherit,uint pid);

    static void CheckPeer(uint pid){
        using var self=Process.GetCurrentProcess();
        using var peer=Process.GetProcessById(checked((int)pid));
        using var handle=OpenProcess(0x1000,false,pid);
        var path=new StringBuilder(32768);
        int size=path.Capacity;
        if(handle.IsInvalid || peer.SessionId!=self.SessionId ||
            !QueryFullProcessImageName(handle,0,path,ref size) ||
            !string.Equals(path.ToString(),Environment.ProcessPath,StringComparison.OrdinalIgnoreCase))
            throw new UnauthorizedAccessException("Unexpected OnionShare relay");
    }

    static async Task Host(){
        string id=Guid.NewGuid().ToString("N");
        var acl=new PipeSecurity();
        using var user=WindowsIdentity.GetCurrent();
        acl.AddAccessRule(new PipeAccessRule(user.User!,PipeAccessRights.FullControl,AccessControlType.Allow));
        acl.AddAccessRule(new PipeAccessRule(new SecurityIdentifier(WellKnownSidType.NetworkSid,null),
            PipeAccessRights.FullControl,AccessControlType.Deny));
        using var pipe=NamedPipeServerStreamAcl.Create("Privacier-Share-"+id,PipeDirection.InOut,1,
            PipeTransmissionMode.Byte,PipeOptions.Asynchronous,65536,65536,acl);
        Application.OleRequired();
        Marshal.ThrowExceptionForHR(OpenShareReader(Environment.ProcessPath!,AppContext.BaseDirectory,id));
        using var timeout=new CancellationTokenSource(TimeSpan.FromSeconds(20));
        await pipe.WaitForConnectionAsync(timeout.Token).ConfigureAwait(false);
        if(!GetNamedPipeClientProcessId(pipe.SafePipeHandle,out uint pid))throw new IOException("Missing client");
        CheckPeer(pid);
        // Console handles can block synchronously. Pump each direction independently.
        var input=Task.Run(()=>Console.OpenStandardInput().CopyToAsync(pipe));
        var output=Task.Run(()=>pipe.CopyToAsync(Console.OpenStandardOutput()));
        await (await Task.WhenAny(input,output).ConfigureAwait(false)).ConfigureAwait(false);
    }

    static async Task Client(string id){
        if(id.Length!=32 || !Guid.TryParseExact(id,"N",out _))throw new ArgumentException("Invalid relay");
        using var pipe=new NamedPipeClientStream(".","Privacier-Share-"+id,PipeDirection.InOut,
            PipeOptions.Asynchronous,TokenImpersonationLevel.Identification);
        await pipe.ConnectAsync(12000).ConfigureAwait(false);
        if(!GetNamedPipeServerProcessId(pipe.SafePipeHandle,out uint pid))throw new IOException("Missing host");
        CheckPeer(pid);
        using var user=WindowsIdentity.GetCurrent();
        if(new WindowsPrincipal(user).IsInRole(WindowsBuiltInRole.Administrator)){
            await pipe.WriteAsync(Encoding.UTF8.GetBytes("{\"kind\":\"error\",\"text\":\"privilege\",\"code\":740}\n")).ConfigureAwait(false);
            return;
        }
        var dir=Program.FileAt("onionshare");
        var start=new ProcessStartInfo(Path.Combine(dir,"python.exe")){
            WorkingDirectory=dir,UseShellExecute=false,RedirectStandardInput=true,
            RedirectStandardOutput=true,CreateNoWindow=true
        };
        foreach(string a in new[]{"-I","-B","-u",Path.Combine(dir,"worker.py")})start.ArgumentList.Add(a);
        using var child=Process.Start(start)??throw new IOException("OnionShare unavailable");
        try{
            var incoming=Task.Run(()=>pipe.CopyToAsync(child.StandardInput.BaseStream));
            var outgoing=Task.Run(()=>child.StandardOutput.BaseStream.CopyToAsync(pipe));
            await (await Task.WhenAny(incoming,outgoing).ConfigureAwait(false)).ConfigureAwait(false);
        }finally{
            try{child.StandardInput.Close();}catch(IOException){}
            if(!child.WaitForExit(2000))child.Kill(true);
        }
    }

    internal static int Run(string[] args){
        try{
            if(args.Length==1 && args[0]=="--share-host")Host().GetAwaiter().GetResult();
            else if(args.Length==2 && args[0]=="--share-client")Client(args[1]).GetAwaiter().GetResult();
            else return 2;
            return 0;
        }catch(Exception e){
            if(args[0]=="--share-host"){
                try{Console.Out.WriteLine(JsonSerializer.Serialize(new{kind="error",text="privilege",code=e.HResult}));Console.Out.Flush();}catch(IOException){}
            }
            return 1;
        }
    }
}
