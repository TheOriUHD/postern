using System.Reflection;
using System.Text.Json;

namespace Postern.Core.Tests;

/// <summary>
/// The fixtures are JSON captured from a real device engine and Hub (`postern-hub engine`
/// against a dev Hub with devmail's fake mail); tokens are replaced. See the README for how
/// to capture them again after protocol changes.
/// </summary>
internal static class Fixture
{
    public static string Path(string name) => System.IO.Path.Combine(AppContext.BaseDirectory, "Fixtures", name);

    public static string Text(string name) => File.ReadAllText(Path(name));

    public static byte[] Bytes(string name) => File.ReadAllBytes(Path(name));

    public static T Decode<T>(string name, System.Text.Json.Serialization.Metadata.JsonTypeInfo<T> type) =>
        JsonSerializer.Deserialize(Bytes(name), type) ?? throw new InvalidOperationException("null: " + name);

    /// <summary>
    /// Fails when the JSON has a property the C# model does not declare (recursively into
    /// nested models and lists of models). This catches protocol drift: a field the engine
    /// sends that the app silently drops. Dictionaries and JsonElement values are not walked.
    /// </summary>
    public static void AssertModelCovers(JsonElement json, Type type, string path = "$")
    {
        if (json.ValueKind != JsonValueKind.Object) return;
        var props = type.GetProperties(BindingFlags.Public | BindingFlags.Instance)
            .ToDictionary(p => JsonNamingPolicy.CamelCase.ConvertName(p.Name), p => p);
        var missing = new List<string>();
        foreach (var jp in json.EnumerateObject())
        {
            if (!props.TryGetValue(jp.Name, out var prop))
            {
                missing.Add(path + "." + jp.Name);
                continue;
            }
            var t = Nullable.GetUnderlyingType(prop.PropertyType) ?? prop.PropertyType;
            if (IsModel(t))
            {
                AssertModelCovers(jp.Value, t, path + "." + jp.Name);
            }
            else if (t.IsGenericType && t.GetGenericTypeDefinition() == typeof(List<>) && IsModel(t.GetGenericArguments()[0]) && jp.Value.ValueKind == JsonValueKind.Array)
            {
                var i = 0;
                foreach (var el in jp.Value.EnumerateArray()) AssertModelCovers(el, t.GetGenericArguments()[0], $"{path}.{jp.Name}[{i++}]");
            }
        }
        Assert.True(missing.Count == 0, $"{type.Name} does not declare: {string.Join(", ", missing)}");
    }

    private static bool IsModel(Type t) => t.Namespace == "Postern.Core.Models" && t.IsClass && t != typeof(string);
}
