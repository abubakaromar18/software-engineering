// A deliberately tiny stand-in for the parts of xUnit this suite uses, so the
// real test sources compile and run where NuGet is unreachable. It is not a
// general-purpose framework: anything the suite does not use is left out.
using System.Collections;

namespace Xunit;

[AttributeUsage(AttributeTargets.Method)]
public class FactAttribute : Attribute;

[AttributeUsage(AttributeTargets.Method)]
public sealed class TheoryAttribute : FactAttribute;

[AttributeUsage(AttributeTargets.Method, AllowMultiple = true)]
public sealed class InlineDataAttribute(params object?[] data) : Attribute
{
    public object?[] Data { get; } = data;
}

/// <summary>Per-test async setup/teardown, as in xUnit.</summary>
public interface IAsyncLifetime
{
    Task InitializeAsync();

    Task DisposeAsync();
}

/// <summary>Raised by every failed assertion.</summary>
public sealed class AssertionException(string message) : Exception(message);

public static class Assert
{
    public static void True(bool condition) => Check(condition, "Expected true but was false.");

    public static void False(bool condition) => Check(!condition, "Expected false but was true.");

    public static void Null(object? value) => Check(value is null, $"Expected null but was <{Show(value)}>.");

    public static void NotNull(object? value) => Check(value is not null, "Expected a value but was null.");

    public static void Same(object? expected, object? actual) =>
        Check(ReferenceEquals(expected, actual), $"Expected the same instance as <{Show(expected)}>.");

    public static void NotSame(object? expected, object? actual) =>
        Check(!ReferenceEquals(expected, actual), "Expected different instances.");

    public static void All<T>(IEnumerable<T> collection, Action<T> inspector)
    {
        foreach (var item in collection)
        {
            inspector(item);
        }
    }

    public static void Equal<T>(T expected, T actual)
    {
        // Like xUnit, compare collections element by element rather than by reference.
        if (expected is IEnumerable e && actual is IEnumerable a && expected is not string)
        {
            Sequence(e.Cast<object?>(), a.Cast<object?>());
            return;
        }

        Check(EqualityComparer<T>.Default.Equals(expected, actual), $"Expected <{Show(expected)}> but was <{Show(actual)}>.");
    }

    public static void Equal<T>(IEnumerable<T> expected, IEnumerable<T> actual) =>
        Sequence(expected.Cast<object?>(), actual.Cast<object?>());

    public static void Contains(string expectedSubstring, string actual) =>
        Check(actual.Contains(expectedSubstring, StringComparison.Ordinal), $"Expected to find <{expectedSubstring}> in:\n{actual}");

    public static void Contains<T>(T expected, IEnumerable<T> collection) =>
        Check(collection.Contains(expected), $"Collection does not contain <{Show(expected)}>.");

    public static void StartsWith(string expectedStart, string? actual) =>
        Check(actual?.StartsWith(expectedStart, StringComparison.Ordinal) == true, $"Expected to start with <{expectedStart}> but was <{actual}>.");

    public static void Empty(IEnumerable collection) =>
        Check(!collection.GetEnumerator().MoveNext(), "Expected an empty collection.");

    public static void Empty(string value) => Check(value.Length == 0, $"Expected an empty string but was <{value}>.");

    public static T Single<T>(IEnumerable<T> collection)
    {
        var items = collection.Take(2).ToList();
        Check(items.Count == 1, $"Expected exactly one item but found {(items.Count == 0 ? "none" : "more")}.");
        return items[0];
    }

    public static T IsType<T>(object? value)
    {
        Check(value?.GetType() == typeof(T), $"Expected type {typeof(T).Name} but was {value?.GetType().Name ?? "null"}.");
        return (T)value!;
    }

    public static T Throws<T>(Action action) where T : Exception
    {
        try
        {
            action();
        }
        catch (Exception ex)
        {
            return Expect<T>(ex);
        }

        throw new AssertionException($"Expected {typeof(T).Name} but nothing was thrown.");
    }

    public static T ThrowsAny<T>(Action action) where T : Exception
    {
        try
        {
            action();
        }
        catch (T ex)
        {
            return ex;
        }
        catch (Exception ex)
        {
            throw new AssertionException($"Expected {typeof(T).Name} or a subclass but got {ex.GetType().Name}: {ex.Message}");
        }

        throw new AssertionException($"Expected {typeof(T).Name} but nothing was thrown.");
    }

    public static T ThrowsAny<T>(Func<object?> func) where T : Exception => ThrowsAny<T>(() => { func(); });

    public static T Throws<T>(Func<object?> func) where T : Exception => Throws<T>(() => { func(); });

    public static async Task<T> ThrowsAsync<T>(Func<Task> action) where T : Exception
    {
        try
        {
            await action();
        }
        catch (Exception ex)
        {
            return Expect<T>(ex);
        }

        throw new AssertionException($"Expected {typeof(T).Name} but nothing was thrown.");
    }

    private static T Expect<T>(Exception ex) where T : Exception =>
        ex.GetType() == typeof(T)
            ? (T)ex
            : throw new AssertionException($"Expected {typeof(T).Name} but got {ex.GetType().Name}: {ex.Message}");

    private static void Sequence(IEnumerable<object?> expected, IEnumerable<object?> actual)
    {
        var e = expected.ToList();
        var a = actual.ToList();
        Check(e.SequenceEqual(a), $"Sequences differ.\n  expected: [{string.Join(", ", e.Select(Show))}]\n  actual:   [{string.Join(", ", a.Select(Show))}]");
    }

    private static void Check(bool condition, string message)
    {
        if (!condition)
        {
            throw new AssertionException(message);
        }
    }

    private static string Show(object? value) => value switch
    {
        null => "null",
        string s => $"\"{s}\"",
        _ => value.ToString() ?? "",
    };
}
