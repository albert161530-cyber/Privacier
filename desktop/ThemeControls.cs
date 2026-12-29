using System.Drawing.Drawing2D;
using System.Runtime.InteropServices;

namespace TorSystemController;

// WinForms can replace WParam with a temporary DC during WM_PAINT. That DC
// expires when the native paint finishes. Only use the original message.
internal static class ThemePaint
{
    internal const int WM_PAINT = 0x000F, WM_PRINTCLIENT = 0x0318, PRF_CLIENT = 4;
    const uint OBJ_DC = 3, OBJ_METADC = 4, OBJ_MEMDC = 10, OBJ_ENHMETADC = 12;

    [DllImport("gdi32.dll", ExactSpelling = true)]
    static extern uint GetObjectType(IntPtr handle);

    internal static bool IsPaint(int message) => message is WM_PAINT or WM_PRINTCLIENT;

    internal static bool HasTarget(Message request)
    {
        if (request.WParam == IntPtr.Zero) return request.Msg == WM_PAINT;
        return GetObjectType(request.WParam) is OBJ_DC or OBJ_MEMDC or OBJ_METADC or OBJ_ENHMETADC;
    }

    internal static Graphics? Open(Control control, Message request)
    {
        if (control.IsDisposed || control.Disposing || !control.IsHandleCreated ||
            request.HWnd != control.Handle || control.ClientSize.Width <= 0 || control.ClientSize.Height <= 0)
            return null;
        if (request.Msg == WM_PRINTCLIENT && (request.LParam.ToInt64() & PRF_CLIENT) == 0)
            return null;

        // Ordinary screen painting needs a fresh context. A caller-supplied
        // drawing target belongs to the caller for the duration of the message.
        if (request.WParam == IntPtr.Zero)
            return request.Msg == WM_PAINT ? control.CreateGraphics() : null;
        return HasTarget(request) ? Graphics.FromHdc(request.WParam) : null;
    }
}

// An ancestor can be disabled for the entire session. WinForms normally derives
// disabled label ink from the background, which makes dark labels disappear.
internal sealed class ThemeLabel : Label
{
    string glyph="";
    internal ThemeLabel(){
        UseMnemonic=false;
        SetStyle(ControlStyles.UserPaint|ControlStyles.OptimizedDoubleBuffer|ControlStyles.ResizeRedraw,true);
    }
    internal void SetGlyph(string value){
        glyph=value;
        int space=value.Length==0?0:LogicalToDeviceUnits(23);
        Padding=RightToLeft==RightToLeft.Yes?new Padding(0,0,space,0):new Padding(space,0,0,0);
        Invalidate();
    }
    protected override void OnRightToLeftChanged(EventArgs e){
        base.OnRightToLeftChanged(e);
        if(!string.IsNullOrEmpty(glyph))SetGlyph(glyph);
    }
    protected override void OnPaint(PaintEventArgs e){
        bool rtl=RightToLeft==RightToLeft.Yes;
        if(Enabled)base.OnPaint(e);
        else {
            var r=new Rectangle(Padding.Left,Padding.Top,Math.Max(0,Width-Padding.Horizontal),Math.Max(0,Height-Padding.Vertical));
            var align=TextAlign;
            var format=TextFormatFlags.NoPrefix|TextFormatFlags.PreserveGraphicsClipping;
            if(align is ContentAlignment.TopCenter or ContentAlignment.MiddleCenter or ContentAlignment.BottomCenter)
                format|=TextFormatFlags.HorizontalCenter;
            else if(rtl!=(align is ContentAlignment.TopRight or ContentAlignment.MiddleRight or ContentAlignment.BottomRight))
                format|=TextFormatFlags.Right;
            if(rtl)format|=TextFormatFlags.RightToLeft;
            if(AutoEllipsis)format|=TextFormatFlags.EndEllipsis;
            if(!AutoSize&&AutoEllipsis&&Height<2*Font.Height)
                format|=TextFormatFlags.SingleLine|TextFormatFlags.VerticalCenter;
            else format|=TextFormatFlags.WordBreak|TextFormatFlags.TextBoxControl;
            if(r.Width>0&&r.Height>0)TextRenderer.DrawText(e.Graphics,Text,Font,r,ForeColor,format);
        }
        if(glyph.Length!=0){
            int side=LogicalToDeviceUnits(17);
            using var icon=new Font("Segoe MDL2 Assets",10f);
            TextRenderer.DrawText(e.Graphics,glyph,icon,new Rectangle(rtl?Width-side:0,Padding.Top,side,Font.Height),
                Skin.Quiet,Skin.Single|TextFormatFlags.HorizontalCenter);
        }
    }
}

