using System.Runtime.InteropServices;
using Postern.Core.Desktop;
using static Postern.App.Services.Desktop.Native;
using Postern.Core.Localization;

namespace Postern.App.Services.Desktop;

/// <summary>
/// The unread count on the taskbar button and the jump list. Badges (BadgeUpdateManager) and
/// Windows.UI.StartScreen.JumpList need package identity, which this unpackaged app has not; the
/// classic shell APIs work without it: ITaskbarList3.SetOverlayIcon for the count (drawn here as a
/// small round icon) and ICustomDestinationList for the jump list tasks.
/// </summary>
public static class Taskbar
{
    private static nint _list; // ITaskbarList3*, called through its vtable
    private static nint _overlay;
    private static string _shown = "";

    /// <summary>
    /// The shell objects are apartment-threaded, so they are created and called on one STA thread of
    /// their own, away from the WinUI thread.
    /// </summary>
    private static readonly System.Collections.Concurrent.BlockingCollection<Action> Work = StartWorker();

    private static System.Collections.Concurrent.BlockingCollection<Action> StartWorker()
    {
        var q = new System.Collections.Concurrent.BlockingCollection<Action>();
        var t = new Thread(() =>
        {
            foreach (var a in q.GetConsumingEnumerable())
            {
                try { a(); }
                catch (Exception e) { Log.Info("taskbar: " + e.Message); }
            }
        }) { IsBackground = true, Name = "Postern taskbar" };
        t.SetApartmentState(ApartmentState.STA);
        t.Start();
        return q;
    }

    /// <summary>Shows <paramref name="unread"/> (nothing for 0) on the window's taskbar button. Never throws.</summary>
    public static void SetUnread(nint hwnd, int unread, Windows.UI.Color accent)
    {
        var text = DesktopRules.BadgeText(unread);
        var key = text + "|" + accent + "|" + hwnd;
        if (key == _shown) return;
        _shown = key;
        Work.Add(() =>
        {
            try
            {
                if (_list == 0) _list = CreateTaskbarList();
                if (_list == 0) return;
                var icon = text.Length == 0 ? 0 : BadgeIcon(text, accent);
                var hr = SetOverlayIcon(_list, hwnd, icon, text.Length == 0 ? "" : Loc.Format("Taskbar_UnreadCount", unread));
                if (_overlay != 0) DestroyIcon(_overlay);
                _overlay = icon;
                if (hr != 0) _shown = "";
                Log.Info($"taskbar: overlay '{text}' (hr=0x{hr:x8})");
            }
            catch (Exception e) when (e is COMException or InvalidCastException)
            {
                _shown = "";
                Log.Info("taskbar: overlay: " + e.Message);
            }
        });
    }

    /// <summary>After the taskbar button was recreated (Explorer restart, window shown again): draw it again.</summary>
    public static void Invalidate() => _shown = "";

    /// <summary>
    /// A round badge in the accent colour with the number in white, drawn with GDI at 4× and scaled
    /// down by averaging, so its edges and digits are smooth (GDI itself draws no alpha).
    /// </summary>
    private static nint BadgeIcon(string text, Windows.UI.Color accent)
    {
        const int size = 32, ss = 4, big = size * ss;
        var circle = Coverage(big, ss, (dc) =>
        {
            var brush = CreateSolidBrush(0xFFFFFF);
            var oldBrush = SelectObject(dc, brush);
            var oldPen = SelectObject(dc, GetStockObject(8)); // NULL_PEN
            Ellipse(dc, 0, 0, big + 1, big + 1);
            SelectObject(dc, oldPen);
            SelectObject(dc, oldBrush);
            DeleteObject(brush);
        });
        var glyphs = Coverage(big, ss, (dc) =>
        {
            var h = text.Length switch { 1 => (int)(big * 0.78), 2 => (int)(big * 0.64), _ => (int)(big * 0.50) };
            var font = CreateFont(-h, 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 4 /* ANTIALIASED_QUALITY */, 0, "Segoe UI");
            var old = SelectObject(dc, font);
            SetBkMode(dc, 1);
            SetTextColor(dc, 0xFFFFFF);
            var r = new RECT { Left = 0, Top = -(int)(big * 0.04), Right = big, Bottom = big - (int)(big * 0.04) };
            DrawText(dc, text, -1, ref r, 0x1 | 0x4 | 0x20); // DT_CENTER | DT_VCENTER | DT_SINGLELINE
            SelectObject(dc, old);
            DeleteObject(font);
        });

        var bmi = new BITMAPINFOHEADER { biSize = Marshal.SizeOf<BITMAPINFOHEADER>(), biWidth = size, biHeight = -size, biPlanes = 1, biBitCount = 32 };
        var color = CreateDIBSection(0, ref bmi, 0, out var bits, 0, 0);
        var px = new byte[size * size * 4];
        for (var i = 0; i < size * size; i++)
        {
            var a = circle[i];
            var t = glyphs[i];
            px[i * 4 + 0] = (byte)Math.Round(accent.B + (255 - accent.B) * t);
            px[i * 4 + 1] = (byte)Math.Round(accent.G + (255 - accent.G) * t);
            px[i * 4 + 2] = (byte)Math.Round(accent.R + (255 - accent.R) * t);
            px[i * 4 + 3] = (byte)Math.Round(255 * a);
        }
        Marshal.Copy(px, 0, bits, px.Length);
        var mask = CreateBitmap(size, size, 1, 1, new byte[size * size / 8]);
        var info = new ICONINFO { fIcon = true, hbmMask = mask, hbmColor = color };
        var icon = CreateIconIndirect(ref info);
        DeleteObject(mask);
        DeleteObject(color);
        return icon;
    }

