namespace TorSystemController;

// All forms share the same card spacing, including dynamically shown OnionShare rows.
internal sealed class SectionCard : FlowLayoutPanel
{
    internal SectionCard(){
        DoubleBuffered=true;
        ResizeRedraw=true;
        BackColor=Skin.Card;
        AutoSize=true;
        AutoSizeMode=AutoSizeMode.GrowAndShrink;
        FlowDirection=FlowDirection.TopDown;
        WrapContents=false;
    }
    protected override void OnPaintBackground(PaintEventArgs e){
        e.Graphics.Clear(Skin.Ink);
        Skin.Round(e.Graphics,ClientRectangle,LogicalToDeviceUnits(8),Skin.Card,Skin.Line);
    }
}
internal sealed partial class Dashboard
{
    readonly FlowLayoutPanel learning=Panel();
    readonly Label shareHeading=LabelFor(""),sessionHeading=LabelFor("");
    readonly Label logHeading=LabelFor(""),networkHeading=LabelFor("");
    readonly System.Runtime.CompilerServices.ConditionalWeakTable<Control,SizeHint> widths=new();
    sealed record SizeHint(int Width);
    Label Heading(string text){
        var title=LabelFor(text,9.5f);
        title.Font=new Font("Segoe UI Semibold",9.5f);
        title.Margin=new Padding(0,0,0,D(6));
        return title;
    }
    Label Note(string text){
        var note=LabelFor(text,9f);
        note.ForeColor=Muted;
        note.Margin=new Padding(0,D(2),0,D(3));
        return note;
    }
    Label Caption(string text){
        var caption=LabelFor(text,9);
        caption.Margin=new Padding(0,D(6),D(9),D(3));
        return caption;
    }
    FlowLayoutPanel Option(CheckBox toggle,string hint=""){
        var cell=new FlowLayoutPanel{FlowDirection=FlowDirection.TopDown,AutoSize=true,
            AutoSizeMode=AutoSizeMode.GrowAndShrink,WrapContents=false,Margin=Padding.Empty,Tag="option"};
        toggle.Margin=new Padding(0,D(2),D(5),D(1));
        cell.Controls.Add(toggle);
        if(hint!=""){
            var note=Note(T(hint));
            int offset=D(AccentCheck.Indent);
            note.Margin=RightToLeft==RightToLeft.Yes?new Padding(D(4),0,offset,D(2)):new Padding(offset,0,D(4),D(2));
            cell.Controls.Add(note);
        }
        return cell;
    }
    FlowLayoutPanel Choices(params Control[] cells){
        var row=Row(cells);
        row.Tag="columns";
        return row;
    }
    string SectionGlyph(FlowLayoutPanel pane,string title){
        if(pane==basic){
            if(title==T("settings"))return "\uE713";
            if(title==T("startup_group"))return "\uE756";
            if(title==T("country_migration"))return "\uE909";
            if(title==T("components_group"))return "\uE895";
            return "\uE968";
        }
        if(pane==browser)return title==T("onion_quick")?"\uE71B":"\uE8B2";
        if(pane==advanced)return "\uE8AB";
        if(pane==node)return "\uE968";
        if(pane==security)return "\uEA18";
        if(pane==learning)return "\uE736";
        if(pane==donate)return "\uEB51";
        return "\uE898";
    }
    void StyleHeading(Label title,string symbol){
        title.Font=new Font("Segoe UI Semibold",10.5f);
        title.Margin=new Padding(0,0,0,D(7));
        if(title is ThemeLabel themed)themed.SetGlyph(symbol);
    }
    SectionCard AddSection(FlowLayoutPanel pane,string title,params Control[] content){
        var box=new SectionCard{Padding=new Padding(D(14),D(11),D(14),D(10)),
            Margin=new Padding(0,0,0,D(11))};
        box.SuspendLayout();
        if(title!=""){
            var label=Heading(title);
            StyleHeading(label,SectionGlyph(pane,title));
            box.Controls.Add(label);
        }else if(content.FirstOrDefault() is Label heading)StyleHeading(heading,SectionGlyph(pane,title));
        foreach(var item in content){
            var c=EditFrame.Wrap(item);
            if(c is FlowLayoutPanel)c.Margin=Padding.Empty;
            if(c is TextBoxBase or EditFrame or CheckBox or Button)c.Margin=new Padding(0,D(3),D(6),D(3));
            box.Controls.Add(c);
        }
        box.ResumeLayout(false);
        pane.Controls.Add(box);
        return box;
    }
    void FitRows(Control group,int available){
        int count=group.Controls.Count;
        int columns=(group.Tag as string)=="columns"?Math.Clamp(available/D(242),1,Math.Max(1,count)):1;
        foreach(Control child in group.Controls){
            int max=Math.Max(1,available-child.Margin.Horizontal);
            if(child is FlowLayoutPanel row){
                if((row.Tag as string)=="option")max=Math.Max(1,available/columns-D(3));
                row.SuspendLayout();
                row.MinimumSize=new Size(max,0);
                row.MaximumSize=new Size(max,0);
                FitRows(row,Math.Max(1,max-row.Padding.Horizontal));
                row.ResumeLayout(true);
            }else if(child is ListBox){
                child.Width=max;
            }else if(child is BrowserTile){
                // A width-only MaximumSize can reset the height of a fixed-size button.
                continue;
            }else if(child is Label or ButtonBase){
                child.MaximumSize=new Size(max,0);
            }else if(child is TextBoxBase or ComboBox or NumericUpDown or Surface){
                int original=widths.GetValue(child,item=>new SizeHint(item.Width)).Width;
                child.Width=child==bridges || child==chatHistory ? max : Math.Min(original,max);
            }
        }
    }
    bool fitting;
    void FitForms(){
        if(fitting || workspace.Width<D(240))return;
        fitting=true;
        try{
            foreach(var pane in new[]{basic,advanced,browser,publisher,donate,node,security,sharing,learning}){
                pane.SuspendLayout();
                int w=workspace.ClientSize.Width-SystemInformation.VerticalScrollBarWidth-D(2);
                FitRows(pane,w);
                pane.ResumeLayout(true);
            }
        }finally{fitting=false;}
    }