// Native EDIT keeps selection, paste, IME, password masking and caret handling.
// Paint only the empty hint or the locked value, neither of which has a caret.
internal class ThemeTextBox : TextBox
{
    internal int FrameWidth;
    internal ThemeTextBox(){BackColor=Skin.Field;ForeColor=Skin.Text;BorderStyle=BorderStyle.None;}
    protected override void OnGotFocus(EventArgs e){base.OnGotFocus(e);Invalidate();}
    protected override void OnLostFocus(EventArgs e){base.OnLostFocus(e);Invalidate();}
    protected override void WndProc(ref Message m){
        if(!ThemePaint.IsPaint(m.Msg)){base.WndProc(ref m);return;}
        if(!ThemePaint.HasTarget(m)){m.Result=IntPtr.Zero;return;}
        var native=m;
        base.WndProc(ref native);
        m.Result=native.Result;
        if(IsDisposed || Disposing || !IsHandleCreated || Focused)return;
        bool hint=TextLength==0 && PlaceholderText.Length!=0;
        if(!hint && (Enabled || TextLength==0))return;
        // Never hand the contents of a password field to the custom renderer.
        string display=hint?PlaceholderText:(UseSystemPasswordChar||PasswordChar!='\0')?"••••••••":Text;
        using var g=ThemePaint.Open(this,m);
        if(g==null)return;
        using var background=new SolidBrush(BackColor);
        g.FillRectangle(background,ClientRectangle);
        var flags=Multiline?TextFormatFlags.NoPrefix|TextFormatFlags.NoPadding|TextFormatFlags.WordBreak:Skin.Single;
        if(RightToLeft==RightToLeft.Yes)flags|=TextFormatFlags.RightToLeft|TextFormatFlags.Right;
        TextRenderer.DrawText(g,display,Font,ClientRectangle,hint?Skin.Disabled:Skin.Quiet,flags);
    }
}

// Keep the magnifier inside the field surface. A separate Label can cover the
// border and clip the font glyph at fractional Windows display scales.
internal sealed class SearchField : Surface
{
    readonly TextBox editor;
    internal SearchField(TextBox input)
    {
        Frame=FieldFrame=true;
        BackColor=Skin.Field;
        Cursor=Cursors.IBeam;
        editor=input;
        editor.BorderStyle=BorderStyle.None;
        Controls.Add(editor);
        Enter+=(_,_)=>Invalidate();
        Leave+=(_,_)=>Invalidate();
        Click+=(_,_)=>editor.Focus();
    }

    internal int D(int n)=>LogicalToDeviceUnits(n);
    internal Rectangle IconBounds {
        get {
            int side=D(14), inset=D(10);
            return new Rectangle(RightToLeft==RightToLeft.Yes?Width-inset-side:inset,
                (ClientSize.Height-side)/2,side,side);
        }
    }
    protected override void OnRightToLeftChanged(EventArgs e)
    {
        base.OnRightToLeftChanged(e);
        PerformLayout();
        Invalidate();
    }
    protected override void OnLayout(LayoutEventArgs e)
    {
        base.OnLayout(e);
        if(editor==null || editor.Parent!=this)return;
        int start=D(10), end=ClientSize.Width-D(10), height=editor.PreferredHeight;
        if(RightToLeft==RightToLeft.Yes)end=IconBounds.Left-D(8);
        else start=IconBounds.Right+D(8);
        editor.SetBounds(start,Math.Max(0,(ClientSize.Height-height)/2),Math.Max(1,end-start),height);
    }
    protected override void OnPaint(PaintEventArgs e)
    {
        base.OnPaint(e);
        var r=IconBounds;
        if(r.Height<6 || r.Top<2)return;
        var g=e.Graphics;
        g.SmoothingMode=SmoothingMode.AntiAlias;
        using var pen=new Pen(ContainsFocus?Skin.Mint:Skin.Quiet,Math.Max(1.2f,r.Width/10f))
            {StartCap=LineCap.Round,EndCap=LineCap.Round};
        float unit=r.Width/14f;
        g.DrawEllipse(pen,r.Left+unit,r.Top+unit,8.6f*unit,8.6f*unit);
        g.DrawLine(pen,r.Left+8.4f*unit,r.Top+8.4f*unit,r.Left+13*unit,r.Top+13*unit);
    }
}

