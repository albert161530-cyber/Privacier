namespace TorSystemController;

// Exercise the actual WinForms message handlers without showing the dashboard,
// entering the network session or relying on an interactive desktop.
internal static class ThemePaintChecks
{
    internal static void Run(bool startupOnly)
    {
        using var host = new Form { ShowInTaskbar = false, BackColor = Skin.Card };
        CheckArtwork();
        var searchInput = new ThemeTextBox { PlaceholderText = "Search" };
        using var search = new SearchField(searchInput);
        host.Controls.Add(search);
        var picker = new ThemeComboBox { Width = 245, DropDownStyle = ComboBoxStyle.DropDownList };
        var editable = new ThemeComboBox { Width = 245, DropDownStyle = ComboBoxStyle.DropDown };
        var field = new ThemeTextBox { Width = 245, PlaceholderText = "Search" };
        var locked = new ThemeTextBox { Width = 245, Enabled = false, UseSystemPasswordChar = true, Text = "test" };
        Control[] controls = { picker, editable, field, locked };
        host.Controls.AddRange(controls);
        picker.Items.Add(new CountryChoice("ES", "España"));
        picker.Items.Add("Automatic");
        editable.Items.Add("localhost");
        editable.SelectedIndex = 0;
        _ = host.Handle;

        foreach (var direction in new[] { RightToLeft.No, RightToLeft.Yes })
        {
            host.RightToLeft = direction;
            search.RightToLeft = direction;
            foreach (var width in new[] { 155, 320, 360 })
            {
                search.Size = new Size(search.D(width),search.D(29));
                search.PerformLayout();
                Rectangle icon = search.IconBounds;
                int gap = direction == RightToLeft.Yes ? icon.Left - searchInput.Right : searchInput.Left - icon.Right;
                if (gap < search.D(6) || icon.Top < 2 ||
                    !search.ClientRectangle.Contains(icon) || !search.ClientRectangle.Contains(searchInput.Bounds))
                    throw new InvalidOperationException("Search icon overlaps the border or the edit area");
            }
            for (int i = 0; i < (startupOnly ? 2 : 12); i++)
            {
                picker.SelectedIndex = i % 2;
                picker.Enabled = editable.Enabled = i % 2 == 0;
                foreach (var control in controls)
                {
                    _ = control.Handle;
                    control.Invalidate();
                    Dispatch(control, ThemePaint.WM_PAINT, IntPtr.Zero, 0);
                }
            }
            foreach (var control in controls) CheckPrint(control);
        }
    }

    // Inspect the embedded artwork as actually rendered, including alpha.
    // The last cell is the app shield. The other 48 belong to the directory.
    static void CheckArtwork()
    {
        using var image = new Bitmap(40, 40);
        for (int id = 0; id < 49; id++)
        {
            using (var g = Graphics.FromImage(image))
            {
                g.Clear(Color.Transparent);
                Skin.Logo(g, id, new Rectangle(0, 0, image.Width, image.Height));
            }
            int visible = 0;
            for (int y = 0; y < image.Height; y += 2)
                for (int x = 0; x < image.Width; x += 2)
                    if (image.GetPixel(x, y).A >= 128) visible++;
            if (visible < 35) throw new InvalidDataException($"Invisible directory artwork at index {id}");
        }
    }

    static void Dispatch(Control control, int message, IntPtr target, int flags)
    {
        var request = Message.Create(control.Handle, message, target, (IntPtr)flags);
        // A direct call lets the test report painting exceptions instead of
        // having the Windows callback open a modal error dialog.
        control.WindowTarget.OnMessage(ref request);
        if (request.WParam != target)
            throw new InvalidOperationException(control.GetType().Name + " changed the caller's paint target");
    }

    static void CheckPrint(Control control)
    {
        using var image = new Bitmap(control.Width, control.Height);
        using var graphics = Graphics.FromImage(image);
        IntPtr target = graphics.GetHdc();
        try
        {
            Dispatch(control, ThemePaint.WM_PRINTCLIENT, target, ThemePaint.PRF_CLIENT);
        }
        finally
        {
            graphics.ReleaseHdc(target);
        }
    }
}
