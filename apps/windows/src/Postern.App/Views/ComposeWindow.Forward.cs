using System.Text.Json.Nodes;

namespace Postern.App.Views;

/// <summary>
/// A new message that starts with files already uploaded (POST /uploads): the attachment list's
/// "Forward" opens one with the file attached and the subject "Fwd: &lt;file&gt;".
/// </summary>
public sealed partial class ComposeWindow
{
    private void AddRequestUploads()
    {
        if (_req.Uploads is not { Count: > 0 } uploads) return;
        foreach (var u in uploads)
        {
            var id = (string?)u["id"] ?? "";
            if (id.Length == 0 || _attachments.Any(a => a.Id == id)) continue;
            _attachments.Add(new Upload(id, (string?)u["filename"] ?? "", (string?)u["contentType"] ?? "application/octet-stream", (long?)u["size"] ?? 0, null));
        }
        RebuildAttachments();
        // Saved as a draft like any change, once the window has finished loading.
        _root.DispatcherQueue.TryEnqueue(() => Touch("attachments"));
    }
}