    /// <summary>Draws white on black at <paramref name="big"/>² and returns the coverage (0..1) per pixel at big/ss.</summary>
    private static double[] Coverage(int big, int ss, Action<nint> draw)
    {
        var size = big / ss;
        var dc = CreateCompatibleDC(0);
        var bmi = new BITMAPINFOHEADER { biSize = Marshal.SizeOf<BITMAPINFOHEADER>(), biWidth = big, biHeight = -big, biPlanes = 1, biBitCount = 32 };
        var bmp = CreateDIBSection(dc, ref bmi, 0, out var bits, 0, 0);
        var old = SelectObject(dc, bmp);
        draw(dc);
        GdiFlush();
        var px = new byte[big * big * 4];
        Marshal.Copy(bits, px, 0, px.Length);
        SelectObject(dc, old);
        DeleteObject(bmp);
        DeleteDC(dc);
        var cov = new double[size * size];
        for (var y = 0; y < size; y++)
            for (var x = 0; x < size; x++)
            {
                var sum = 0;
                for (var dy = 0; dy < ss; dy++)
                    for (var dx = 0; dx < ss; dx++)
                        sum += px[((y * ss + dy) * big + x * ss + dx) * 4 + 1];
                cov[y * size + x] = sum / (255.0 * ss * ss);
            }
        return cov;
    }

    // ───────────────────────────────────────────── jump list ──

    /// <summary>
    /// The jump list: tasks "New message" and "Inbox" (they start Postern with --compose / --inbox,
    /// which the running Postern receives) and, unless App Lock is on, a "Recent" category with the
    /// conversations last opened (--thread ID). Kept by Windows per app; set at every start and when
    /// the recent ones change. Never throws.
    /// </summary>
    public static void SetJumpList(IReadOnlyList<Postern.Core.Desktop.RecentThreads.Entry>? recent = null)
    {
        var items = (recent ?? []).ToList();
        var key = string.Join("|", items.Select(e => e.Id + "\u0001" + e.Title)) + "|" + Loc.Culture.Name;
        if (key == _jumpShown) return;
        _jumpShown = key;
        Work.Add(() => SetJumpListNow(items));
    }

    private static string? _jumpShown;

