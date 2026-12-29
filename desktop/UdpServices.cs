using System.Diagnostics;

namespace TorSystemController;

internal sealed record UdpService(string Group,string Name,string AppName,string Host,string[] Media)
{
    internal const int Port=443;
    internal static readonly UdpService[] Catalog={
        new("stream","Netflix","Netflix","www.netflix.com",new[]{"nflxvideo.net"}),
        new("stream","Paramount+","ParamountPlus","www.paramountplus.com",new[]{"cbsivideo.com"}),
        new("stream","Disney+","DisneyPlus","www.disneyplus.com",new[]{"dssott.com","dssedge.com","disney-plus.net"}),
        new("music","Spotify","Spotify","open.spotify.com",new[]{"scdn.co","spotifycdn.com"}),
        new("music","Apple Music","AppleMusic","music.apple.com",new[]{"music.apple.com","audio-ssl.itunes.apple.com"}),
        new("music","YouTube Music","YouTubeMusic","music.youtube.com",new[]{"googlevideo.com"})
    };

    internal bool Matches(string host)=>host==Host || Media.Any(domain=>
        host.Equals(domain,StringComparison.OrdinalIgnoreCase) || host.EndsWith("."+domain,StringComparison.OrdinalIgnoreCase));

    internal IEnumerable<UdpRule> Rules(string path,IEnumerable<string> cached){
        if(string.IsNullOrWhiteSpace(path) || !Path.IsPathFullyQualified(path) || path.StartsWith(@"\\") ||
           !path.EndsWith(".exe",StringComparison.OrdinalIgnoreCase))yield break;
        yield return new(Group,path,Host,Port);
        var used=new HashSet<string>(StringComparer.OrdinalIgnoreCase){Host};
        foreach(string raw in cached){
            string host=raw.Trim().TrimEnd('.').ToLowerInvariant();
            if(!Matches(host) || UdpSources.Parse(host,Port)?.Host!=host || !used.Add(host))continue;
            yield return new(Group,path,host,Port);
            if(used.Count>=4)yield break;
        }
    }
    // Ask only for matching IPv4 cache entries after a service click. No DNS
    // query, traffic log or history file is created. Confirm exact names first.
    internal async Task<string[]> CachedMedia(){
        try{
            var info=new ProcessStartInfo(Path.Combine(Environment.SystemDirectory,@"WindowsPowerShell\v1.0\powershell.exe")){
                UseShellExecute=false,CreateNoWindow=true,RedirectStandardOutput=true,RedirectStandardError=true
            };
            info.Environment["PRIVACIER_DOMAINS"]=string.Join(",",Media);
            foreach(string arg in new[]{"-NoProfile","-NonInteractive","-Command",
                "$d=$env:PRIVACIER_DOMAINS.Split(','); Get-DnsClientCache -ErrorAction Stop | Where-Object Type -eq 1 | ForEach-Object { $h=([string]$_.Entry).TrimEnd('.').ToLowerInvariant(); foreach($s in $d){if($h -eq $s -or $h.EndsWith('.'+$s)){ $h; break }} } | Select-Object -Unique -First 12"})
                info.ArgumentList.Add(arg);
            using var p=Process.Start(info);
            if(p==null)return Array.Empty<string>();
            var lines=p.StandardOutput.ReadToEndAsync();
            var errors=p.StandardError.ReadToEndAsync();
            using var stop=new CancellationTokenSource(TimeSpan.FromSeconds(5));
            try{await p.WaitForExitAsync(stop.Token);}
            catch(OperationCanceledException){if(!p.HasExited)p.Kill(true);return Array.Empty<string>();}
            await errors;
            if(p.ExitCode==0)return (await lines).Split(new[]{'\r','\n'},StringSplitOptions.RemoveEmptyEntries);
        }catch(Exception){ /* The preconfigured hostname still works without a cache. */ }
        return Array.Empty<string>();
    }
    internal IEnumerable<AppChoice> Applications(){
        var known=new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        foreach(var app in UdpSources.Running()){
            if(string.Equals(Path.GetFileNameWithoutExtension(app.Path),AppName,StringComparison.OrdinalIgnoreCase) && known.Add(app.Path))
                yield return app;
        }
        foreach(string browser in new[]{"Brave","Firefox","Chrome","Edge"}){
            string? path=BrowserTile.Locate(browser);
            if(path!=null && known.Add(path))yield return new(path,browser+"  ·  "+path);
        }
    }
}
