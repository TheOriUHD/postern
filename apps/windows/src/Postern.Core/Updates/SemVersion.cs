using System.Globalization;

namespace Postern.Core.Updates;

/// <summary>
/// A semantic version (semver.org 2.0): MAJOR.MINOR.PATCH, an optional prerelease after "-"
/// ("0.9.1-beta.1") and optional build metadata after "+", which is ignored when comparing.
/// A leading "v" is accepted. Ordering follows semver: 0.9.0-beta.2 &lt; 0.9.0-beta.10 &lt; 0.9.0.
/// </summary>
public sealed class SemVersion : IComparable<SemVersion>, IEquatable<SemVersion>
{
    public int Major { get; }
    public int Minor { get; }
    public int Patch { get; }

    /// <summary>The prerelease identifiers ("beta", "1"), empty for a release.</summary>
    public IReadOnlyList<string> Prerelease { get; }

    public bool IsPrerelease => Prerelease.Count > 0;

    private SemVersion(int major, int minor, int patch, IReadOnlyList<string> pre)
    {
        Major = major;
        Minor = minor;
        Patch = patch;
        Prerelease = pre;
    }

    /// <summary>MAJOR.MINOR.PATCH alone, for Windows file versions (which have no prerelease).</summary>
    public string Core => $"{Major}.{Minor}.{Patch}";

    public override string ToString() => IsPrerelease ? $"{Core}-{string.Join('.', Prerelease)}" : Core;

    public static SemVersion Parse(string text) =>
        TryParse(text, out var v) ? v : throw new FormatException($"not a version: \"{text}\"");

    public static bool TryParse(string? text, out SemVersion version)
    {
        version = null!;
        if (string.IsNullOrWhiteSpace(text)) return false;
        var s = text.Trim();
        if (s.StartsWith('v') || s.StartsWith('V')) s = s[1..];
        var plus = s.IndexOf('+');
        if (plus >= 0)
        {
            if (!ValidIdentifiers(s[(plus + 1)..], numericRule: false)) return false;
            s = s[..plus];
        }
        string[] pre = [];
        var dash = s.IndexOf('-');
        if (dash >= 0)
        {
            var p = s[(dash + 1)..];
            if (!ValidIdentifiers(p, numericRule: true)) return false;
            pre = p.Split('.');
            s = s[..dash];
        }
        var parts = s.Split('.');
        if (parts.Length != 3) return false;
        if (!Number(parts[0], out var major) || !Number(parts[1], out var minor) || !Number(parts[2], out var patch)) return false;
        version = new SemVersion(major, minor, patch, pre);
        return true;
    }

    private static bool Number(string s, out int n)
    {
        n = 0;
        if (s.Length == 0 || (s.Length > 1 && s[0] == '0')) return false;
        foreach (var c in s) if (c is < '0' or > '9') return false;
        return int.TryParse(s, NumberStyles.None, CultureInfo.InvariantCulture, out n);
    }

    /// <summary>Dot-separated, non-empty [0-9A-Za-z-] identifiers; numeric prerelease ones without leading zeros.</summary>
    private static bool ValidIdentifiers(string s, bool numericRule)
    {
        if (s.Length == 0) return false;
        foreach (var id in s.Split('.'))
        {
            if (id.Length == 0) return false;
            var numeric = true;
            foreach (var c in id)
            {
                if (!(char.IsAsciiLetterOrDigit(c) || c == '-')) return false;
                if (c is < '0' or > '9') numeric = false;
            }
            if (numericRule && numeric && id.Length > 1 && id[0] == '0') return false;
        }
        return true;
    }

    public int CompareTo(SemVersion? other)
    {
        if (other is null) return 1;
        var c = Major.CompareTo(other.Major);
        if (c != 0) return c;
        c = Minor.CompareTo(other.Minor);
        if (c != 0) return c;
        c = Patch.CompareTo(other.Patch);
        if (c != 0) return c;
        // A release is newer than any of its prereleases.
        if (!IsPrerelease) return other.IsPrerelease ? 1 : 0;
        if (!other.IsPrerelease) return -1;
        for (var i = 0; i < Math.Min(Prerelease.Count, other.Prerelease.Count); i++)
        {
            var a = Prerelease[i];
            var b = other.Prerelease[i];
            var an = ulong.TryParse(a, NumberStyles.None, CultureInfo.InvariantCulture, out var ai);
            var bn = ulong.TryParse(b, NumberStyles.None, CultureInfo.InvariantCulture, out var bi);
            c = (an, bn) switch
            {
                (true, true) => ai.CompareTo(bi),
                (true, false) => -1, // numeric identifiers sort before alphanumeric ones
                (false, true) => 1,
                _ => string.CompareOrdinal(a, b),
            };
            if (c != 0) return Math.Sign(c);
        }
        return Prerelease.Count.CompareTo(other.Prerelease.Count);
    }

    public bool Equals(SemVersion? other) => other is not null && CompareTo(other) == 0;
    public override bool Equals(object? obj) => obj is SemVersion v && Equals(v);
    public override int GetHashCode() => ToString().GetHashCode(StringComparison.Ordinal);

    public static bool operator >(SemVersion a, SemVersion b) => a.CompareTo(b) > 0;
    public static bool operator <(SemVersion a, SemVersion b) => a.CompareTo(b) < 0;
    public static bool operator >=(SemVersion a, SemVersion b) => a.CompareTo(b) >= 0;
    public static bool operator <=(SemVersion a, SemVersion b) => a.CompareTo(b) <= 0;
}
