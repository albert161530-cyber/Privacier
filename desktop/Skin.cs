using System.Drawing.Drawing2D;
using System.Runtime.InteropServices;

namespace TorSystemController;

internal static class Skin
{
    internal static readonly Color Ink=Color.FromArgb(14,18,26), Rail=Color.FromArgb(17,23,32),
        Card=Color.FromArgb(25,32,43), Line=Color.FromArgb(50,62,76), Control=Color.FromArgb(32,44,55),
        Text=Color.FromArgb(238,244,250), Quiet=Color.FromArgb(163,178,195), Mint=Color.FromArgb(86,220,194),
        Teal=Color.FromArgb(15,143,124), Danger=Color.FromArgb(197,52,58), Soft=Color.FromArgb(24,51,54),
        Amber=Color.FromArgb(247,183,74);
    internal const TextFormatFlags Single=TextFormatFlags.NoPrefix|TextFormatFlags.SingleLine|
        TextFormatFlags.EndEllipsis|TextFormatFlags.VerticalCenter|TextFormatFlags.NoPadding;
    internal static Font Face(float pixels,bool bold=false) => new(bold?"Segoe UI Semibold":"Segoe UI",pixels,FontStyle.Regular,GraphicsUnit.Pixel);
    internal static void Round(Graphics g,Rectangle r,int radius,Color fill,Color? edge=null)
    {
        if(r.Width<2||r.Height<2)return;
        int d=Math.Max(1,Math.Min(2*radius,Math.Min(r.Width-1,r.Height-1)));
        using var path=new GraphicsPath();
        path.AddArc(r.Left,r.Top,d,d,180,90);
        path.AddArc(r.Right-1-d,r.Top,d,d,270,90);
        path.AddArc(r.Right-1-d,r.Bottom-1-d,d,d,0,90);
        path.AddArc(r.Left,r.Bottom-1-d,d,d,90,90);
        path.CloseFigure();
        g.SmoothingMode=SmoothingMode.AntiAlias;
        using var b=new SolidBrush(fill);
        g.FillPath(b,path);
        if(edge is Color outline){using var p=new Pen(outline);g.DrawPath(p,path);}
    }
    static readonly Bitmap sheet=LoadSheet();
    static Bitmap LoadSheet(){
        using var stream=typeof(Skin).Assembly.GetManifestResourceStream("Privacier.Art.png")!;
        using var image=new Bitmap(stream);
        return new Bitmap(image);
    }
    internal static void Logo(Graphics g,int id,Rectangle rect){
        g.InterpolationMode=InterpolationMode.HighQualityBicubic;
        g.DrawImage(sheet,rect,new Rectangle(id%7*120,id/7*120,120,120),GraphicsUnit.Pixel);
    }
    [DllImport("dwmapi.dll")]
    static extern int DwmSetWindowAttribute(IntPtr handle,int attribute,ref int value,int size);
    [DllImport("uxtheme.dll",CharSet=CharSet.Unicode)]
    static extern int SetWindowTheme(IntPtr h,string app,string? id);
    internal static void DarkFrame(IntPtr h){
        int enabled=1;
        if(DwmSetWindowAttribute(h,20,ref enabled,4)!=0)DwmSetWindowAttribute(h,19,ref enabled,4);
    }
    static readonly System.Runtime.CompilerServices.ConditionalWeakTable<Control,object> applied=new();
    internal static void Style(Control root){
        foreach(Control c in root.Controls){
            if(!applied.TryGetValue(c,out _)){
                applied.Add(c,new object());
                if(c is TextBoxBase or ComboBox or NumericUpDown){
                    c.BackColor=Color.FromArgb(20,27,36);
                    c.ForeColor=Text;
                    if(c is TextBoxBase b && b.BorderStyle!=BorderStyle.None)b.BorderStyle=BorderStyle.FixedSingle;
                    if(c is ComboBox combo)combo.FlatStyle=FlatStyle.Flat;
                    if(c is NumericUpDown n)n.BorderStyle=BorderStyle.FixedSingle;
                }
                if(c is TextBoxBase or ScrollableControl or CheckBox or ComboBox){
                    c.HandleCreated+=(_,_)=>SetWindowTheme(c.Handle,"DarkMode_Explorer",null);
                    if(c.IsHandleCreated)SetWindowTheme(c.Handle,"DarkMode_Explorer",null);
                }
            }
            if(c.HasChildren)Style(c);
        }
    }
}
internal class Surface : Panel
{
    public bool Frame {get;set;}
    public Surface(){DoubleBuffered=true;ResizeRedraw=true;Margin=Padding.Empty;BackColor=Skin.Ink;}
    protected override void OnPaint(PaintEventArgs e){
        base.OnPaint(e);
        if(!Frame)return;
        e.Graphics.Clear(Parent?.BackColor??Skin.Ink);
        Skin.Round(e.Graphics,ClientRectangle,LogicalToDeviceUnits(9),BackColor,Skin.Line);
    }
}
internal class ActionButton : Button
{
    internal string Symbol="";
    internal bool Pill;
    protected bool hot;
    internal ActionButton(){
        FlatStyle=FlatStyle.Flat;FlatAppearance.BorderSize=0;TabStop=true;
        Cursor=Cursors.Hand;DoubleBuffered=true;ResizeRedraw=true;UseVisualStyleBackColor=false;
        ForeColor=Skin.Text;BackColor=Skin.Control;UseMnemonic=false;
    }
    protected override void OnMouseEnter(EventArgs e){base.OnMouseEnter(e);hot=true;Invalidate();}
    protected override void OnMouseLeave(EventArgs e){base.OnMouseLeave(e);hot=false;Invalidate();}
    protected override void OnPaint(PaintEventArgs e){
        var g=e.Graphics;
        g.Clear(Parent?.BackColor??Skin.Ink);
        bool accent=BackColor==Skin.Teal || BackColor==Skin.Danger;
        var bg=!Enabled?Color.FromArgb(27,34,45):hot?ControlPaint.Light(BackColor,.14f):BackColor;
        var edge=Focused?Skin.Mint:accent?bg:BackColor==Skin.Soft?Color.FromArgb(45,118,109):Skin.Line;
        Skin.Round(g,ClientRectangle,Pill?Height/2:LogicalToDeviceUnits(6),bg,edge);
        var fg=Enabled?ForeColor:Color.FromArgb(125,141,156);
        int inset=LogicalToDeviceUnits(6),ico=Symbol.Length==0?0:LogicalToDeviceUnits(19);
        int w=TextRenderer.MeasureText(g,Text,Font,new Size(10000,Height),Skin.Single).Width;
        int left=Math.Max(inset,(Width-w-ico)/2);
        if(ico>0){
            using var f=new Font("Segoe MDL2 Assets",Font.SizeInPoints+1);
            TextRenderer.DrawText(g,Symbol,f,new Rectangle(left,0,ico,Height),fg,Skin.Single);
        }
        TextRenderer.DrawText(g,Text,Font,new Rectangle(left+ico,0,Math.Max(1,Width-left-ico-inset),Height),fg,Skin.Single);
    }
}
internal sealed class RailButton : ActionButton
{
    internal bool Selected;
    internal string Note="";
    internal RailButton(string symbol){Symbol=symbol;BackColor=Skin.Rail;}
    protected override void OnPaint(PaintEventArgs e){
        var g=e.Graphics;
        g.Clear(Skin.Rail);
        int D(int n)=>LogicalToDeviceUnits(n);
        bool marked=Selected||Focused;
        if(marked||hot)Skin.Round(g,ClientRectangle,D(6),marked?Skin.Soft:Skin.Card,Focused?Skin.Mint:null);
        if(Selected)Skin.Round(g,new Rectangle(0,D(3),D(3),Height-D(6)),D(2),Skin.Mint);
        var fg=Selected?Skin.Mint:Skin.Text;
        using var icon=new Font("Segoe MDL2 Assets",11f);
        using var title=Skin.Face(D(12),true);
        using var note=Skin.Face(D(10));
        TextRenderer.DrawText(g,Symbol,icon,new Rectangle(D(11),0,D(21),Height),Selected?Skin.Mint:Skin.Quiet,Skin.Single);
        int h=Note.Length==0?0:D(14);
        int x=D(33),w=Math.Max(1,Width-x-D(5));
        TextRenderer.DrawText(g,Text,title,new Rectangle(x,0,w,Height-h),fg,Skin.Single);
        if(h>0)TextRenderer.DrawText(g,Note,note,new Rectangle(x,(Height-h)/2+D(8),w,h),Skin.Quiet,Skin.Single);
    }
}
internal sealed class Brand : Surface
{
    public Brand(){BackColor=Skin.Rail;}
    protected override void OnPaint(PaintEventArgs e){
        var g=e.Graphics;
        int D(int n)=>LogicalToDeviceUnits(n);
        int y=Height/2;
        Skin.Logo(g,48,new Rectangle(D(18),y-D(19),D(38),D(38)));
        using var f=Skin.Face(D(20),true);using var sub=Skin.Face(D(11));
        TextRenderer.DrawText(g,"PRIVACIER",f,new Rectangle(D(62),y-D(23),Width-D(62),D(30)),Skin.Text,Skin.Single);
        TextRenderer.DrawText(g,"Tor System VPN   /   3.7.0",sub,new Rectangle(D(63),y+D(6),Width-D(63),D(16)),Skin.Quiet,Skin.Single);
    }
}

