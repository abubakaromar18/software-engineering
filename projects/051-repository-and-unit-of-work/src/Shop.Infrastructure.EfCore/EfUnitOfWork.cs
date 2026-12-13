using Microsoft.EntityFrameworkCore;
using Shop.Application.Abstractions;

namespace Shop.Infrastructure.EfCore;

/// <summary>
/// One DbContext per unit of work. SaveChanges runs every pending INSERT/UPDATE in a single
/// database transaction, so commit is atomic without an explicit BeginTransaction.
/// </summary>
internal sealed class EfUnitOfWork : IUnitOfWork
{
    private readonly ShopDbContext _db;

    public EfUnitOfWork(ShopDbContext db)
    {
        _db = db;
        Products = new EfProductRepository(db);
        Orders = new EfOrderRepository(db);
    }

    public IProductRepository Products { get; }

    public IOrderRepository Orders { get; }

    public async Task CommitAsync(CancellationToken cancellationToken = default)
    {
        try
        {
            await _db.SaveChangesAsync(cancellationToken).ConfigureAwait(false);
        }
        catch (DbUpdateConcurrencyException ex)
        {
            var entities = string.Join(", ", ex.Entries.Select(entry => entry.Metadata.ClrType.Name));
            throw new ConcurrencyConflictException($"Concurrent change detected on: {entities}.", ex);
        }
    }

    public ValueTask DisposeAsync() => _db.DisposeAsync();
}

/// <summary>Creates a unit of work backed by a fresh DbContext.</summary>
public sealed class EfUnitOfWorkFactory : IUnitOfWorkFactory
{
    private readonly DbContextOptions<ShopDbContext> _options;

    public EfUnitOfWorkFactory(DbContextOptions<ShopDbContext> options)
    {
        ArgumentNullException.ThrowIfNull(options);
        _options = options;
    }

    /// <summary>Factory for a SQLite database, e.g. <c>Data Source=shop.db</c>.</summary>
    public static EfUnitOfWorkFactory ForSqlite(string connectionString)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(connectionString);
        return new EfUnitOfWorkFactory(new DbContextOptionsBuilder<ShopDbContext>().UseSqlite(connectionString).Options);
    }

    public IUnitOfWork Create() => new EfUnitOfWork(new ShopDbContext(_options));

    /// <summary>
    /// Creates the schema if the database is empty. Fine for a demo and for tests; a real
    /// deployment would apply versioned migrations instead (see project 050).
    /// </summary>
    public async Task EnsureSchemaAsync(CancellationToken cancellationToken = default)
    {
        var db = new ShopDbContext(_options);
        await using (db.ConfigureAwait(false))
        {
            await db.Database.EnsureCreatedAsync(cancellationToken).ConfigureAwait(false);
        }
    }
}