    private static void SetJumpListNow(IReadOnlyList<Postern.Core.Desktop.RecentThreads.Entry> recent)
    {
        try
        {
            var exe = Environment.ProcessPath ?? Path.Combine(AppContext.BaseDirectory, "Postern.exe");
            var list = (ICustomDestinationList)new CDestinationList();
            var iid = typeof(IObjectArray).GUID;
            list.BeginList(out _, ref iid, out var removedObj);
            // Entries the user removed from the jump list must not be added again (Windows refuses the list then).
            var removed = RemovedArguments(removedObj as IObjectArray);
            if (recent.Count > 0)
            {
                var items = (IObjectCollection)new CEnumerableObjectCollection();
                var n = 0;
                foreach (var e in recent)
                {
                    var args = "--thread " + e.Id;
                    if (removed.Contains(args)) continue;
                    items.AddObject(Link(exe, args, e.Title, Loc.Get("Taskbar_RecentDesc"), 0));
                    n++;
                }
                if (n > 0) list.AppendCategory(Loc.Get("Taskbar_Recent"), (IObjectArray)items);
            }
            var tasks = (IObjectCollection)new CEnumerableObjectCollection();
            tasks.AddObject(Link(exe, "--compose", Loc.Get("Taskbar_NewMessage"), Loc.Get("Taskbar_NewMessageDesc"), 0));
            tasks.AddObject(Link(exe, "--inbox", Loc.Get("Taskbar_Inbox"), Loc.Get("Taskbar_InboxDesc"), 0));
            list.AddUserTasks((IObjectArray)tasks);
            list.CommitList();
            Log.Info($"taskbar: jump list set (New message, Inbox, {recent.Count} recent)");
        }
        catch (Exception e) when (e is COMException or InvalidCastException or ArgumentException)
        {
            _jumpShown = null;
            Log.Info("taskbar: jump list: " + e.Message);
        }
    }

    private static HashSet<string> RemovedArguments(IObjectArray? removed)
    {
        var set = new HashSet<string>(StringComparer.Ordinal);
        if (removed is null) return set;
        removed.GetCount(out var count);
        var iid = typeof(IShellLinkW).GUID;
        for (uint i = 0; i < count; i++)
        {
            removed.GetAt(i, ref iid, out var o);
            if (o is not IShellLinkW link) continue;
            var buf = Marshal.AllocCoTaskMem(2048 * 2);
            try
            {
                link.GetArguments(buf, 2048);
                if (Marshal.PtrToStringUni(buf) is { } a) set.Add(a);
            }
            finally
            {
                Marshal.FreeCoTaskMem(buf);
            }
        }
        return set;
    }

    private static IShellLinkW Link(string exe, string args, string title, string tip, int icon)
    {
        var link = (IShellLinkW)new CShellLink();
        link.SetPath(exe);
        link.SetArguments(args);
        link.SetDescription(tip);
        link.SetIconLocation(exe, icon);
        link.SetWorkingDirectory(Path.GetDirectoryName(exe)!);
        var store = (IPropertyStore)link;
        var key = new PropertyKey(new Guid("F29F85E0-4FF9-1068-AB91-08002B27B3D9"), 2); // PKEY_Title
        var pv = new PropVariant { vt = 31 /* VT_LPWSTR */, pointer = Marshal.StringToCoTaskMemUni(title) };
        try
        {
            store.SetValue(ref key, ref pv);
            store.Commit();
        }
        finally
        {
            Marshal.FreeCoTaskMem(pv.pointer);
        }
        return link;
    }

    private static readonly Guid ClsidTaskbarList = new("56FDF344-FD6D-11d0-958A-006097C9A090");
    private static readonly Guid IidTaskbarList3 = new("ea1afb91-9e28-4b86-90e9-9e9f8a5eefaf");

    [UnmanagedFunctionPointer(CallingConvention.StdCall)]
    private delegate int HrInitFn(nint self);

    [UnmanagedFunctionPointer(CallingConvention.StdCall, CharSet = CharSet.Unicode)]
    private delegate int SetOverlayIconFn(nint self, nint hwnd, nint icon, string description);

    /// <summary>The taskbar object (ITaskbarList3), created with CoCreateInstance and used through its vtable.</summary>
    private static nint CreateTaskbarList()
    {
        var clsid = ClsidTaskbarList;
        var iid = IidTaskbarList3;
        var hr = CoCreateInstance(ref clsid, 0, 1 /* CLSCTX_INPROC_SERVER */, ref iid, out var p);
        if (hr != 0 || p == 0)
        {
            Log.Info($"taskbar: no taskbar list (hr=0x{hr:x8})");
            return 0;
        }
        hr = Slot<HrInitFn>(p, 3)(p);
        if (hr != 0)
        {
            Log.Info($"taskbar: HrInit failed (hr=0x{hr:x8})");
            Marshal.Release(p);
            return 0;
        }
        return p;
    }

    private static int SetOverlayIcon(nint list, nint hwnd, nint icon, string description) =>
        Slot<SetOverlayIconFn>(list, 18)(list, hwnd, icon, description);

    private static T Slot<T>(nint obj, int index) where T : Delegate
    {
        var vtable = Marshal.ReadIntPtr(obj);
        return Marshal.GetDelegateForFunctionPointer<T>(Marshal.ReadIntPtr(vtable, index * nint.Size));
    }

