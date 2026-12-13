using Microsoft.EntityFrameworkCore;
using Shop.Application;
using Shop.Application.Abstractions;
using Shop.Domain;
using Shop.Infrastructure.EfCore;
using Shop.Tests.Persistence;
using Shop.Tests.Support;
using Xunit;

namespace Shop.EfCore.Tests;

/// <summary>The same contract the in-memory double passes, now against EF Core + SQLite.</summary>
public class EfCoreUnitOfWorkContractTests : UnitOfWorkContract
{
    private SqliteDatabase? _database;

    public override async Task DisposeAsync()
    {
        if (_database is not null)
        {
            await _database.DisposeAsync();
        }
    }

    protected override async Task<IUnitOfWorkFactory> CreateFactoryAsync()
    {
        _database = await SqliteDatabase.CreateAsync();
        return _database.Factory;
    }
}

/// <summary>Mapping details and end-to-end use cases that only make sense with a real database.</summary>
public class EfCoreMappingTests : IAsyncLifetime
{
    private SqliteDatabase _database = null!;

    public async Task InitializeAsync() => _database = await SqliteDatabase.CreateAsync();

    public async Task DisposeAsync() => await _database.DisposeAsync();

    [Fact]
    public async Task Schema_uses_the_configured_tables()
    {
        await using var db = new ShopDbContext(_database.Options);

        var tables = db.Model.GetEntityTypes().Select(type => type.GetTableName()).Order(StringComparer.Ordinal).ToList();

        Assert.Equal(new[] { "order_lines", "orders", "products" }, tables);
    }

    [Fact]
    public async Task Unique_sku_index_is_the_last_line_of_defence()
    {
        await using (var first = _database.Factory.Create())
        {
            first.Products.Add(Make.Product("KB"));
            await first.CommitAsync();
        }

        await using var second = _database.Factory.Create();
        second.Products.Add(Make.Product("KB"));

        await Assert.ThrowsAsync<DbUpdateException>(() => second.CommitAsync());
    }

    [Fact]
    public async Task Status_is_stored_as_readable_text()
    {
        var product = Make.Product();
        await using (var unitOfWork = _database.Factory.Create())
        {
            unitOfWork.Products.Add(product);
            unitOfWork.Orders.Add(Make.Order("ada@example.com", (product, 1)));
            await unitOfWork.CommitAsync();
        }

        await using var db = new ShopDbContext(_database.Options);
        var status = await db.Database.SqlQueryRaw<string>("SELECT Status AS Value FROM orders").SingleAsync();

        Assert.Equal("Placed", status);
    }

    [Fact]
    public async Task Use_cases_run_end_to_end_on_sqlite()
    {
        var runner = new UnitOfWorkRunner(_database.Factory);
        var catalog = new CatalogService(runner);
        var orders = new OrderService(runner, new ManualTimeProvider());
        await catalog.AddProductAsync(new NewProduct("KB", "Keyboard", 80m, 5));
        await catalog.AddProductAsync(new NewProduct("MS", "Mouse", 20m, 5));

        await Assert.ThrowsAsync<InsufficientStockException>(
            () => orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 1), new("MS", 9)])));
        var id = await orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 1), new("MS", 2)]));
        await orders.CancelOrderAsync(id);

        var stock = (await catalog.ListProductsAsync()).Select(product => product.StockOnHand).ToList();
        Assert.Equal(new[] { 5, 5 }, stock);
        Assert.Equal(OrderStatus.Cancelled, (await orders.GetOrderAsync(id))!.Status);
    }
}
