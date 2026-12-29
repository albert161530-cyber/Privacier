namespace TorSystemController;

internal sealed class ProfileInput : ThemeTextBox
{
    internal Action? PasteProfile;
    protected override void WndProc(ref Message m){
        if(m.Msg==0x0302 && PasteProfile!=null){PasteProfile();return;} // WM_PASTE, including context menu
        base.WndProc(ref m);
    }
    protected override bool ProcessCmdKey(ref Message m, Keys keys){
        if((keys==(Keys.Control|Keys.V) || keys==(Keys.Shift|Keys.Insert)) && PasteProfile!=null){
            PasteProfile();return true;
        }
        return base.ProcessCmdKey(ref m,keys);
    }
}

internal sealed partial class Dashboard
{
    readonly Label importedServer=LabelFor("");
    Control ImportButtons(){
        var paste=ButtonFor(T("hid_paste"));
        var file=ButtonFor(T("hid_file"));
        var fetch=ButtonFor(T("hid_fetch"));
        foreach(var (button,glyph) in new[]{(paste,"\uE77F"),(file,"\uE8E5"),(fetch,"\uE71B")}){
            if(button is ActionButton action){action.Symbol=glyph;action.Padding=new Padding(D(19),3,D(11),3);}
        }
        paste.Click+=(_,_)=>ImportProfile("paste");
        file.Click+=(_,_)=>ImportProfile("file");
        fetch.Click+=(_,_)=>ImportProfile("url");
        return Row(paste,file,fetch);
    }

    void ImportProfile(string source){
        if(!save.Enabled || active || sealedNetwork || closing || busy)return;
        try{
            string input="";
            string? path=null;
            Uri? remote=null;
            if(source=="file"){
                using var picker=new OpenFileDialog{
                    Title=T("profile_import_title"),Filter=T("server_profile")+" (*.json, *.txt)|*.json;*.txt|*.*|*.*",
                    CheckFileExists=true,Multiselect=false,RestoreDirectory=true
                };
                typeof(OpenFileDialog).GetProperty("AddToRecent")?.SetValue(picker,false);
                if(picker.ShowDialog(this)!=DialogResult.OK)return;
                path=picker.FileName;
                if(new FileInfo(path).Length>ProfileImporter.MaxBytes)throw new InvalidDataException();
            }else{
                input=source=="paste"?Clipboard.GetText().Trim():xrayLink.Text.Trim();
                bool single=!input.Contains('\n') && !input.Contains('\r');
                if(single && (input.StartsWith("warp://",StringComparison.OrdinalIgnoreCase) ||
                    input.StartsWith("wireguard://",StringComparison.OrdinalIgnoreCase))){
                    MessageBox.Show(this,T("hid_warp"),T("profile_import_title"));return;
                }
                if(source=="url" || single && (input.StartsWith("https://",StringComparison.OrdinalIgnoreCase) ||
                    input.StartsWith("hiddify://",StringComparison.OrdinalIgnoreCase))){
                    remote=ProfileImporter.Subscription(input);
                    if(remote==null){MessageBox.Show(this,T("hid_url"),T("profile_import_title"));return;}
                    if(MessageBox.Show(this,T("hid_disclosure")+"\n\n"+remote.IdnHost+":"+remote.Port,
                        T("profile_import_title"),MessageBoxButtons.YesNo,MessageBoxIcon.Warning,MessageBoxDefaultButton.Button2)!=DialogResult.Yes)return;
                }
            }
            if(!save.Enabled || active || sealedNetwork || closing || busy)return;
            ProfileImporter.Entry? selected=PickServer(input,path,remote);
            if(selected==null || !save.Enabled || active || sealedNetwork || closing || busy)return;
            forgetXray.Checked=false;
            expectedExit.Clear();
            if(selected.Index<0){
                xrayLink.Clear();
                pendingGroup=selected.Link;
                xrayLink.PlaceholderText=selected.Label;
            }else{
                pendingGroup="";
                xrayLink.Text=selected.Link;
            }
            importedServer.Text=selected.Label;
            importedServer.Visible=true;
            if(ChosenRoute=="tor")routePicker.Focus();
        }catch(Exception){
            MessageBox.Show(this,T("hid_error"),T("profile_import_title"),MessageBoxButtons.OK,MessageBoxIcon.Warning);
        }
    }

