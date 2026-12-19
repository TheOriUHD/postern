namespace Postern.Core.Desktop;

/// <summary>
/// Marks a saved or opened mail attachment as coming from the internet (the Zone.Identifier
/// stream Edge and Outlook write), so SmartScreen, Office Protected View and the "this file came
/// from another computer" prompt apply to it as they do to a downloaded file.
/// </summary>
public static class MarkOfTheWeb
{
    /// <summary>The stream's text: the Internet zone (3).</summary>
    public static string Content(string? hostUrl = null)
    {
        var s = "[ZoneTransfer]\r\nZoneId=3\r\n";
        if (!string.IsNullOrEmpty(hostUrl)) s += "HostUrl=" + hostUrl + "\r\n";
        return s;
    }

    /// <summary>Writes the mark next to the file. Does nothing off Windows or on drives without streams (FAT, some network shares); returns whether it was written.</summary>
    public static bool Apply(string path, string? hostUrl = null)
    {
        if (!OperatingSystem.IsWindows()) return false;
        try
        {
            File.WriteAllText(path + ":Zone.Identifier", Content(hostUrl));
            return true;
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException or NotSupportedException or ArgumentException)
        {
            return false;
        }
    }
}
