using Shop.Application.Abstractions;
using Shop.Domain;

namespace Shop.Persistence.InMemory;

/// <summary>
/// Change tracker over an <see cref="InMemoryShopStore"/>. Mirrors what EF Core's DbContext
/// does for the EF adapter:
/// <list type="bullet">
/// <item>Identity map — one instance per id per unit of work.</item>
/// <item>Queries run against committed data, then resolve to tracked instances (so local
///   changes win, and added-but-uncommitted entities are not returned by queries).</item>
/// <item>Dirty checking — an entity whose version moved since it was loaded is written.</item>
/// <item>Atomic commit with an optimistic-concurrency check on every written entity.</item>
/// </list>
/// </summary>
internal sealed class InMemoryUnitOfWork : IUnitOfWork
{
    private readonly InMemoryShopStore _store;
    private readonly Dictionary<Guid, TrackedEntity> _identityMap = [];
    private bool _disposed;

    public InMemoryUnitOfWork(InMemoryShopStore store)
    {
        _store = store;
        Products = new InMemoryProductRepository(this);
        Orders = new InMemoryOrderRepository(this);
    }

    public IProductRepository Products { get; }

    public IOrderRepository Orders { get; }

    public Task CommitAsync(CancellationToken cancellationToken = default)
    {
        ThrowIfDisposed();
        cancellationToken.ThrowIfCancellationRequested();

        var changes = _identityMap.Values
            .Where(tracked => tracked.IsNew || tracked.Entity.Version != tracked.OriginalVersion)
            .Select(tracked => new PendingWrite(tracked.Entity, tracked.IsNew ? null : tracked.OriginalVersion))
            .ToList();
        _store.Commit(changes);

        // The committed state is the new baseline for further changes in this unit of work.
        foreach (var tracked in _identityMap.Values)
        {
            tracked.AcceptChanges();
        }

        return Task.CompletedTask;
    }

    public ValueTask DisposeAsync()
    {
        _disposed = true;
        _identityMap.Clear();
        return ValueTask.CompletedTask;
    }

    internal T? Find<T>(Guid id)
        where T : Entity
    {
        ThrowIfDisposed();
        if (_identityMap.TryGetValue(id, out var tracked))
        {
            return tracked.Entity as T;
        }

        var loaded = _store.Get<T>(id);
        return loaded is null ? null : Attach(loaded);
    }

    internal IReadOnlyList<T> Query<T>(Func<T, bool> predicate)
        where T : Entity
    {
        ThrowIfDisposed();
        return _store.Query(predicate)
            .Select(row => _identityMap.TryGetValue(row.Id, out var tracked) ? (T)tracked.Entity : Attach(row))
            .ToList();
    }

    internal void Add(Entity entity)
    {
        ArgumentNullException.ThrowIfNull(entity);
        ThrowIfDisposed();
        if (!_identityMap.TryAdd(entity.Id, new TrackedEntity(entity, isNew: true)))
        {
            throw new InvalidOperationException($"An entity with id {entity.Id} is already tracked.");
        }
    }

    private T Attach<T>(T entity)
        where T : Entity
    {
        _identityMap.Add(entity.Id, new TrackedEntity(entity, isNew: false));
        return entity;
    }

    private void ThrowIfDisposed() => ObjectDisposedException.ThrowIf(_disposed, this);

    private sealed class TrackedEntity(Entity entity, bool isNew)
    {
        public Entity Entity { get; } = entity;

        public bool IsNew { get; private set; } = isNew;

        public int OriginalVersion { get; private set; } = entity.Version;

        public void AcceptChanges()
        {
            IsNew = false;
            OriginalVersion = Entity.Version;
        }
    }
}