    [DllImport("ole32.dll")]
    private static extern int CoCreateInstance(ref Guid clsid, nint outer, uint context, ref Guid iid, out nint obj);

    // ───────────────────────────────────────────── COM ──

    [ComImport, Guid("77f10cf0-3db5-4966-b520-b7c54fd35ed6")]
    private class CDestinationList { }

    [ComImport, Guid("2d3468c1-36a7-43b6-ac24-d3f02fd9607a")]
    private class CEnumerableObjectCollection { }

    [ComImport, Guid("00021401-0000-0000-C000-000000000046")]
    private class CShellLink { }

    [ComImport, Guid("6332debf-87b5-4670-90c0-5e57b408a49e"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface ICustomDestinationList
    {
        void SetAppID([MarshalAs(UnmanagedType.LPWStr)] string id);
        void BeginList(out uint minSlots, ref Guid riid, [MarshalAs(UnmanagedType.Interface)] out object removed);
        void AppendCategory([MarshalAs(UnmanagedType.LPWStr)] string category, [MarshalAs(UnmanagedType.Interface)] IObjectArray items);
        void AppendKnownCategory(int category);
        void AddUserTasks([MarshalAs(UnmanagedType.Interface)] IObjectArray tasks);
        void CommitList();
        void GetRemovedDestinations(ref Guid riid, [MarshalAs(UnmanagedType.Interface)] out object removed);
        void DeleteList([MarshalAs(UnmanagedType.LPWStr)] string? id);
        void AbortList();
    }

    [ComImport, Guid("92CA9DCD-5622-4bba-A805-5E9F541BD8C9"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IObjectArray
    {
        void GetCount(out uint count);
        void GetAt(uint index, ref Guid riid, [MarshalAs(UnmanagedType.Interface)] out object obj);
    }

    [ComImport, Guid("5632b1a4-e38a-400a-928a-d4cd63230295"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IObjectCollection
    {
        void GetCount(out uint count);
        void GetAt(uint index, ref Guid riid, [MarshalAs(UnmanagedType.Interface)] out object obj);
        void AddObject([MarshalAs(UnmanagedType.Interface)] object obj);
        void AddFromArray([MarshalAs(UnmanagedType.Interface)] IObjectArray source);
        void RemoveObjectAt(uint index);
        void Clear();
    }

    [ComImport, Guid("000214F9-0000-0000-C000-000000000046"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IShellLinkW
    {
        void GetPath(nint file, int max, nint fd, uint flags);
        void GetIDList(out nint pidl);
        void SetIDList(nint pidl);
        void GetDescription(nint name, int max);
        void SetDescription([MarshalAs(UnmanagedType.LPWStr)] string name);
        void GetWorkingDirectory(nint dir, int max);
        void SetWorkingDirectory([MarshalAs(UnmanagedType.LPWStr)] string dir);
        void GetArguments(nint args, int max);
        void SetArguments([MarshalAs(UnmanagedType.LPWStr)] string args);
        void GetHotkey(out short key);
        void SetHotkey(short key);
        void GetShowCmd(out int cmd);
        void SetShowCmd(int cmd);
        void GetIconLocation(nint path, int max, out int icon);
        void SetIconLocation([MarshalAs(UnmanagedType.LPWStr)] string path, int icon);
        void SetRelativePath([MarshalAs(UnmanagedType.LPWStr)] string path, uint reserved);
        void Resolve(nint hwnd, uint flags);
        void SetPath([MarshalAs(UnmanagedType.LPWStr)] string file);
    }

    [StructLayout(LayoutKind.Sequential, Pack = 4)]
    private struct PropertyKey(Guid fmtid, uint pid)
    {
        public Guid fmtid = fmtid;
        public uint pid = pid;
    }

    [StructLayout(LayoutKind.Explicit)]
    private struct PropVariant
    {
        [FieldOffset(0)] public ushort vt;
        [FieldOffset(8)] public nint pointer;
        [FieldOffset(16)] public nint pad;
    }

    [ComImport, Guid("886d8eeb-8cf2-4446-8d02-cdba1dbdcf99"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IPropertyStore
    {
        void GetCount(out uint count);
        void GetAt(uint index, out PropertyKey key);
        void GetValue(ref PropertyKey key, out PropVariant pv);
        void SetValue(ref PropertyKey key, ref PropVariant pv);
        void Commit();
    }
}