    // A language change rebuilds descriptions, while reusing inputs and click handlers.
    void ResetSections(){
        foreach(Control keep in new Control[]{routePicker,importedServer,xrayLink,expectedExit,forgetXray,routeNote,languageField,language,mainCountry,curlOnion,signIn,automatic,isolate,
            torUpdates,appUpdates,translate,retry,bridgeMode,bridges,moatCountry,moatTransport,adapter,
            nodeMode,nodeNickname,nodeContact,lyrebirdPath,pickLyrebird,orPort,obfs4Port,policy,policyInfo,
            cookies,storage,fingerprint,shortcuts,onionBrowser,onionClipboard,onionShortcut,shortcutStatus,bravePolicyStatus,braveScope,braveEnable,braveUndo,braveRefresh,
            chooseOnionFolder,publishOnion,stopOnion,copyOnion,onionStatus,onionFolder,customOnionAddress,openCustomOnion})
            keep.Parent?.Controls.Remove(keep);
        foreach(var pane in new[]{basic,advanced,browser,publisher,donate,node,security,learning}){
            while(pane.Controls.Count>0)pane.Controls[0].Dispose();
        }
    }

    void BuildSettings(Button importButton,LinkLabel repository,Button standard,Button strict){
        languageField.Margin=new Padding(0,D(2),D(8),D(2));
        language.Margin=new Padding(0,D(3),0,D(2));
        AddSection(basic,T("settings"),Heading(T("ui_language")),Row(languageField,language));
        BuildRoutes();
        AddSection(basic,T("dns_system"),Note(T("dns_system_note")),curlOnion,Note(T("curl_onion_note")));
        AddSection(basic,T("startup_group"),Choices(Option(signIn,"startup_note"),
            Option(automatic,"connect_note"),Option(isolate,"isolation_note")));
        importButton.BackColor=Skin.Soft;
        if(importButton is ActionButton a){a.Symbol="\uE896";a.Padding=new Padding(D(18),3,D(11),3);}
        AddSection(basic,T("country_migration"),Row(Caption(T("country")),mainCountry),
            Note(T("save_country")),importButton,Note(T("migration_note")));
        var source=new FlowLayoutPanel{AutoSize=true,AutoSizeMode=AutoSizeMode.GrowAndShrink,
            BackColor=Skin.Control,FlowDirection=FlowDirection.TopDown,WrapContents=false,Padding=new Padding(D(9),D(6),D(9),D(5))};
        repository.Margin=Padding.Empty;
        source.Controls.AddRange(new Control[]{repository,Note(T("repo_warn"))});
        AddSection(basic,T("components_group"),Choices(Option(torUpdates,"tor_update_note"),Option(appUpdates,"app_note")),
            translate,source,retry);

        AddSection(advanced,T("bridge_mode"),Row(bridgeMode),Note(T("transport_limits")));
        AddSection(advanced,"Moat",Row(Caption(T("moat_country")),moatCountry),
            Row(Caption(T("moat_transport")),moatTransport),Note(T("moat_info")));
        AddSection(advanced,T("bridge_manual"),Note(T("bridge_info")),bridges);
        AddSection(advanced,T("physical_interface"),Row(adapter),Note(T("auto_detect")));

        AddSection(node,T("tor_node_title"),Row(nodeMode),Note(T("node_info")));
        AddSection(node,T("node_identity"),Row(Caption(T("node_nickname")),nodeNickname),
            Row(Caption(T("node_contact")),nodeContact));
        AddSection(node,T("node_ports"),Row(Caption(T("or_port")),orPort,Caption(T("obfs4_port")),obfs4Port));
        AddSection(node,T("lyrebird_path"),Row(lyrebirdPath,pickLyrebird));

        AddSection(security,T("shield_short"),Row(Caption(T("kill_switch")),policy),policyInfo);
        AddSection(security,T("profiles_group"),Row(standard,strict),Note(T("profiles_note")));
        BuildUdp();

        var unavailable=Heading(T("coming_soon"));
        unavailable.ForeColor=Skin.Amber;
        AddSection(learning,T("page_11"),unavailable,Note(T("learning_note")));
        logHeading.Text=T("logs_title");networkHeading.Text=T("network_title");
        shareHeading.Text=T("share_mode_"+shareMode);
        sessionHeading.Text=T("share_session");
    }
    Control DiagnosticFrame(Control content,Label label){
        var frame=new Surface{BackColor=Card,Frame=true,Padding=new Padding(D(13),D(10),D(13),D(12))};
        label.Dock=DockStyle.Top;
        label.AutoSize=false;
        label.Height=D(27);
        StyleHeading(label,label==logHeading?"\uE9D9":"\uE774");
        label.BackColor=Card;
        content.Dock=DockStyle.Fill;
        frame.Controls.Add(content);
        frame.Controls.Add(label);
        return frame;
    }
}
