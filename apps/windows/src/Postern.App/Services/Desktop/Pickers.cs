using Microsoft.UI;
using Microsoft.Windows.Storage.Pickers;

namespace Postern.App.Services.Desktop;

/// <summary>
/// File and folder dialogs through the Windows App SDK pickers (Microsoft.Windows.Storage.Pickers),
/// which return paths and work in an unpackaged app, also when it runs elevated. The older
/// Windows.Storage.Pickers show their dialog there but then fail with an empty error.
/// </summary>
public static class Pickers
{
    private static WindowId Id(nint hwnd) => Win32Interop.GetWindowIdFromWindow(hwnd);

    /// <summary>A folder to save into, or null when cancelled.</summary>
    public static async Task<string?> FolderAsync(nint hwnd)
    {
        var p = new FolderPicker(Id(hwnd)) { SuggestedStartLocation = PickerLocationId.Downloads };
        var r = await p.PickSingleFolderAsync();
        return string.IsNullOrEmpty(r?.Path) ? null : r.Path;
    }

    /// <summary>Where to save a file of type <paramref name="ext"/> (".pdf"), or null when cancelled.</summary>
    public static async Task<string?> SaveAsync(nint hwnd, string suggestedName, string typeLabel, string ext)
    {
        var p = new FileSavePicker(Id(hwnd))
        {
            SuggestedFileName = suggestedName,
            DefaultFileExtension = ext,
            SuggestedStartLocation = PickerLocationId.Downloads,
        };
        p.FileTypeChoices.Add(typeLabel, [ext]);
        var r = await p.PickSaveFileAsync();
        return string.IsNullOrEmpty(r?.Path) ? null : r.Path;
    }

    /// <summary>Files to open (any type, or the given extensions); empty when cancelled.</summary>
    public static async Task<IReadOnlyList<string>> OpenAsync(nint hwnd, bool multiple, IEnumerable<string>? types = null, bool pictures = false)
    {
        var p = new FileOpenPicker(Id(hwnd))
        {
            ViewMode = pictures ? PickerViewMode.Thumbnail : PickerViewMode.List,
            SuggestedStartLocation = pictures ? PickerLocationId.PicturesLibrary : PickerLocationId.DocumentsLibrary,
        };
        foreach (var t in types ?? ["*"]) p.FileTypeFilter.Add(t);
        if (multiple)
        {
            var many = await p.PickMultipleFilesAsync();
            return many is null ? [] : many.Select(f => f.Path).Where(x => !string.IsNullOrEmpty(x)).ToList();
        }
        var one = await p.PickSingleFileAsync();
        return string.IsNullOrEmpty(one?.Path) ? [] : [one.Path];
    }
}
