namespace Shop.Domain;

/// <summary>
/// Base class for aggregate roots: a client-generated identity plus an optimistic
/// concurrency token.
/// </summary>
/// <remarks>
/// The domain bumps <see cref="Version"/> on every state change. Persistence uses it in two
/// ways: EF Core maps it as a concurrency token (UPDATE ... WHERE Version = @original), and the
/// in-memory unit of work treats "version changed" as "entity is dirty". Keeping the token in
/// the domain, rather than as a database rowversion, means both implementations behave the same.
/// </remarks>
public abstract class Entity
{
    protected Entity(Guid id)
    {
        if (id == Guid.Empty)
        {
            throw new ArgumentException("An entity needs a non-empty id.", nameof(id));
        }

        Id = id;
    }

    /// <summary>Used by persistence frameworks that materialise entities through a parameterless constructor.</summary>
    protected Entity()
    {
    }

    public Guid Id { get; private set; }

    public int Version { get; private set; }

    /// <summary>Records that the entity's state changed.</summary>
    protected void Touch() => Version++;
}
