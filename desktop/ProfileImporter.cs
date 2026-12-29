using System.Net.Http;
using System.Net;
using System.Net.Sockets;
using System.Text;
using System.Text.Json;

namespace TorSystemController;

// Import data only. The engine independently validates the selected profile.
// Neither full profiles nor the provider's routing rules are executed or saved.
internal static partial class ProfileImporter
{
    internal const int MaxBytes=4*1024*1024;
    internal const int MaxEntries=20000;
    static readonly UTF8Encoding Utf8=new(false,true);
    internal sealed record Entry(int Index,string Link,string Label){
        public override string ToString()=>Label;
        internal bool Matches(string query)=>query.StartsWith('#') && int.TryParse(query.AsSpan(1),out var index)
            ?Index==index:Label.Contains(query,StringComparison.OrdinalIgnoreCase);
    }
    internal sealed record Catalog(int Count,List<Entry> Entries);

    static bool Only(JsonElement item,params string[] fields){
        if(item.ValueKind!=JsonValueKind.Object)return false;
        var seen=new HashSet<string>(StringComparer.Ordinal);
        foreach(var pair in item.EnumerateObject()){
            if(!fields.Contains(pair.Name) || !seen.Add(pair.Name))return false;
        }
        return true;
    }
    static string Field(JsonElement item,string name){
        if(!item.TryGetProperty(name,out var value))return "";
        if(value.ValueKind!=JsonValueKind.String)throw new FormatException();
        return value.GetString()!;
    }
    static bool Flag(JsonElement item,string name){
        if(!item.TryGetProperty(name,out var value))return false;
        return value.ValueKind switch{
            JsonValueKind.True=>true,JsonValueKind.False=>false,_=>throw new FormatException()
        };
    }
    static bool PublicV4(string ip)=>IPAddress.TryParse(ip,out var addr) &&
        addr.AddressFamily==AddressFamily.InterNetwork && addr.ToString()==ip && UdpSources.Parse(ip,443)!=null;
    static bool ServerName(string host)=>host.Length is >0 and <=253 &&
        host.All(c=>char.IsAsciiLetterOrDigit(c) || c is '.' or '-') &&
        !IPAddress.TryParse(host,out _) && UdpSources.Parse(host,443)?.Host==host;
    static bool ValidKey(string key){
        if(key.Length!=43 || !key.All(c=>char.IsAsciiLetterOrDigit(c) || c is '-' or '_'))return false;
        string encoded=key.Replace('-','+').Replace('_','/')+"=";
        var bytes=Convert.FromBase64String(encoded);
        return bytes.Length==32 && bytes.Any(b=>b!=0) && Convert.ToBase64String(bytes)==encoded;
    }
    static Entry? Make(int index,string id,string ip,int port,Dictionary<string,string> options){
        string Get(string key)=>options.GetValueOrDefault(key,"");
        if(options.Keys.Any(k=>k is not ("security" or "type" or "encryption" or "flow" or "headerType" or
            "sni" or "fp" or "pbk" or "sid" or "alpn")))return null;
        string security=Get("security"),fp=Get("fp"),sid=Get("sid"),sni=Get("sni").ToLowerInvariant();
        if(id.Length!=36 || !Guid.TryParseExact(id,"D",out var uuid) || !PublicV4(ip) || port is <1 or >65535 ||
            !ServerName(sni) || security is not ("tls" or "reality") || Get("type") is not ("" or "tcp" or "raw") ||
            Get("encryption") is not ("" or "none") || Get("headerType") is not ("" or "none") ||
            Get("flow") is not ("" or "xtls-rprx-vision") ||
            (options.ContainsKey("fp") && fp is not ("chrome" or "firefox" or "safari" or "random")))return null;
        if(security=="reality"){
            if(!ValidKey(Get("pbk")) || sid.Length>16 || sid.Length%2!=0 || !sid.All(Uri.IsHexDigit) ||
                options.ContainsKey("alpn"))return null;
            if(fp=="")options["fp"]=fp="chrome";
        }else if(options.ContainsKey("pbk") || options.ContainsKey("sid"))return null;
        if(options.TryGetValue("alpn",out var alpn)){
            var protocols=alpn.Split(',');
            if(protocols.Length>2 || protocols.Any(p=>p is not ("h2" or "http/1.1")))return null;
        }
        options["sni"]=sni;
        options["type"]="tcp";
        options["encryption"]="none";
        string query=string.Join("&",options.Select(kv=>kv.Key+"="+Uri.EscapeDataString(kv.Value)));
        string link=$"vless://{uuid:D}@{ip}:{port}?{query}";
        if(link.Length>4096)return null;
        string label=$"VLESS {security.ToUpperInvariant()}   ·   {ip}:{port}";
        if(fp!="")label+="   ·   "+fp;
        if(Get("flow")!="")label+="   ·   Vision";
        return new Entry(index,link,label);
    }
    static Entry? FromJson(int index,JsonElement item){
        if(Field(item,"type") is "shadowsocks" or "vmess")return EncryptedOutbound(index,item);
        if(!Only(item,"type","tag","server","server_port","uuid","flow","network","packet_encoding","tls","transport") ||
            Field(item,"type")!="vless" || Field(item,"network") is not ("" or "tcp") ||
            Field(item,"packet_encoding") is not ("" or "xudp" or "packetaddr") ||
            !item.TryGetProperty("server_port",out var port) || port.ValueKind!=JsonValueKind.Number ||
            !port.TryGetInt32(out int number))return null;
        if(item.TryGetProperty("transport",out var transport) &&
            (!Only(transport,"type") || Field(transport,"type") is not ("tcp" or "raw")))return null;
        if(!item.TryGetProperty("tls",out var tls) ||
            !Only(tls,"enabled","server_name","utls","reality","insecure","disable_sni","alpn") ||
            !Flag(tls,"enabled") || Flag(tls,"insecure") || Flag(tls,"disable_sni"))return null;
        var options=new Dictionary<string,string>{{"security","tls"},{"sni",Field(tls,"server_name")}};
        if(Field(item,"flow")!="")options["flow"]=Field(item,"flow");
        if(tls.TryGetProperty("utls",out var utls)){
            if(!Only(utls,"enabled","fingerprint"))return null;
            if(Flag(utls,"enabled"))options["fp"]=Field(utls,"fingerprint");
        }
        if(tls.TryGetProperty("alpn",out var alpn)){
            if(alpn.ValueKind!=JsonValueKind.Array || alpn.GetArrayLength() is <1 or >2)return null;
            options["alpn"]=string.Join(",",alpn.EnumerateArray().Select(p=>p.GetString()));
        }
        if(tls.TryGetProperty("reality",out var reality)){
            if(!Only(reality,"enabled","public_key","short_id") || !Flag(reality,"enabled"))return null;
            options["security"]="reality";
            options["pbk"]=Field(reality,"public_key");
            options["sid"]=Field(reality,"short_id");
        }
        return Make(index,Field(item,"uuid"),Field(item,"server"),number,options);
    }
    static Entry? FromLink(int index,string text){
        if(text.Length>4096 || text.Any(c=>char.IsControl(c) || c=='\\'))return null;
        if(text.StartsWith("ss://",StringComparison.OrdinalIgnoreCase))return ShadowsocksLink(index,text);
        if(text.StartsWith("vmess://",StringComparison.OrdinalIgnoreCase))return VMessLink(index,text);
        if(!Uri.TryCreate(text,UriKind.Absolute,out var uri) || uri.Scheme!="vless" ||
            uri.AbsolutePath is not ("" or "/") || uri.Query.Length<2)return null;
        var options=new Dictionary<string,string>(StringComparer.Ordinal);
        foreach(var pair in uri.Query[1..].Split('&')){
            int split=pair.IndexOf('=');
            if(split<1 || !options.TryAdd(pair[..split],Uri.UnescapeDataString(pair[(split+1)..])))return null;
        }
        return Make(index,uri.UserInfo,uri.Host,uri.Port,options);
    }
    internal static Catalog Parse(string source){
        if(source.Length>MaxBytes || Utf8.GetByteCount(source)>MaxBytes)throw new InvalidDataException();
        string text=source.Trim().TrimStart('\uFEFF').Trim();
        if(text.StartsWith("\"{") && text.EndsWith("}\""))text=text[1..^1];
        if(text.Length==0)throw new InvalidDataException();
        if(text[0]!='{' && text[0]!='[' && !text.Contains("://")){
            string encoded=text.Replace('-','+').Replace('_','/').Replace("\r","").Replace("\n","");
            text=Utf8.GetString(Convert.FromBase64String(encoded.PadRight((encoded.Length+3)/4*4,'='))).Trim().TrimStart('\uFEFF').Trim();
        }
        var entries=new List<Entry>();
        int count=0;
        void ReadOne(Func<int,Entry?> read){
            if(count>=MaxEntries)throw new InvalidDataException();
            int index=count++;
            try{
                var value=read(index);
                if(value!=null)entries.Add(value);
            }catch(Exception ex) when(ex is FormatException or InvalidOperationException or ArgumentException or JsonException){
                // Malformed individual outbounds cannot hide the remaining profiles.
            }
        }
        if(text.StartsWith('{') || text.StartsWith('[')){
            using var doc=JsonDocument.Parse(text,new JsonDocumentOptions{MaxDepth=32});
            var data=doc.RootElement;
            if(data.ValueKind==JsonValueKind.Object && data.TryGetProperty("outbounds",out var array)){
                if(data.EnumerateObject().Count(p=>p.Name=="outbounds")!=1 || array.ValueKind!=JsonValueKind.Array)
                    throw new InvalidDataException();
                data=array;
            }
            if(data.ValueKind==JsonValueKind.Array){
                foreach(var item in data.EnumerateArray())ReadOne(i=>FromJson(i,item));
            }else ReadOne(i=>FromJson(i,data));
        }else{
            using var reader=new StringReader(text);
            while(reader.ReadLine() is string line){
                var link=line.Trim();
                if(link.Length>0 && !link.StartsWith('#'))ReadOne(i=>FromLink(i,link));
            }
        }
        return new Catalog(count,entries);
    }

