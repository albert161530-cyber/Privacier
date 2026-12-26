using System.Globalization;
using System.IO.Compression;
using System.Text.Json;

namespace TorSystemController;

internal sealed record CountryChoice(string Code,string Name)
{
    public override string ToString()=>Code=="" ? Name : Code+"  ·  "+Name;
}

internal static class Flags
{
    // One representative flag per language. The ISO code remains authoritative.
    internal static readonly Dictionary<string,string> Languages = new(){
        ["en"]="GB", ["es"]="ES", ["zh-CN"]="CN", ["zh-TW"]="TW", ["hi"]="IN",
        ["ar"]="SA", ["pt"]="PT", ["ru"]="RU", ["fr"]="FR", ["de"]="DE", ["ja"]="JP",
        ["ko"]="KR", ["fa"]="IR", ["tr"]="TR", ["it"]="IT", ["id"]="ID", ["vi"]="VN",
        ["uk"]="UA", ["pl"]="PL", ["nl"]="NL", ["th"]="TH", ["bn"]="BD", ["ur"]="PK",
        ["ms"]="MY", ["tl"]="PH", ["ro"]="RO", ["cs"]="CZ", ["sv"]="SE", ["el"]="GR",
        ["hu"]="HU", ["he"]="IL", ["fi"]="FI", ["da"]="DK", ["no"]="NO", ["my"]="MM",
        ["kk"]="KZ", ["be"]="BY", ["sr"]="RS", ["hr"]="HR", ["bg"]="BG", ["sk"]="SK",
        ["lt"]="LT", ["lv"]="LV", ["et"]="EE", ["sl"]="SI", ["sw"]="TZ", ["ta"]="IN",
        ["te"]="IN", ["mr"]="IN", ["pa"]="IN", ["uz"]="UZ", ["az"]="AZ", ["ka"]="GE",
        ["hy"]="AM", ["ca"]="ES", ["ku"]="IQ", ["ps"]="AF", ["am"]="ET"
    };
    static readonly ZipArchive archive = new(typeof(Flags).Assembly.GetManifestResourceStream("Privacier.Flags.zip")!,ZipArchiveMode.Read);
    static readonly Dictionary<string,Bitmap> images=new();
    internal static readonly Dictionary<string,string[]> Names=ReadNames();
    static Dictionary<string,string[]> ReadNames(){
        using var stream=archive.GetEntry("countries.json")!.Open();
        return JsonSerializer.Deserialize<Dictionary<string,string[]>>(stream)!;
    }
    internal static Bitmap? ImageFor(string code){
        if(images.TryGetValue(code,out var found))return found;
        var entry=archive.GetEntry(code+".png");
        if(entry==null)return null;
        using var s=entry.Open();
        using var png=new Bitmap(s);
        return images[code]=new Bitmap(png);
    }
    internal static string Label(string code,string locale){
        if(!Names.TryGetValue(code,out var pair))return code;
        if(locale=="es")return pair[1];
        if(locale=="en")return pair[0];
        try{return new RegionInfo(code).DisplayName;}catch(ArgumentException){return pair[0];}
    }
}
internal sealed partial class Dashboard
{
    static ComboBox CountryPicker()=>new(){
        DropDownStyle=ComboBoxStyle.DropDownList,Width=270,RightToLeft=RightToLeft.No,
        MaxDropDownItems=12,IntegralHeight=true
    };
    readonly ComboBox country=CountryPicker(),mainCountry=CountryPicker(),moatCountry=CountryPicker();
    bool countrySync;
    static string CodeOf(ComboBox box)=>(box.SelectedItem as CountryChoice)?.Code??"";
    void SetupFlags(){
        foreach(var picker in new[]{country,mainCountry,moatCountry,language}){
            picker.DrawMode=DrawMode.OwnerDrawFixed;
            picker.ItemHeight=D(20);
            picker.DropDownWidth=D(340);
            picker.DrawItem+=DrawChoice;
        }
        country.SelectedIndexChanged+=(_,_)=>SyncCountry(country,mainCountry);
        mainCountry.SelectedIndexChanged+=(_,_)=>SyncCountry(mainCountry,country);
    }
    void SyncCountry(ComboBox from,ComboBox to){
        if(countrySync||from.SelectedIndex<0)return;
        countrySync=true;
        try{to.SelectedIndex=from.SelectedIndex;}finally{countrySync=false;}
        DisplayCountry();
    }
    void FillCountries(Preferences s){
        var choices=new List<CountryChoice>{new("",T("exit_auto"))};
        var codes=Flags.Names.Keys.Concat(new[]{s.Country,s.MoatCountry})
            .Where(c=>!string.IsNullOrEmpty(c)).Distinct(StringComparer.OrdinalIgnoreCase).OrderBy(c=>c,StringComparer.Ordinal);
        foreach(var c in codes)choices.Add(new CountryChoice(c,Flags.Label(c,s.Language)));
        countrySync=true;
        try{
            foreach(var box in new[]{country,mainCountry,moatCountry}){
                box.BeginUpdate();
                try{
                    box.Items.Clear();
                    box.Items.AddRange(choices.ToArray());
                    string code=box==moatCountry?s.MoatCountry:s.Country;
                    box.SelectedIndex=Math.Max(0,choices.FindIndex(c=>string.Equals(c.Code,code,StringComparison.OrdinalIgnoreCase)));
                }finally{box.EndUpdate();}
            }
        }finally{countrySync=false;}
        country.AccessibleName=mainCountry.AccessibleName=T("country");
        moatCountry.AccessibleName=T("moat_country");
        language.AccessibleName=T("language");
        DisplayCountry();
    }
    void DrawChoice(object? sender,DrawItemEventArgs e){
        if(sender is not ComboBox box || e.Index<0 || e.Index>=box.Items.Count)return;
        object item=box.Items[e.Index]!;
        string code=item switch{LanguageOption l=>Flags.Languages.GetValueOrDefault(l.Code,""),CountryChoice c=>c.Code,_=>""};
        var r=e.Bounds;
        bool focus=(e.State&DrawItemState.Selected)!=0;
        using var brush=new SolidBrush(focus?Skin.Soft:box.BackColor);
        e.Graphics.FillRectangle(brush,r);
        int x=r.X+D(5);
        if(code!="" && Flags.ImageFor(code) is Bitmap flagImage){
            e.Graphics.InterpolationMode=System.Drawing.Drawing2D.InterpolationMode.HighQualityBicubic;
            e.Graphics.DrawImage(flagImage,new Rectangle(x,r.Y+(r.Height-D(17))/2,D(19),D(17)));
            x+=D(25);
        }
        string text=item.ToString()??"";
        TextRenderer.DrawText(e.Graphics,text,box.Font,new Rectangle(x,r.Y,Math.Max(1,r.Right-x-D(3)),r.Height),
            !box.Enabled?Muted:focus?Mint:Skin.Text,Skin.Single);
        e.DrawFocusRectangle();
    }
}