    ProfileImporter.Entry? PickServer(string input,string? path,Uri? remote){
        using var dialog=new Form{
            Text=T("profile_import_title"),StartPosition=FormStartPosition.CenterParent,ShowInTaskbar=false,
            MinimizeBox=false,BackColor=Skin.Ink,ForeColor=Skin.Text,Font=Font,
            ClientSize=new Size(D(680),D(440)),MinimumSize=new Size(D(460),D(315))
        };
        dialog.HandleCreated+=(_,_)=>Skin.DarkFrame(dialog.Handle);
        using var stop=new CancellationTokenSource(TimeSpan.FromSeconds(25));
        var layout=new TableLayoutPanel{Dock=DockStyle.Fill,Padding=new Padding(D(16)),ColumnCount=1,RowCount=5};
        layout.ColumnStyles.Add(new ColumnStyle(SizeType.Percent,100));
        foreach(int n in new[]{0,1,2,3,4})layout.RowStyles.Add(n==2?
            new RowStyle(SizeType.Percent,100):new RowStyle(SizeType.AutoSize));
        var summary=Heading(T("hid_loading"));
        var filter=new ThemeTextBox{PlaceholderText=T("hid_filter"),AccessibleName=T("hid_filter"),Enabled=false,MaxLength=100};
        var list=new ThemeListBox{
            Dock=DockStyle.Fill,IntegralHeight=false,HorizontalScrollbar=true,BackColor=Skin.Card,
            ForeColor=Skin.Text,BorderStyle=BorderStyle.FixedSingle,AccessibleName=T("profile_import_title")
        };
        var hint=Note(T("hid_hint"));
        var accept=ButtonFor(T("hid_use"),true);
        var cancel=ButtonFor(T("hid_cancel"));
        accept.Enabled=false;
        accept.DialogResult=DialogResult.OK;
        cancel.DialogResult=DialogResult.Cancel;
        dialog.AcceptButton=accept;
        dialog.CancelButton=cancel;
        layout.Controls.Add(summary,0,0);
        var search=new EditFrame(filter){Dock=DockStyle.Fill};
        layout.Controls.Add(search,0,1);
        layout.Controls.Add(list,0,2);
        layout.Controls.Add(hint,0,3);
        layout.Controls.Add(Row(accept,cancel),0,4);
        dialog.Controls.Add(layout);
        void ResizeText(){
            summary.MaximumSize=hint.MaximumSize=new Size(Math.Max(D(180),dialog.ClientSize.Width-D(52)),0);
        }
        ResizeText();
        dialog.Resize+=(_,_)=>ResizeText();
        Skin.Style(dialog);
        ProfileImporter.Catalog? catalog=null;
        ProfileImporter.Entry? automatic=null;
        void RefreshList(){
            if(catalog==null)return;
            string query=filter.Text.Trim();
            list.BeginUpdate();
            try{
                list.Items.Clear();
                bool auto=query=="" && automatic?.Index==-1;
                if(auto)list.Items.Add(automatic!);
                foreach(var entry in catalog.Entries)
                    if(entry.Matches(query))list.Items.Add(entry);
                list.FitContent();
                list.SelectedIndex=query=="" || list.Items.Count==1?0:-1;
                accept.Enabled=list.SelectedItem!=null;
                summary.Text=$"{T("hid_matches")} {list.Items.Count-(auto?1:0)} / {catalog.Entries.Count}    ·    {T("hid_skipped")} {catalog.Count-catalog.Entries.Count}";
            }finally{list.EndUpdate();}
        }
        filter.TextChanged+=(_,_)=>RefreshList();
        list.SelectedIndexChanged+=(_,_)=>accept.Enabled=list.SelectedItem!=null;
        list.DoubleClick+=(_,_)=>{if(accept.Enabled)accept.PerformClick();};
        dialog.FormClosing+=(_,_)=>stop.Cancel();
        var token=stop.Token;
        dialog.Shown+=async (_,_)=>{
            try{
                string content=input;
                if(remote!=null)content=await ProfileImporter.Download(remote,token);
                if(path!=null){
                    using var file=new FileStream(path,FileMode.Open,FileAccess.Read,FileShare.Read,32768,true);
                    content=await ProfileImporter.ReadLimited(file,token);
                }
                var result=await Task.Run(()=>ProfileImporter.Parse(content),token);
                token.ThrowIfCancellationRequested();
                if(dialog.IsDisposed || !dialog.Visible)return;
                if(result.Entries.Count==0){
                    summary.Text=T("hid_none");
                    summary.ForeColor=Skin.Amber;
                    return;
                }
                automatic=ProfileImporter.Automatic(result);
                if(automatic==null){summary.Text=T("hid_error");return;}
                if(automatic.Index==-1)
                    automatic=automatic with { Label=T("exit_auto")+"   ·   "+automatic.Label.Split('·')[^1].Trim() };
                catalog=result;
                RefreshList();
                filter.Enabled=true;
                filter.Focus();
            }catch(Exception){
                if(dialog.IsDisposed || !dialog.Visible)return;
                summary.Text=T(remote==null?"hid_error":"hid_fetch_error");
                summary.ForeColor=Skin.Amber;
            }
        };
        return dialog.ShowDialog(this)==DialogResult.OK?list.SelectedItem as ProfileImporter.Entry:null;
    }
}