    // An explicit user action is the only way to request a remote subscription.
    // No redirects, nested URL loading, system credentials, cookies or custom TLS callback.
    internal static Uri? Subscription(string input){
        if(input.Length>8192 || input.Any(char.IsControl) || input.Contains('\\'))return null;
        const string prefix="hiddify://import/";
        if(input.StartsWith(prefix,StringComparison.OrdinalIgnoreCase)){
            input=input[prefix.Length..];
            if(!input.StartsWith("https://",StringComparison.OrdinalIgnoreCase))input=Uri.UnescapeDataString(input);
        }
        if(!Uri.TryCreate(input,UriKind.Absolute,out var url) || url.Scheme!=Uri.UriSchemeHttps ||
            url.UserInfo!="" || url.Port<1 || url.IsLoopback || url.HostNameType is not (UriHostNameType.Dns or UriHostNameType.IPv4) ||
            !(ServerName(url.IdnHost) || PublicV4(url.IdnHost)))return null;
        return new UriBuilder(url){Fragment=""}.Uri;
    }
    internal static async Task<string> ReadLimited(Stream input,CancellationToken token){
        using var buffer=new MemoryStream();
        byte[] block=new byte[32768];
        while(true){
            int n=await input.ReadAsync(block.AsMemory(),token).ConfigureAwait(false);
            if(n==0)break;
            if(buffer.Length+n>MaxBytes)throw new InvalidDataException();
            buffer.Write(block,0,n);
        }
        return Utf8.GetString(buffer.GetBuffer(),0,(int)buffer.Length);
    }
    static async ValueTask<Stream> ConnectPublic(SocketsHttpConnectionContext context,CancellationToken token){
        var target=context.DnsEndPoint;
        var addresses=await Dns.GetHostAddressesAsync(target.Host,token).ConfigureAwait(false);
        foreach(var address in addresses){
            if(!PublicV4(address.ToString()) || address.ToString()=="168.63.129.16")continue;
            var socket=new Socket(AddressFamily.InterNetwork,SocketType.Stream,ProtocolType.Tcp);
            try{
                await socket.ConnectAsync(new IPEndPoint(address,target.Port),token).ConfigureAwait(false);
                return new NetworkStream(socket,ownsSocket:true);
            }catch(SocketException){socket.Dispose();}
            catch{socket.Dispose();throw;}
        }
        throw new IOException();
    }
    internal static async Task<string> Download(Uri url,CancellationToken token){
        using var handler=new SocketsHttpHandler{
            AllowAutoRedirect=false,UseCookies=false,UseProxy=false,ConnectCallback=ConnectPublic,
            AutomaticDecompression=DecompressionMethods.GZip|DecompressionMethods.Deflate,
            MaxResponseHeadersLength=32
        };
        using var client=new HttpClient(handler);
        using var request=new HttpRequestMessage(HttpMethod.Get,url);
        request.Headers.UserAgent.ParseAdd("Privacier/3.10.0");
        request.Headers.Accept.ParseAdd("application/json, text/plain");
        using var response=await client.SendAsync(request,HttpCompletionOption.ResponseHeadersRead,token).ConfigureAwait(false);
        if(response.StatusCode!=HttpStatusCode.OK || response.Content.Headers.ContentLength>MaxBytes)throw new InvalidDataException();
        using var stream=await response.Content.ReadAsStreamAsync(token).ConfigureAwait(false);
        return await ReadLimited(stream,token).ConfigureAwait(false);
    }
}
