using System.Diagnostics;
using System.Globalization;
using System.Reflection;
using Xunit;

// Discovers [Fact]/[Theory] methods by reflection and runs them xUnit-style: a fresh
// test-class instance per case, IAsyncLifetime around it, async tests awaited.
// Exit code = number of failures (capped).
var cases =
    from type in typeof(Program).Assembly.GetTypes()
    where type is { IsClass: true, IsAbstract: false, IsPublic: true }
    from method in type.GetMethods(BindingFlags.Public | BindingFlags.Instance)
    where method.GetCustomAttribute<FactAttribute>() is not null
    orderby type.Name, method.MetadataToken
    from data in method.GetCustomAttribute<TheoryAttribute>() is null
        ? [Array.Empty<object?>()]
        : method.GetCustomAttributes<InlineDataAttribute>().Select(d => d.Data)
    select (type, method, data);

int passed = 0, failed = 0;
var clock = Stopwatch.StartNew();
foreach (var (type, method, data) in cases)
{
    var name = data.Length == 0
        ? $"{type.Name}.{method.Name}"
        : $"{type.Name}.{method.Name}({string.Join(", ", data.Select(Format))})";
    try
    {
        await RunAsync(type, method, data);
        passed++;
    }
    catch (Exception ex)
    {
        failed++;
        var cause = ex is TargetInvocationException { InnerException: { } inner } ? inner : ex;
        Console.WriteLine($"FAIL {name}\n     {cause.GetType().Name}: {cause.Message.ReplaceLineEndings("\n     ")}");
    }
}

Console.WriteLine($"\nPassed: {passed}, Failed: {failed}, Total: {passed + failed} ({clock.ElapsedMilliseconds} ms)");
return Math.Min(failed, 100);

static async Task RunAsync(Type type, MethodInfo method, object?[] data)
{
    var instance = Activator.CreateInstance(type)!;
    var lifetime = instance as IAsyncLifetime;
    if (lifetime is not null)
    {
        await lifetime.InitializeAsync();
    }

    try
    {
        if (method.Invoke(instance, data) is Task task)
        {
            await task;
        }
    }
    finally
    {
        if (lifetime is not null)
        {
            await lifetime.DisposeAsync();
        }
    }
}

static string Format(object? value) => value switch
{
    null => "null",
    string s => $"\"{s}\"",
    _ => Convert.ToString(value, CultureInfo.InvariantCulture) ?? "",
};
