using System.Collections;
using System.Reflection;
using Shop.Domain;

namespace Shop.Persistence.InMemory;

/// <summary>
/// Deep-copies entities so the store and each unit of work hold separate objects, the way a
/// database and an ORM's materialised entities are separate. Without this, a change made in
/// an uncommitted unit of work would leak straight into the "database".
/// </summary>
/// <remarks>
/// Reflection keeps the domain free of persistence concerns (no Clone methods, no public
/// setters). It supports what the domain uses — value types, strings and lists of child
/// objects — and fails loudly on anything else, so a new kind of field can't be shared by
/// accident.
/// </remarks>
internal static class EntityCloner
{
    private static readonly MethodInfo MemberwiseCloneMethod =
        typeof(object).GetMethod("MemberwiseClone", BindingFlags.Instance | BindingFlags.NonPublic)!;

    public static T Clone<T>(T entity)
        where T : Entity => (T)CloneObject(entity);

    private static object CloneObject(object source)
    {
        var copy = MemberwiseCloneMethod.Invoke(source, null)!;
        for (var type = source.GetType(); type is not null && type != typeof(object); type = type.BaseType)
        {
            const BindingFlags fields = BindingFlags.Instance | BindingFlags.Public | BindingFlags.NonPublic | BindingFlags.DeclaredOnly;
            foreach (var field in type.GetFields(fields))
            {
                var value = field.GetValue(source);
                if (value is null || IsImmutable(value))
                {
                    continue;
                }

                field.SetValue(copy, value is IList list ? CloneList(list) : throw Unsupported(field));
            }
        }

        return copy;
    }

    private static IList CloneList(IList source)
    {
        var copy = (IList)Activator.CreateInstance(source.GetType())!;
        foreach (var item in source)
        {
            copy.Add(item is null || IsImmutable(item) ? item : CloneObject(item));
        }

        return copy;
    }

    private static bool IsImmutable(object value) => value is string || value.GetType().IsValueType;

    private static NotSupportedException Unsupported(FieldInfo field) =>
        new($"{field.DeclaringType?.Name}.{field.Name} ({field.FieldType.Name}) cannot be cloned; extend {nameof(EntityCloner)}.");
}