// Pad single-line edits without changing their input behavior or tab order.
// Retain the requested outer width across language rebuilds and narrow layouts.
internal sealed class EditFrame : Surface
{
    readonly ThemeTextBox editor;
    internal static Control Wrap(Control c)=>c is ThemeTextBox box && !box.Multiline?new EditFrame(box):c;
    internal EditFrame(ThemeTextBox box){
        editor=box;
        Frame=FieldFrame=true;
        BackColor=Skin.Field;
        Margin=box.Margin;
        if(box.FrameWidth==0)box.FrameWidth=box.Width;
        Size=new Size(box.FrameWidth,Math.Max(LogicalToDeviceUnits(28),box.PreferredHeight+LogicalToDeviceUnits(6)));
        Controls.Add(box);
        Cursor=Cursors.IBeam;
        Click+=(_,_)=>box.Focus();
        Enter+=(_,_)=>Invalidate();
        Leave+=(_,_)=>Invalidate();
    }
    protected override void OnLayout(LayoutEventArgs e){
        base.OnLayout(e);
        if(editor==null || editor.Parent!=this)return;
        int inset=LogicalToDeviceUnits(8), h=editor.PreferredHeight;
        editor.SetBounds(inset,Math.Max(0,(ClientSize.Height-h)/2),Math.Max(1,ClientSize.Width-2*inset),h);
    }
}

// Owner drawing by itself only themes list items. Paint the closed face too,
// including the native button area, while keeping the real ComboBox and popup.
internal sealed class ThemeComboBox : ComboBox
{
    bool hot;
    int D(int n)=>LogicalToDeviceUnits(n);
    internal ThemeComboBox(){
        BackColor=Skin.Field;ForeColor=Skin.Text;
        DrawMode=DrawMode.OwnerDrawFixed;FlatStyle=FlatStyle.Flat;
        SetRowHeight();
    }
    void SetRowHeight(){
        int h=Math.Max(D(21),Font.Height+D(4));
        if(ItemHeight!=h)ItemHeight=h;
    }
    protected override void OnFontChanged(EventArgs e){base.OnFontChanged(e);SetRowHeight();}
    protected override void OnMouseEnter(EventArgs e){base.OnMouseEnter(e);hot=true;Invalidate();}
    protected override void OnMouseLeave(EventArgs e){base.OnMouseLeave(e);hot=false;Invalidate();}
    protected override void OnGotFocus(EventArgs e){base.OnGotFocus(e);Invalidate();}
    protected override void OnLostFocus(EventArgs e){base.OnLostFocus(e);Invalidate();}
    protected override void OnDropDownClosed(EventArgs e){base.OnDropDownClosed(e);Invalidate();}
    protected override void OnSelectedIndexChanged(EventArgs e){base.OnSelectedIndexChanged(e);Invalidate();}
    protected override void OnDrawItem(DrawItemEventArgs e){
        bool highlight=(e.State&DrawItemState.Selected)!=0 && (e.State&DrawItemState.ComboBoxEdit)==0;
        using var fill=new SolidBrush(highlight?Skin.Soft:Skin.Field);
        e.Graphics.FillRectangle(fill,e.Bounds);
        PaintValue(e.Graphics,e.Bounds,e.Index,highlight);
        base.OnDrawItem(e);
    }
    void PaintValue(Graphics g,Rectangle r,int index,bool highlight){
        if(index<0||index>=Items.Count||r.Width<1||r.Height<1)return;
        bool rtl=RightToLeft==RightToLeft.Yes;
        object item=Items[index]!;
        string code=item switch{
            LanguageOption lang=>Flags.Languages.GetValueOrDefault(lang.Code,""),
            CountryChoice country=>country.Code,_=>""
        };
        r.Inflate(-D(7),0);
        if(code.Length>0 && Flags.ImageFor(code) is Bitmap flagImage){
            int w=D(19),h=D(17);
            g.InterpolationMode=InterpolationMode.HighQualityBicubic;
            g.DrawImage(flagImage,new Rectangle(rtl?r.Right-w:r.X,r.Y+(r.Height-h)/2,w,h));
            if(!rtl)r.X+=D(26);
            r.Width-=D(26);
        }
        var format=Skin.Single;
        if(rtl)format|=TextFormatFlags.RightToLeft|TextFormatFlags.Right;
        if(r.Width>0)TextRenderer.DrawText(g,GetItemText(item),Font,r,!Enabled?Skin.Quiet:highlight?Skin.Mint:Skin.Text,format);
    }
    protected override void WndProc(ref Message m){
        if(!ThemePaint.IsPaint(m.Msg)){base.WndProc(ref m);return;}
        if(!ThemePaint.HasTarget(m)){m.Result=IntPtr.Zero;return;}
        var native=m;
        base.WndProc(ref native);
        m.Result=native.Result;
        if(IsDisposed || Disposing || !IsHandleCreated || Width<D(30) || Height<4)return;
        using var g=ThemePaint.Open(this,m);
        if(g!=null)DrawFace(g);
    }
    void DrawFace(Graphics g){
        bool rtl=RightToLeft==RightToLeft.Yes;
        var r=ClientRectangle;
        int area=Math.Max(SystemInformation.VerticalScrollBarWidth+D(4),D(24));
        var fill=Enabled?Skin.Field:Skin.Locked;
        var edge=Enabled&&ContainsFocus?Skin.Mint:Enabled&&hot?Skin.AccentLine:Skin.Border;
        // The UDP target is editable. Leave its child EDIT window intact.
        if(DropDownStyle==ComboBoxStyle.DropDownList){
            using var background=new SolidBrush(Parent?.BackColor??Skin.Card);
            g.FillRectangle(background,r);
            Skin.Round(g,r,D(5),fill,edge);
            PaintValue(g,new Rectangle(rtl?area:0,1,r.Width-area,r.Height-2),SelectedIndex,false);
        }else{
            using var brush=new SolidBrush(fill);
            g.FillRectangle(brush,rtl?0:r.Width-area,0,area,r.Height);
            using var outline=new Pen(edge);
            g.DrawRectangle(outline,0,0,r.Width-1,r.Height-1);
        }
        int x=rtl?area/2:r.Width-area/2,y=r.Height/2;
        using var arrow=new Pen(Enabled?Skin.Quiet:Skin.Disabled,Math.Max(1f,DeviceDpi/80f)){
            StartCap=LineCap.Round,EndCap=LineCap.Round,LineJoin=LineJoin.Round
        };
        g.SmoothingMode=SmoothingMode.AntiAlias;
        g.DrawLines(arrow,new[]{new Point(x-D(4),y-D(2)),new Point(x,y+D(2)),new Point(x+D(4),y-D(2))});
    }
}

