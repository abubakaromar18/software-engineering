using Shop.Application.Abstractions;
using Shop.Domain;
using Shop.Tests.Support;
using Xunit;

namespace Shop.Tests.Persistence;

/// <summary>
/// Behaviour every <see cref="IUnitOfWork"/> implementation must have. The in-memory double
/// and the EF Core adapter both inherit these tests, which is what makes it safe to test the
/// application layer against the double: if the double drifted from EF's semantics, its run
/// of this suite would fail.
/// </summary>
public abstract class UnitOfWorkContract : IAsyncLifetime
{
    private IUnitOfWorkFactory? _factory;

    protected IUnitOfWorkFactory Factory => _factory ?? throw new InvalidOperationException("Not initialised.");

    public async Task InitializeAsync() => _factory = await CreateFactoryAsync();

    public virtual Task DisposeAsync() => Task.CompletedTask;

    [Fact]
    public async Task Added_aggregates_are_invisible_until_commit()
    {
        var product = Make.Product("KB");
        await using var writer = Factory.Create();
        writer.Products.Add(product);

        await using (var reader = Factory.Create())
        {
            Assert.Null(await reader.Products.FindAsync(product.Id));
        }

        await writer.CommitAsync();

        await using var later = Factory.Create();
        var loaded = await later.Products.FindAsync(product.Id);
        Assert.Equal("KB", loaded!.Sku);
    }

    [Fact]
    public async Task Disposing_without_commit_discards_changes()
    {
        var product = await SeedAsync(Make.Product(stock: 10));

        await using (var unitOfWork = Factory.Create())
        {
            var loaded = await unitOfWork.Products.FindAsync(product.Id);
            loaded!.Reserve(4);
            unitOfWork.Products.Add(Make.Product("OTHER"));
        }

        await using var check = Factory.Create();
        Assert.Equal(10, (await check.Products.FindAsync(product.Id))!.StockOnHand);
        Assert.Single(await check.Products.ListAsync());
    }

    [Fact]
    public async Task Changes_to_several_aggregates_commit_together()
    {
        var keyboard = await SeedAsync(Make.Product("KB", price: 80m, stock: 5));
        var mouse = await SeedAsync(Make.Product("MS", price: 20m, stock: 5));
        Guid orderId;

        await using (var unitOfWork = Factory.Create())
        {
            var products = await unitOfWork.Products.FindBySkusAsync(["KB", "MS"]);
            var order = Make.Order("ada@example.com", (products.Single(p => p.Sku == "KB"), 1), (products.Single(p => p.Sku == "MS"), 3));
            unitOfWork.Orders.Add(order);
            orderId = order.Id;
            await unitOfWork.CommitAsync();
        }

        await using var check = Factory.Create();
        Assert.Equal(4, (await check.Products.FindAsync(keyboard.Id))!.StockOnHand);
        Assert.Equal(2, (await check.Products.FindAsync(mouse.Id))!.StockOnHand);
        var saved = await check.Orders.FindAsync(orderId);
        Assert.Equal(140m, saved!.Total);
        Assert.Equal(new[] { "KB", "MS" }, saved.Lines.Select(line => line.Sku).Order(StringComparer.Ordinal).ToList());
    }

    [Fact]
    public async Task Identity_map_returns_one_instance_per_aggregate()
    {
        var product = await SeedAsync(Make.Product("KB", stock: 10));
        await using var unitOfWork = Factory.Create();

        var first = await unitOfWork.Products.FindAsync(product.Id);
        first!.Reserve(1);
        var second = await unitOfWork.Products.FindAsync(product.Id);
        var queried = Assert.Single(await unitOfWork.Products.FindBySkusAsync(["KB"]));

        Assert.Same(first, second);
        Assert.Same(first, queried);
        Assert.Equal(9, queried.StockOnHand);
    }

    [Fact]
    public async Task Separate_units_of_work_get_separate_instances()
    {
        var product = await SeedAsync(Make.Product());
        await using var one = Factory.Create();
        await using var two = Factory.Create();

        var a = await one.Products.FindAsync(product.Id);
        var b = await two.Products.FindAsync(product.Id);

        Assert.NotSame(a, b);
    }

    [Fact]
    public async Task Stale_write_is_rejected_with_ConcurrencyConflictException()
    {
        var product = await SeedAsync(Make.Product(stock: 10));
        await using var first = Factory.Create();
        await using var second = Factory.Create();
        var mine = await first.Products.FindAsync(product.Id);
        var theirs = await second.Products.FindAsync(product.Id);

        theirs!.Reserve(3);
        await second.CommitAsync();
        mine!.Reserve(5);

        await Assert.ThrowsAsync<ConcurrencyConflictException>(() => first.CommitAsync());

        await using var check = Factory.Create();
        Assert.Equal(7, (await check.Products.FindAsync(product.Id))!.StockOnHand);
    }

