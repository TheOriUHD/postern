using System.Runtime.InteropServices.WindowsRuntime;
using Postern.App.Services;
using Postern.Core.Api;
using Postern.Core.Compose;
using Postern.Core.Localization;
using Postern.Core.Models;
using Windows.Graphics.Imaging;
using Windows.Storage.Streams;

namespace Postern.App.Views.Settings;

/// <summary>
/// Getting a picture from this computer into a signature: pick it, turn anything the Hub doesn't
/// take (BMP, WebP, HEIC, TIFF…) into PNG with the Windows imaging codecs, upload it with
/// signature=picture|handwriting, and build the &lt;img&gt; paragraph from the answer.
/// </summary>
internal static class SignaturePictureFiles
{
    /// <summary>Larger files are refused before they are read; the Hub scales pictures down anyway.</summary>
    public const long MaxFileBytes = 20 * 1024 * 1024;

    /// <summary>The Windows file dialog for pictures; null when cancelled.</summary>
    public static async Task<string?> PickAsync(nint hwnd)
    {
        var paths = await Services.Desktop.Pickers.OpenAsync(hwnd, multiple: false, SignaturePictures.PickerTypes, pictures: true);
        return paths.Count > 0 ? paths[0] : null;
    }

    /// <summary>Reads the file and uploads it; the answer is the paragraph to insert. Throws with a sentence for the person.</summary>
    public static async Task<string> UploadFileAsync(PosternApiClient api, string path, SignaturePictureKind kind)
    {
        var info = new FileInfo(path);
        if (!info.Exists) throw new InvalidOperationException(Loc.Get("SignaturePicture_FileGone"));
        if (info.Length > MaxFileBytes) throw new InvalidOperationException(Loc.Get("SignaturePicture_FileTooLarge"));
        var data = await File.ReadAllBytesAsync(path);
        return await UploadBytesAsync(api, data, info.Name, kind);
    }

    /// <summary>Uploads picture bytes (pasted, dropped or read from a file).</summary>
    public static async Task<string> UploadBytesAsync(PosternApiClient api, byte[] data, string fileName, SignaturePictureKind kind)
    {
        if (data.Length == 0) throw new InvalidOperationException(Loc.Get("SignaturePicture_Empty"));
        if (data.Length > MaxFileBytes) throw new InvalidOperationException(Loc.Get("SignaturePicture_FileTooLarge"));
        var type = SignaturePictures.SniffContentType(data);
        var name = fileName;
        if (type is not ("image/png" or "image/jpeg" or "image/gif"))
        {
            data = await ToPngAsync(data);
            type = "image/png";
            name = SignaturePictures.PngName(fileName);
        }
        using var stream = new MemoryStream(data);
        var up = await api.UploadSignaturePictureAsync(stream, name, type, kind);
        return SignaturePictures.ImgTag(up, Alt(kind, fileName));
    }

    /// <summary>Uploads a drawing (already a PNG) as handwriting.</summary>
    public static async Task<string> UploadDrawingAsync(PosternApiClient api, byte[] png)
    {
        using var stream = new MemoryStream(png);
        var up = await api.UploadSignaturePictureAsync(stream, "signature.png", "image/png", SignaturePictureKind.Handwriting);
        return SignaturePictures.ImgTag(up, Alt(SignaturePictureKind.Handwriting, null));
    }

    /// <summary>Any picture Windows can read, as PNG (EXIF rotation applied, colours in sRGB).</summary>
    public static async Task<byte[]> ToPngAsync(byte[] data)
    {
        try
        {
            using var input = new InMemoryRandomAccessStream();
            await input.WriteAsync(data.AsBuffer());
            input.Seek(0);
            var decoder = await BitmapDecoder.CreateAsync(input);
            using var bitmap = await decoder.GetSoftwareBitmapAsync(BitmapPixelFormat.Bgra8, BitmapAlphaMode.Straight, new BitmapTransform(),
                ExifOrientationMode.RespectExifOrientation, ColorManagementMode.ColorManageToSRgb);
            using var output = new InMemoryRandomAccessStream();
            var encoder = await BitmapEncoder.CreateAsync(BitmapEncoder.PngEncoderId, output);
            encoder.SetSoftwareBitmap(bitmap);
            await encoder.FlushAsync();
            output.Seek(0);
            using var ms = new MemoryStream();
            await output.AsStreamForRead().CopyToAsync(ms);
            return ms.ToArray();
        }
        catch (Exception e) when (e is not OutOfMemoryException)
        {
            Log.Info("signature picture: can't convert: " + e.Message);
            throw new InvalidOperationException(Loc.Get("SignaturePicture_CantRead"), e);
        }
    }

    private static string Alt(SignaturePictureKind kind, string? fileName)
    {
        var alt = SignaturePictures.AltText(kind, fileName, Loc.Get("SignaturePicture_HandwritingAlt"));
        return kind == SignaturePictureKind.Picture && string.IsNullOrWhiteSpace(Path.GetFileNameWithoutExtension(fileName ?? "")) ? Loc.Get("SignaturePicture_DefaultAlt") : alt;
    }

    /// <summary>The sentence for a failed upload.</summary>
    public static string ErrorText(Exception e) => e switch
    {
        InvalidOperationException { InnerException: null or not PosternApiException } => e.Message,
        PosternApiException { Status: System.Net.HttpStatusCode.RequestEntityTooLarge } => Loc.Get("SignaturePicture_TooLarge"),
        PosternApiException { Status: System.Net.HttpStatusCode.BadRequest } a when a.Message.Contains("signature is empty", StringComparison.OrdinalIgnoreCase) => Loc.Get("SignaturePad_Empty"),
        PosternApiException { Status: System.Net.HttpStatusCode.BadRequest } a when a.Message.Length > 0 => a.Message.TrimEnd('.') + ".",
        _ => Postern.Core.Settings.SettingsText.ErrorText(e),
    };
}
