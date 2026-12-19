using System.Runtime.InteropServices;
using System.Runtime.InteropServices.ComTypes;
using Postern.Core.Desktop;

namespace Postern.App.Services.Desktop;

/// <summary>
/// Windows' own preview handlers (IPreviewHandler, the ones Explorer's preview pane uses: Word,
/// Excel, PowerPoint, Visio, text, Outlook items …) hosted in a window of Postern. Handlers usually
/// run isolated in prevhost.exe. Created, used and released on the UI thread (STA).
/// </summary>
public sealed class ShellPreview : IDisposable
{
    private const string PreviewHandlerShellEx = "{8895b1c6-b41f-4c1c-a562-0d564250836f}";
    private IPreviewHandler? _handler;
    private object? _instance;
    private IStream? _stream;

    /// <summary>The preview handler Windows has for this file's type, or null (also for types Postern never previews this way).</summary>
    public static Guid? HandlerFor(string fileName)
    {
        if (ShellPreviewRules.Extension(fileName) is not { } ext) return null;
        try
        {
            uint size = 64;
            var sb = new System.Text.StringBuilder((int)size);
            var hr = AssocQueryString(0x40 /* ASSOCF_INIT_DEFAULTTOSTAR */ | 0x20 /* ASSOCF_NOTRUNCATE */, 16 /* ASSOCSTR_SHELLEXTENSION */, ext, PreviewHandlerShellEx, sb, ref size);
            if (hr != 0) return null;
            return Guid.TryParse(sb.ToString(), out var g) ? g : null;
        }
        catch (Exception e)
        {
            Log.Info("shell preview: lookup: " + e.Message);
            return null;
        }
    }

    /// <summary>Starts the handler on <paramref name="path"/> in <paramref name="parent"/> (a child window), filling it. False when the handler refused.</summary>
    public bool Show(Guid clsid, string path, nint parent, int width, int height)
    {
        try
        {
            var type = Type.GetTypeFromCLSID(clsid, throwOnError: true)!;
            _instance = Activator.CreateInstance(type);
            if (_instance is IInitializeWithFile f) f.Initialize(path, 0 /* STGM_READ */);
            else if (_instance is IInitializeWithStream s)
            {
                var hr = SHCreateStreamOnFileEx(path, 0x20 /* STGM_SHARE_DENY_WRITE */, 0, false, 0, out var stream);
                if (hr != 0) throw new COMException("stream", hr);
                _stream = stream;
                s.Initialize(stream, 0);
            }
            else if (_instance is IInitializeWithItem it)
            {
                var iid = typeof(IShellItem).GUID;
                var hr = SHCreateItemFromParsingName(path, 0, ref iid, out var item);
                if (hr != 0) throw new COMException("item", hr);
                it.Initialize(item, 0);
            }
            else
            {
                Log.Info("shell preview: the handler takes no file");
                return false;
            }
            _handler = (IPreviewHandler)_instance;
            var r = new RECT { Left = 0, Top = 0, Right = width, Bottom = height };
            _handler.SetWindow(parent, ref r);
            _handler.DoPreview();
            Log.Info($"shell preview: showing {Path.GetExtension(path)}");
            return true;
        }
        catch (Exception e) when (e is COMException or InvalidCastException or TypeLoadException or UnauthorizedAccessException or ArgumentException or FileNotFoundException)
        {
            Log.Info($"shell preview: {Path.GetExtension(path)} failed: {e.GetType().Name} {e.Message}");
            Dispose();
            return false;
        }
    }

    public void Resize(int width, int height)
    {
        if (_handler is null) return;
        try
        {
            var r = new RECT { Left = 0, Top = 0, Right = width, Bottom = height };
            _handler.SetRect(ref r);
        }
        catch (COMException e)
        {
            Log.Info("shell preview: resize: " + e.Message);
        }
    }

    public void Dispose()
    {
        try
        {
            _handler?.Unload();
        }
        catch (COMException)
        {
            // the handler's process may be gone already
        }
        _handler = null;
        if (_instance is not null && Marshal.IsComObject(_instance)) Marshal.FinalReleaseComObject(_instance);
        _instance = null;
        if (_stream is not null && Marshal.IsComObject(_stream)) Marshal.FinalReleaseComObject(_stream);
        _stream = null;
    }

    [StructLayout(LayoutKind.Sequential)]
    private struct RECT { public int Left, Top, Right, Bottom; }

    [StructLayout(LayoutKind.Sequential)]
    private struct MSG { public nint hwnd; public int message; public nint wParam, lParam; public int time, x, y; }

    [ComImport, Guid("8895b1c6-b41f-4c1c-a562-0d564250836f"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IPreviewHandler
    {
        void SetWindow(nint hwnd, ref RECT rect);
        void SetRect(ref RECT rect);
        void DoPreview();
        void Unload();
        void SetFocus();
        void QueryFocus(out nint hwnd);
        [PreserveSig] int TranslateAccelerator(ref MSG msg);
    }

    [ComImport, Guid("b7d14566-0509-4cce-a71f-0a554233bd9b"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IInitializeWithFile
    {
        void Initialize([MarshalAs(UnmanagedType.LPWStr)] string path, uint mode);
    }

    [ComImport, Guid("b824b49d-22ac-4161-ac8a-9916e8fa3f7f"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IInitializeWithStream
    {
        void Initialize(IStream stream, uint mode);
    }

    [ComImport, Guid("7f73be3f-fb79-493c-a6c7-7ee14e245841"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IInitializeWithItem
    {
        void Initialize(IShellItem item, uint mode);
    }

    [ComImport, Guid("43826d1e-e718-42ee-bc55-a1e261c37bfe"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
    private interface IShellItem
    {
    }

    [DllImport("shlwapi.dll", CharSet = CharSet.Unicode)]
    private static extern int AssocQueryString(int flags, int str, string assoc, string? extra, System.Text.StringBuilder? output, ref uint size);

    [DllImport("shlwapi.dll", CharSet = CharSet.Unicode)]
    private static extern int SHCreateStreamOnFileEx(string file, uint mode, uint attributes, bool create, nint template, out IStream stream);

    [DllImport("shell32.dll", CharSet = CharSet.Unicode)]
    private static extern int SHCreateItemFromParsingName(string path, nint bc, ref Guid riid, out IShellItem item);
}
