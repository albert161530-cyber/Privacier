namespace TorSystemController;

// These are shortcuts to exact executable paths, never firewall permissions.
// A program may be installed on a custom drive, so keep the picker available.
internal sealed record UdpProgram(string Group,string Title,string Exe,string Relative="",string Service="")
{
    internal static readonly UdpProgram[] Catalog={
        new("game","Steam","steam.exe",@"Steam\steam.exe"),
        new("game","Counter-Strike 2","cs2.exe",@"Steam\steamapps\common\Counter-Strike Global Offensive\game\bin\win64\cs2.exe"),
        new("game","Dota 2","dota2.exe",@"Steam\steamapps\common\dota 2 beta\game\bin\win64\dota2.exe"),
        new("game","Fortnite","FortniteClient-Win64-Shipping.exe",@"Epic Games\Fortnite\FortniteGame\Binaries\Win64\FortniteClient-Win64-Shipping.exe"),
        new("game","Rocket League","RocketLeague.exe",@"Epic Games\rocketleague\Binaries\Win64\RocketLeague.exe"),
        new("game","VALORANT","VALORANT-Win64-Shipping.exe",@"Riot Games\VALORANT\live\ShooterGame\Binaries\Win64\VALORANT-Win64-Shipping.exe"),
        new("game","League of Legends","League of Legends.exe",@"Riot Games\League of Legends\Game\League of Legends.exe"),
        new("game","Roblox","RobloxPlayerBeta.exe"),
        new("game","Minecraft Bedrock","Minecraft.Windows.exe"),
        new("game","Epic Games","EpicGamesLauncher.exe",@"Epic Games\Launcher\Portal\Binaries\Win64\EpicGamesLauncher.exe"),
        new("music","Spotify","Spotify.exe",@"Spotify\Spotify.exe","Spotify"),
        new("music","Apple Music","AppleMusic.exe","","Apple Music"),
        new("music","YouTube Music","YouTubeMusic.exe","","YouTube Music"),
        new("music","TIDAL","TIDAL.exe",@"TIDAL\TIDAL.exe"),
        new("music","Deezer","Deezer.exe"),
        new("music","MusicBee","MusicBee.exe",@"MusicBee\MusicBee.exe"),
        new("music","foobar2000","foobar2000.exe",@"foobar2000\foobar2000.exe"),
        new("stream","Netflix","Netflix.exe","","Netflix"),
        new("stream","Disney+","DisneyPlus.exe","","Disney+"),
        new("stream","Paramount+","ParamountPlus.exe","","Paramount+"),
        new("stream","VLC","vlc.exe",@"VideoLAN\VLC\vlc.exe"),
        new("stream","mpv","mpv.exe",@"mpv\mpv.exe"),
        new("stream","OBS Studio","obs64.exe",@"obs-studio\bin\64bit\obs64.exe"),
        new("stream","Brave","brave.exe",@"BraveSoftware\Brave-Browser\Application\brave.exe"),
        new("stream","Chrome","chrome.exe",@"Google\Chrome\Application\chrome.exe"),
        new("stream","Edge","msedge.exe",@"Microsoft\Edge\Application\msedge.exe"),
        new("stream","Firefox","firefox.exe",@"Mozilla Firefox\firefox.exe")
    };

    internal static UdpProgram[] For(string group)=>Catalog.Where(p=>p.Group==group).ToArray();

    internal bool Matches(string path)=>Path.IsPathFullyQualified(path) &&
        !path.StartsWith(@"\\",StringComparison.Ordinal) &&
        string.Equals(Path.GetFileName(path),Exe,StringComparison.OrdinalIgnoreCase);

    internal static bool SuggestedPort(string group,int port,int suggestion)=>
        port is >0 and <=65535 and not (53 or 853) && (group=="game" || port==suggestion);

    internal IEnumerable<string> Locations(){
        if(Relative=="")yield break;
        foreach(var dir in new[]{Environment.SpecialFolder.ProgramFiles,Environment.SpecialFolder.ProgramFilesX86,
            Environment.SpecialFolder.LocalApplicationData,Environment.SpecialFolder.ApplicationData}){
            string root=Environment.GetFolderPath(dir);
            if(Path.IsPathFullyQualified(root) && !root.StartsWith(@"\\"))
                yield return Path.Combine(root,Relative);
        }
        if(Relative.StartsWith(@"Riot Games\"))
            yield return Path.Combine(Path.GetPathRoot(Environment.SystemDirectory)!,Relative);
    }

    internal static List<AppChoice> Installed(string group,IEnumerable<UdpRule> rules){
        var programs=For(group);
        if(programs.Length==0)return new();
        var names=programs.Select(p=>Path.GetFileNameWithoutExtension(p.Exe)).ToHashSet(StringComparer.OrdinalIgnoreCase);
        var running=UdpSources.Running(names).Select(a=>a.Path).ToArray();
        var known=rules.Where(r=>r.Profile==group && !string.IsNullOrEmpty(r.App)).Select(r=>r.App).ToArray();
        var paths=new HashSet<string>(StringComparer.OrdinalIgnoreCase);
        var result=new List<AppChoice>();
        foreach(var program in programs){
            foreach(var file in known.Concat(running).Concat(program.Locations())){
                if(!program.Matches(file) || !paths.Add(file) || !File.Exists(file))continue;
                result.Add(new(file,program.Exe+"  ·  "+file));
            }
        }
        return result;
    }
}