internal sealed class ThemeListBox : ListBox
{
    internal ThemeListBox(){
        DrawMode=DrawMode.OwnerDrawFixed;
        BorderStyle=BorderStyle.None;
        BackColor=Skin.Field;
        ForeColor=Skin.Text;
        ItemHeight=Math.Max(LogicalToDeviceUnits(24),Font.Height+LogicalToDeviceUnits(6));
    }
    protected override void OnFontChanged(EventArgs e){
        base.OnFontChanged(e);
        ItemHeight=Math.Max(LogicalToDeviceUnits(24),Font.Height+LogicalToDeviceUnits(6));
    }
    // Native ListBox no longer measures horizontal scroll extent in owner-draw mode.
    internal void FitContent(){
        int widest=0;
        foreach(var item in Items){
            string s=GetItemText(item)??"";
            widest=Math.Max(widest,TextRenderer.MeasureText(s,Font).Width);
        }
        HorizontalExtent=widest+LogicalToDeviceUnits(18);
    }
    protected override void OnDrawItem(DrawItemEventArgs e){
        if(e.Index<0||e.Index>=Items.Count)return;
        bool selected=(e.State&DrawItemState.Selected)!=0;
        var bg=selected?Skin.Soft:BackColor;
        using var brush=new SolidBrush(bg);
        e.Graphics.FillRectangle(brush,e.Bounds);
        var area=e.Bounds;
        area.Inflate(-LogicalToDeviceUnits(8),0);
        var format=Skin.Single;
        if(RightToLeft==RightToLeft.Yes)format|=TextFormatFlags.RightToLeft|TextFormatFlags.Right;
        if(area.Width>0)TextRenderer.DrawText(e.Graphics,GetItemText(Items[e.Index]),Font,area,
            !Enabled?Skin.Quiet:selected?Skin.Mint:Skin.Text,format);
        if(selected&&Focused&&ShowFocusCues)e.DrawFocusRectangle();
        base.OnDrawItem(e);
    }
}

internal sealed class ThemeMenuColors : ProfessionalColorTable
{
    public override Color ToolStripDropDownBackground=>Skin.Card;
    public override Color MenuBorder=>Skin.Border;
    public override Color MenuItemBorder=>Skin.AccentLine;
    public override Color MenuItemSelected=>Skin.Soft;
    public override Color MenuItemSelectedGradientBegin=>Skin.Soft;
    public override Color MenuItemSelectedGradientEnd=>Skin.Soft;
    public override Color SeparatorDark=>Skin.Line;
    public override Color SeparatorLight=>Skin.Line;
}
