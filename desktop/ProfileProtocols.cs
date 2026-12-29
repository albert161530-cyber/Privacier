using System.Text.Json;

namespace TorSystemController;

internal static partial class ProfileImporter
{
    // Normalize only known fields. A clipboard entry never supplies executable
    // code, an Xray routing policy, an inbound, a plugin or a certificate switch.
    static string Unpack(string input){
        string data=input.Replace('-','+').Replace('_','/');
        return Utf8.GetString(Convert.FromBase64String(data.PadRight((data.Length+3)/4*4,'=')));
    }
    static Entry? Shadowsocks(int index,string ip,int port,string method,string password){
        if(!PublicV4(ip) || port is <1 or >65535 || password.Length==0 || password.Any(char.IsControl) ||
            method is not ("aes-128-gcm" or "aes-256-gcm" or "chacha20-ietf-poly1305" or "chacha20-poly1305"))return null;
        string auth=Convert.ToBase64String(Utf8.GetBytes(method+":"+password)).TrimEnd('=').Replace('+','-').Replace('/','_');
        string link=$"ss://{auth}@{ip}:{port}";
        return link.Length>4096?null:new Entry(index,link,$"Shadowsocks   ·   {method}   ·   {ip}:{port}");
    }
    static Entry? ShadowsocksLink(int index,string link){
        string payload=link[5..].Split('#',2)[0];
        if(payload.Contains('?'))return null;
        string credentials,host;
        int pos=payload.LastIndexOf('@');
        if(pos<0){
            payload=Unpack(payload);
            pos=payload.LastIndexOf('@');
            if(pos<1)return null;
            credentials=payload[..pos];
        }else{
            credentials=Uri.UnescapeDataString(payload[..pos]);
            if(!credentials.Contains(':'))credentials=Unpack(credentials);
        }
        host=payload[(pos+1)..];
        if(host.EndsWith('/'))host=host[..^1];
        var parts=host.Split(':');
        int sep=credentials.IndexOf(':');
        if(parts.Length!=2 || !int.TryParse(parts[1],out int port) || sep<1)return null;
        return Shadowsocks(index,parts[0],port,credentials[..sep],credentials[(sep+1)..]);
    }
    static Entry? VMess(int index,string ip,int port,string id,string method,bool tls,string sni,bool auth){
        if(method=="")method="auto";
        sni=sni.ToLowerInvariant();
        if(!PublicV4(ip) || port is <1 or >65535 || id.Length!=36 || !Guid.TryParseExact(id,"D",out var uuid) ||
            method is not ("auto" or "aes-128-gcm" or "chacha20-poly1305"))return null;
        if(tls && sni=="")sni=ip;
        if(tls ? sni!=ip && !ServerName(sni) : sni!="")return null;
        string encoded=Convert.ToBase64String(JsonSerializer.SerializeToUtf8Bytes(new{
            v="2",add=ip,port=port.ToString(System.Globalization.CultureInfo.InvariantCulture),id=uuid.ToString("D"),
            aid="0",scy=method,net="tcp",type="none",tls=tls?"tls":"",sni,authenticated_length=auth
        }));
        return new Entry(index,"vmess://"+encoded,$"VMess   ·   {method}{(tls?" + TLS":"")}   ·   {ip}:{port}");
    }
    static Entry? VMessLink(int index,string text){
        using var doc=JsonDocument.Parse(Unpack(text[8..].Split('#',2)[0]),new JsonDocumentOptions{MaxDepth=8});
        var o=doc.RootElement;
        if(!Only(o,"v","ps","add","port","id","aid","scy","net","type","host","path","tls","sni","alpn","fp","authenticated_length") ||
            !o.TryGetProperty("port",out var p) || !int.TryParse(p.ToString(),out int port) ||
            (o.TryGetProperty("v",out var v) && v.ToString()!="2") ||
            (o.TryGetProperty("aid",out var aid) && aid.ToString()!="0") ||
            Field(o,"net") is not ("" or "tcp" or "raw") || Field(o,"type") is not ("" or "none") ||
            Field(o,"tls") is not ("" or "tls" or "none") || Field(o,"path")!="" || Field(o,"host")!="" ||
            Field(o,"fp")!="" || Field(o,"alpn")!="")return null;
        return VMess(index,Field(o,"add"),port,Field(o,"id"),Field(o,"scy"),
            Field(o,"tls")=="tls",Field(o,"sni"),Flag(o,"authenticated_length"));
    }
    static Entry? EncryptedOutbound(int index,JsonElement item){
        if(!item.TryGetProperty("server_port",out var p) || !p.TryGetInt32(out var port) ||
            Field(item,"network") is not ("" or "tcp"))return null;
        string ip=Field(item,"server");
        if(Field(item,"type")=="shadowsocks"){
            if(!Only(item,"tag","type","server","server_port","method","password","network"))return null;
            return Shadowsocks(index,ip,port,Field(item,"method"),Field(item,"password"));
        }
        if(!Only(item,"tag","type","server","server_port","uuid","security","authenticated_length","alter_id",
            "tls","packet_encoding","transport","network") ||
            Field(item,"packet_encoding") is not ("" or "xudp" or "packetaddr") ||
            (item.TryGetProperty("alter_id",out var aid) && aid.GetInt32()!=0))return null;
        if(item.TryGetProperty("transport",out var transport) &&
            (!Only(transport,"type") || Field(transport,"type") is not ("tcp" or "raw")))return null;
        bool enabled=false;
        string sni="";
        if(item.TryGetProperty("tls",out var tls)){
            if(!Only(tls,"enabled","server_name","insecure","disable_sni") || !tls.TryGetProperty("enabled",out _) ||
                Flag(tls,"insecure") || Flag(tls,"disable_sni"))return null;
            enabled=Flag(tls,"enabled");
            sni=Field(tls,"server_name");
        }
        return VMess(index,ip,port,Field(item,"uuid"),Field(item,"security"),enabled,sni,Flag(item,"authenticated_length"));
    }

    // The profile stays outside the 4096-character input control. Use a
    // newline-separated list of normalized URIs for the existing DPAPI vault.
    internal static Entry? Automatic(Catalog catalog){
        var links=catalog.Entries.Select(e=>e.Link).Distinct(StringComparer.Ordinal).ToList();
        if(links.Count==0)return null;
        if(links.Count==1)return catalog.Entries[0];
        if(links.Sum(s=>(long)s.Length+1)-1>MaxBytes)return null;
        return new Entry(-1,string.Join("\n",links),$"Auto   ·   {links.Count:N0}");
    }
}