    [Fact]
    public async Task Failed_commit_writes_nothing_at_all()
    {
        var contested = await SeedAsync(Make.Product("A", stock: 10));
        var bystander = await SeedAsync(Make.Product("B", stock: 10));
        await using var loser = Factory.Create();
        var products = await loser.Products.FindBySkusAsync(["A", "B"]);
        var order = Make.Order("ada@example.com", (products.Single(p => p.Sku == "A"), 1), (products.Single(p => p.Sku == "B"), 1));
        loser.Orders.Add(order);

        await using (var winner = Factory.Create())
        {
            (await winner.Products.FindAsync(contested.Id))!.Restock(5);
            await winner.CommitAsync();
        }

        await Assert.ThrowsAsync<ConcurrencyConflictException>(() => loser.CommitAsync());

        await using var check = Factory.Create();
        Assert.Null(await check.Orders.FindAsync(order.Id));
        Assert.Equal(15, (await check.Products.FindAsync(contested.Id))!.StockOnHand);
        Assert.Equal(10, (await check.Products.FindAsync(bystander.Id))!.StockOnHand);
    }

    [Fact]
    public async Task A_unit_of_work_can_commit_more_than_once()
    {
        var product = await SeedAsync(Make.Product(stock: 10));
        await using var unitOfWork = Factory.Create();
        var loaded = await unitOfWork.Products.FindAsync(product.Id);

        loaded!.Reserve(1);
        await unitOfWork.CommitAsync();
        loaded.Reserve(2);
        await unitOfWork.CommitAsync();

        await using var check = Factory.Create();
        Assert.Equal(7, (await check.Products.FindAsync(product.Id))!.StockOnHand);
    }

    [Fact]
    public async Task Order_status_change_round_trips()
    {
        var product = await SeedAsync(Make.Product(stock: 3));
        var orderId = await SeedOrderAsync("ada@example.com", Make.Now, product.Id, 2);

        await using (var unitOfWork = Factory.Create())
        {
            var order = await unitOfWork.Orders.FindAsync(orderId);
            var loaded = await unitOfWork.Products.FindAsync(product.Id);
            order!.Cancel(new Dictionary<Guid, Product> { [loaded!.Id] = loaded });
            await unitOfWork.CommitAsync();
        }

        await using var check = Factory.Create();
        var saved = await check.Orders.FindAsync(orderId);
        Assert.Equal(OrderStatus.Cancelled, saved!.Status);
        Assert.Equal(Make.Now, saved.PlacedAt);
        var line = Assert.Single(saved.Lines);
        Assert.Equal(2, line.Quantity);
        Assert.Equal(3, (await check.Products.FindAsync(product.Id))!.StockOnHand);
    }

    [Fact]
    public async Task Orders_are_listed_per_customer_oldest_first()
    {
        var product = await SeedAsync(Make.Product(stock: 10));
        var newer = await SeedOrderAsync("ada@example.com", Make.Now.AddHours(2), product.Id, 1);
        var older = await SeedOrderAsync("ada@example.com", Make.Now, product.Id, 1);
        await SeedOrderAsync("grace@example.com", Make.Now.AddHours(1), product.Id, 1);

        await using var unitOfWork = Factory.Create();
        var orders = await unitOfWork.Orders.ListByCustomerAsync("ada@example.com");

        Assert.Equal(new[] { older, newer }, orders.Select(order => order.Id).ToList());
    }

    [Fact]
    public async Task Products_are_listed_by_sku()
    {
        await SeedAsync(Make.Product("C"));
        await SeedAsync(Make.Product("A"));
        await SeedAsync(Make.Product("B"));

        await using var unitOfWork = Factory.Create();
        var products = await unitOfWork.Products.ListAsync();

        Assert.Equal(new[] { "A", "B", "C" }, products.Select(product => product.Sku).ToList());
    }

    [Fact]
    public async Task Finding_unknown_ids_and_skus_returns_nothing()
    {
        await SeedAsync(Make.Product("A"));
        await using var unitOfWork = Factory.Create();

        Assert.Null(await unitOfWork.Products.FindAsync(Guid.NewGuid()));
        Assert.Null(await unitOfWork.Orders.FindAsync(Guid.NewGuid()));
        Assert.Empty(await unitOfWork.Products.FindBySkusAsync(["NOPE"]));
    }

    /// <summary>Creates an empty store and returns a factory over it.</summary>
    protected abstract Task<IUnitOfWorkFactory> CreateFactoryAsync();

    private async Task<Product> SeedAsync(Product product)
    {
        await using var unitOfWork = Factory.Create();
        unitOfWork.Products.Add(product);
        await unitOfWork.CommitAsync();
        return product;
    }

    private async Task<Guid> SeedOrderAsync(string email, DateTimeOffset placedAt, Guid productId, int quantity)
    {
        await using var unitOfWork = Factory.Create();
        var product = await unitOfWork.Products.FindAsync(productId);
        var order = Make.Order(email, placedAt, (product!, quantity));
        unitOfWork.Orders.Add(order);
        await unitOfWork.CommitAsync();
        return order.Id;
    }
}
