using Shop.Application;
using Shop.Application.Abstractions;
using Shop.Domain;
using Shop.Persistence.InMemory;
using Shop.Tests.Support;
using Xunit;

namespace Shop.Tests.Application;

public class OrderServiceTests
{
    private readonly InMemoryShopStore _store = new();
    private readonly ManualTimeProvider _clock = new(Make.Now);
    private readonly Product _keyboard = Make.Product("KB", price: 80m, stock: 5);
    private readonly Product _mouse = Make.Product("MS", price: 20m, stock: 5);
    private readonly OrderService _orders;

    public OrderServiceTests()
    {
        _store.Seed(_keyboard, _mouse);
        _orders = new OrderService(new UnitOfWorkRunner(_store), _clock);
    }

    [Fact]
    public async Task PlaceOrder_reserves_stock_and_records_the_order_in_one_commit()
    {
        var id = await _orders.PlaceOrderAsync(new PlaceOrder("Ada@Example.com", [new("kb", 1), new("MS", 2)]));

        var order = await _orders.GetOrderAsync(id);
        Assert.Equal("ada@example.com", order!.CustomerEmail);
        Assert.Equal(OrderStatus.Placed, order.Status);
        Assert.Equal(Make.Now, order.PlacedAt);
        Assert.Equal(120m, order.Total);
        Assert.Equal(4, Stock(_keyboard));
        Assert.Equal(3, Stock(_mouse));
        Assert.Equal(1, _store.CommitCount);
    }

    [Fact]
    public async Task PlaceOrder_merges_repeated_skus()
    {
        var id = await _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 1), new("kb ", 2)]));

        var line = Assert.Single((await _orders.GetOrderAsync(id))!.Lines);
        Assert.Equal(3, line.Quantity);
        Assert.Equal(2, Stock(_keyboard));
    }

    [Fact]
    public async Task PlaceOrder_with_a_short_item_changes_nothing()
    {
        // KB is reserved in memory before MS fails; the unit of work must discard it.
        await Assert.ThrowsAsync<InsufficientStockException>(
            () => _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 2), new("MS", 6)])));

        Assert.Equal(5, Stock(_keyboard));
        Assert.Equal(5, Stock(_mouse));
        Assert.Empty(await _orders.ListOrdersAsync("ada@example.com"));
        Assert.Equal(0, _store.CommitCount);
    }

    [Fact]
    public async Task PlaceOrder_names_every_unknown_sku()
    {
        var ex = await Assert.ThrowsAsync<InvalidCommandException>(
            () => _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 1), new("ZZ", 1), new("AA", 1)])));

        Assert.Contains("AA, ZZ", ex.Message);
        Assert.Equal(5, Stock(_keyboard));
    }

    [Theory]
    [InlineData("ada@example.com", "", 1)]
    [InlineData("ada@example.com", "KB", 0)]
    [InlineData("ada@example.com", "KB", -2)]
    [InlineData("not-an-email", "KB", 1)]
    public async Task PlaceOrder_rejects_invalid_commands(string email, string sku, int quantity)
    {
        await Assert.ThrowsAsync<InvalidCommandException>(
            () => _orders.PlaceOrderAsync(new PlaceOrder(email, [new(sku, quantity)])));

        Assert.Equal(5, Stock(_keyboard));
    }

    [Fact]
    public async Task PlaceOrder_requires_items() =>
        await Assert.ThrowsAsync<InvalidCommandException>(() => _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [])));

    [Fact]
    public async Task PlaceOrder_retries_after_losing_a_concurrency_race()
    {
        var attempts = 0;
        _store.BeforeCommit = () =>
        {
            // Another writer restocks the keyboard between our read and our first commit.
            if (++attempts == 1)
            {
                _store.Update<Product>(_keyboard.Id, product => product.Restock(10));
            }
        };

        var id = await _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 2)]));

        Assert.Equal(2, attempts);
        Assert.Equal(13, Stock(_keyboard)); // 5 + 10 restocked - 2 reserved: neither write was lost
        Assert.NotNull(await _orders.GetOrderAsync(id));
    }

    [Fact]
    public async Task PlaceOrder_gives_up_after_the_configured_attempts()
    {
        var orders = new OrderService(new UnitOfWorkRunner(_store, new UnitOfWorkOptions { MaxAttempts = 2 }), _clock);
        var attempts = 0;
        _store.BeforeCommit = () =>
        {
            attempts++;
            _store.Update<Product>(_keyboard.Id, product => product.Restock(1));
        };

        await Assert.ThrowsAsync<ConcurrencyConflictException>(
            () => orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 1)])));

        Assert.Equal(2, attempts);
        Assert.Empty(await orders.ListOrdersAsync("ada@example.com"));
    }

    [Fact]
    public async Task CancelOrder_restocks_and_marks_the_order_cancelled()
    {
        var id = await _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 2), new("MS", 1)]));

        await _orders.CancelOrderAsync(id);

        Assert.Equal(OrderStatus.Cancelled, (await _orders.GetOrderAsync(id))!.Status);
        Assert.Equal(5, Stock(_keyboard));
        Assert.Equal(5, Stock(_mouse));
    }

    [Fact]
    public async Task CancelOrder_twice_fails_without_restocking_again()
    {
        var id = await _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 2)]));
        await _orders.CancelOrderAsync(id);

        await Assert.ThrowsAsync<InvalidOrderStateException>(() => _orders.CancelOrderAsync(id));

        Assert.Equal(5, Stock(_keyboard));
    }

    [Fact]
    public async Task CancelOrder_of_unknown_order_throws_NotFound() =>
        await Assert.ThrowsAsync<NotFoundException>(() => _orders.CancelOrderAsync(Guid.NewGuid()));

    [Fact]
    public async Task ListOrders_returns_a_customers_orders_oldest_first()
    {
        var first = await _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("KB", 1)]));
        _clock.Advance(TimeSpan.FromMinutes(5));
        await _orders.PlaceOrderAsync(new PlaceOrder("grace@example.com", [new("KB", 1)]));
        _clock.Advance(TimeSpan.FromMinutes(5));
        var second = await _orders.PlaceOrderAsync(new PlaceOrder("ada@example.com", [new("MS", 1)]));

        var orders = await _orders.ListOrdersAsync(" ADA@example.com");

        Assert.Equal(new[] { first, second }, orders.Select(order => order.Id).ToList());
    }

    [Fact]
    public async Task GetOrder_of_unknown_order_returns_null() =>
        Assert.Null(await _orders.GetOrderAsync(Guid.NewGuid()));

    private int Stock(Product product) => _store.Get<Product>(product.Id)!.StockOnHand;
}
