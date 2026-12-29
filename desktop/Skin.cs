using System.Drawing.Drawing2D;
using System.Runtime.InteropServices;

namespace TorSystemController;

internal static class Skin
{
    // One palette for the shell, cards, form fields and their locked states.
    internal static readonly Color Ink=Color.FromArgb(17,27,40), Rail=Color.FromArgb(25,38,53),
        Card=Color.FromArgb(28,41,56), Line=Color.FromArgb(50,67,85), Control=Color.FromArgb(39,54,72),
        Field=Color.FromArgb(36,50,68), Border=Color.FromArgb(64,83,103), Hover=Color.FromArgb(49,68,88),
        Text=Color.FromArgb(237,244,251), Quiet=Color.FromArgb(185,202,220), Disabled=Color.FromArgb(164,184,204),
        Locked=Color.FromArgb(33,46,62), Mint=Color.FromArgb(107,226,202), Teal=Color.FromArgb(13,115,101),
        Danger=Color.FromArgb(179,54,61), Soft=Color.FromArgb(26,57,64), AccentLine=Color.FromArgb(69,135,131),
        Amber=Color.FromArgb(250,202,122), AmberWash=Color.FromArgb(48,46,42), AmberChip=Color.FromArgb(69,58,40),
        Coral=Color.FromArgb(255,161,161), RedWash=Color.FromArgb(57,37,46), RedChip=Color.FromArgb(79,42,49);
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
    internal static ContextMenuStrip Menu()=>new(){
        BackColor=Card,ForeColor=Text,ShowImageMargin=false,
        Renderer=new ToolStripProfessionalRenderer(new ThemeMenuColors()){RoundedEdges=false}
    };
    internal static void Style(Control root){
        foreach(Control c in root.Controls){
            if(!applied.TryGetValue(c,out _)){
                applied.Add(c,new object());
                if(c is TextBoxBase or ComboBox or NumericUpDown or ListBox){
                    c.BackColor=Field;
                    if(c.ForeColor!=Mint)c.ForeColor=Text;
                    if(c is TextBoxBase b)b.BorderStyle=BorderStyle.None;
                    if(c is ListBox list)list.BorderStyle=BorderStyle.None;
                    if(c is NumericUpDown n)n.BorderStyle=BorderStyle.None;
                }
                if(c is TextBoxBase or ScrollableControl or ListBox or NumericUpDown){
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
    public Color Stripe {get;set;}
    public bool FieldFrame {get;set;}
    public Surface(){DoubleBuffered=true;ResizeRedraw=true;Margin=Padding.Empty;BackColor=Skin.Ink;}
    protected override void OnPaint(PaintEventArgs e){
        base.OnPaint(e);
        if(!Frame)return;
        e.Graphics.Clear(Parent?.BackColor??Skin.Ink);
        int D(int n)=>LogicalToDeviceUnits(n);
        var edge=FieldFrame?(ContainsFocus?Skin.Mint:Skin.Border):Skin.Line;
        Skin.Round(e.Graphics,ClientRectangle,D(FieldFrame?5:9),BackColor,edge);
        if(!Stripe.IsEmpty){
            int x=RightToLeft==RightToLeft.Yes?Width-D(5):D(1);
            Skin.Round(e.Graphics,new Rectangle(x,D(3),D(4),Height-D(6)),D(2),Stripe);
        }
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
        var bg=!Enabled?Skin.Locked:!hot?BackColor:
            BackColor==Skin.Teal?Color.FromArgb(13,122,107):
            BackColor==Skin.Danger?Color.FromArgb(188,60,66):Skin.Hover;
        var edge=Focused&&ShowFocusCues?Skin.Mint:!Enabled?Skin.Line:accent?bg:
            BackColor==Skin.Soft?Skin.AccentLine:Skin.Border;
        Skin.Round(g,ClientRectangle,Pill?Height/2:LogicalToDeviceUnits(6),bg,edge);
        var fg=!Enabled?Skin.Disabled:accent?Color.White:ForeColor;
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
        bool marked=Selected||Focused&&ShowFocusCues;
        if(marked||hot)Skin.Round(g,ClientRectangle,D(6),marked?Skin.Soft:Skin.Control,Focused&&ShowFocusCues?Skin.Mint:null);
        if(Selected)Skin.Round(g,new Rectangle(0,D(3),D(3),Height-D(6)),D(2),Skin.Mint);
        var fg=Selected?Skin.Mint:Skin.Text;
        using var icon=new Font("Segoe MDL2 Assets",11f);
        using var title=Skin.Face(D(12),true);
        using var note=Skin.Face(D(11));
        TextRenderer.DrawText(g,Symbol,icon,new Rectangle(D(11),0,D(21),Height),Selected?Skin.Mint:Skin.Quiet,Skin.Single);
        int h=Note.Length==0?0:D(16);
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
        TextRenderer.DrawText(g,"Tor + Xray VPN   /   3.10.0",sub,new Rectangle(D(63),y+D(6),Width-D(63),D(16)),Skin.Quiet,Skin.Single);
    }
}

// Keep keyboard toggling and screen reader semantics of the native CheckBox.
internal sealed class AccentCheck : CheckBox
{
    internal const int Indent=40;
    internal AccentCheck(){
        AutoSize=true;ForeColor=Skin.Text;Cursor=Cursors.Hand;
        UseVisualStyleBackColor=false;UseMnemonic=false;DoubleBuffered=true;ResizeRedraw=true;
        Margin=new Padding(8);
    }
    const TextFormatFlags Wrap=TextFormatFlags.NoPrefix|TextFormatFlags.WordBreak|TextFormatFlags.NoPadding;
    public override Size GetPreferredSize(Size proposedSize){
        int gap=LogicalToDeviceUnits(Indent);
        int width=proposedSize.Width>1?proposedSize.Width:int.MaxValue;
        if(MaximumSize.Width>0)width=Math.Min(width,MaximumSize.Width);
        int room=Math.Max(1,width-gap);
        var label=TextRenderer.MeasureText(Text,Font,new Size(room,int.MaxValue),Wrap);
        return new Size(Math.Min(width,gap+label.Width+2),Math.Max(LogicalToDeviceUnits(20),label.Height+2));
    }
    protected override void OnPaint(PaintEventArgs e){
        int D(int n)=>LogicalToDeviceUnits(n);
        bool rtl=RightToLeft==RightToLeft.Yes;
        var g=e.Graphics;
        g.Clear(Parent?.BackColor??Skin.Card);
        int width=D(32),height=D(16),inset=D(2);
        int x=rtl?Width-width:0,y=Math.Max(0,(Height-height)/2);
        var track=new Rectangle(x,y,width,height);
        var fill=Checked?(Enabled?Skin.Teal:Skin.Soft):Skin.Rail;
        var edge=Focused&&ShowFocusCues?Skin.Mint:Checked?Skin.AccentLine:Color.FromArgb(104,128,151);
        Skin.Round(g,track,height/2,fill,edge);
        int knob=height-2*inset;
        int offset=Checked!=rtl?width-knob-inset:inset;
        using var dot=new SolidBrush(Checked?(Enabled?Skin.Text:Skin.Mint):Skin.Disabled);
        g.FillEllipse(dot,x+offset,y+inset,knob,knob);
        int gap=D(Indent);
        var body=new Rectangle(rtl?0:gap,0,Math.Max(1,Width-gap),Height);
        var flags=Wrap|TextFormatFlags.VerticalCenter|TextFormatFlags.EndEllipsis;
        if(rtl)flags|=TextFormatFlags.RightToLeft|TextFormatFlags.Right;
        TextRenderer.DrawText(g,Text,Font,body,Enabled?ForeColor:Skin.Quiet,flags);
        if(Focused&&ShowFocusCues)ControlPaint.DrawFocusRectangle(g,body,ForeColor,BackColor);
    }
}