// Keep keyboard toggling and screen reader semantics of the native CheckBox.
internal sealed class AccentCheck : CheckBox
{
    internal AccentCheck(){
        AutoSize=true;ForeColor=Skin.Text;Cursor=Cursors.Hand;
        UseVisualStyleBackColor=false;DoubleBuffered=true;
        Margin=new Padding(8);
    }
    protected override void OnPaint(PaintEventArgs e){
        int D(int n)=>LogicalToDeviceUnits(n);
        bool rtl=RightToLeft==RightToLeft.Yes;
        var g=e.Graphics;
        g.Clear(Parent?.BackColor??Skin.Card);
        int side=D(14),x=rtl?Width-side:0,y=Math.Max(0,(Height-side)/2);
        var mark=new Rectangle(x,y,side,side);
        var bg=Checked?Skin.Teal:Skin.Rail;
        Skin.Round(g,mark,D(3),bg,Focused?Skin.Mint:Checked?Skin.Teal:Skin.Line);
        if(Checked){
            using var pen=new Pen(Enabled?Color.White:Skin.Quiet,Math.Max(1,D(2))){StartCap=LineCap.Round,EndCap=LineCap.Round};
            g.DrawLines(pen,new[]{new Point(x+D(3),y+D(7)),new Point(x+D(6),y+D(10)),new Point(x+D(11),y+D(4))});
        }
        int gap=D(19);
        var body=new Rectangle(rtl?0:gap,0,Math.Max(1,Width-gap),Height);
        var flags=TextFormatFlags.NoPrefix|TextFormatFlags.WordBreak|TextFormatFlags.VerticalCenter|TextFormatFlags.NoPadding;
        if(rtl)flags|=TextFormatFlags.RightToLeft|TextFormatFlags.Right;
        TextRenderer.DrawText(g,Text,Font,body,Enabled?ForeColor:Skin.Quiet,flags);
        if(Focused&&ShowFocusCues)ControlPaint.DrawFocusRectangle(g,body,ForeColor,BackColor);
    }
}
