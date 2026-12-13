using Microsoft.Data.Sqlite;
using Microsoft.EntityFrameworkCore;
using Shop.Infrastructure.EfCore;

namespace Shop.EfCore.Tests;

/// <summary>
/// A private in-memory SQLite database. Shared-cache mode lets every DbContext open its own
/// connection to the same database (so units of work really are independent sessions); the
/// keep-alive connection stops SQLite from dropping the database when the last context closes.
/// </summary>
public sealed class SqliteDatabase : IAsyncDisposable
{
    private readonly SqliteConnection _keepAlive;

    private SqliteDatabase(SqliteConnection keepAlive, DbContextOptions<ShopDbContext> options)
    {
        _keepAlive = keepAlive;
        Options = options;
        Factory = new EfUnitOfWorkFactory(options);
    }

    public EfUnitOfWorkFactory Factory { get; }

    public DbContextOptions<ShopDbContext> Options { get; }

    public static async Task<SqliteDatabase> CreateAsync()
    {
        var connectionString = $"Data Source=shop-tests-{Guid.NewGuid():N};Mode=Memory;Cache=Shared";
        var keepAlive = new SqliteConnection(connectionString);
        await keepAlive.OpenAsync();
        var database = new SqliteDatabase(keepAlive, new DbContextOptionsBuilder<ShopDbContext>().UseSqlite(connectionString).Options);
        await database.Factory.EnsureSchemaAsync();
        return database;
    }

    public ValueTask DisposeAsync() => _keepAlive.DisposeAsync();
}
