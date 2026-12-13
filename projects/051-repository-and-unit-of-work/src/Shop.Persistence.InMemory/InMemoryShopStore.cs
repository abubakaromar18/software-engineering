using Shop.Application.Abstractions;
using Shop.Domain;

namespace Shop.Persistence.InMemory;

/// <summary>
/// The "database" behind the in-memory units of work: committed state only, shared by all
/// units of work created from it. Every read hands out a copy and every commit stores a copy.
/// Thread-safe.
/// </summary>
public sealed class InMemoryShopStore : IUnitOfWorkFactory
{
    private readonly object _gate = new();
    private readonly Dictionary<Guid, Entity> _rows = [];

    /// <summary>Number of successful commits that wrote at least one change.</summary>
    public int CommitCount { get; private set; }

    /// <summary>
    /// Test hook run at the start of every commit, before the concurrency check. Use it to
    /// simulate another writer slipping in between a unit of work's reads and its commit.
    /// </summary>
    public Action? BeforeCommit { get; set; }

    public IUnitOfWork Create() => new InMemoryUnitOfWork(this);

    /// <summary>Inserts committed data directly, bypassing units of work (test arrangement).</summary>
    public void Seed(params Entity[] entities)
    {
        ArgumentNullException.ThrowIfNull(entities);
        lock (_gate)
        {
            foreach (var entity in entities)
            {
                if (!_rows.TryAdd(entity.Id, EntityCloner.Clone(entity)))
                {
                    throw new InvalidOperationException($"An entity with id {entity.Id} already exists.");
                }
            }
        }
    }

    /// <summary>
    /// Changes committed data directly, as another process would (test arrangement). The
    /// change goes through domain methods, so the entity's version moves on as usual.
    /// </summary>
    public void Update<T>(Guid id, Action<T> change)
        where T : Entity
    {
        ArgumentNullException.ThrowIfNull(change);
        lock (_gate)
        {
            if (!_rows.TryGetValue(id, out var row) || row is not T stored)
            {
                throw new KeyNotFoundException($"No {typeof(T).Name} with id {id}.");
            }

            var copy = EntityCloner.Clone(stored);
            change(copy);
            _rows[id] = copy;
        }
    }

    /// <summary>A copy of the committed state of one entity, or null.</summary>
    public T? Get<T>(Guid id)
        where T : Entity
    {
        lock (_gate)
        {
            return _rows.TryGetValue(id, out var row) && row is T typed ? EntityCloner.Clone(typed) : null;
        }
    }

    /// <summary>Copies of all committed entities of type <typeparamref name="T"/> matching <paramref name="predicate"/>.</summary>
    public IReadOnlyList<T> Query<T>(Func<T, bool> predicate)
        where T : Entity
    {
        ArgumentNullException.ThrowIfNull(predicate);
        lock (_gate)
        {
            return _rows.Values.OfType<T>().Where(predicate).Select(EntityCloner.Clone).ToList();
        }
    }

    /// <summary>
    /// Applies a change set atomically: either every entity is written or, on any conflict,
    /// none is. This is the in-memory equivalent of a database transaction.
    /// </summary>
    internal void Commit(IReadOnlyCollection<PendingWrite> changes)
    {
        BeforeCommit?.Invoke();
        lock (_gate)
        {
            // Validate everything first...
            foreach (var change in changes)
            {
                var exists = _rows.TryGetValue(change.Entity.Id, out var stored);
                if (change.OriginalVersion is null && exists)
                {
                    throw new InvalidOperationException($"An entity with id {change.Entity.Id} already exists.");
                }

                if (change.OriginalVersion is { } expected && (!exists || stored!.Version != expected))
                {
                    throw new ConcurrencyConflictException(
                        $"{change.Entity.GetType().Name} {change.Entity.Id} was changed or deleted since it was loaded " +
                        $"(expected version {expected}, found {(exists ? stored!.Version : "none")}).");
                }
            }

            // ...then write, so a failure can never leave half a change set behind.
            foreach (var change in changes)
            {
                _rows[change.Entity.Id] = EntityCloner.Clone(change.Entity);
            }

            if (changes.Count > 0)
            {
                CommitCount++;
            }
        }
    }
}

/// <summary>One entity to write. <see cref="OriginalVersion"/> is null for an insert.</summary>
internal readonly record struct PendingWrite(Entity Entity, int? OriginalVersion);
