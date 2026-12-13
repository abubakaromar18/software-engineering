using Shop.Domain;
using Shop.Tests.Support;
using Xunit;

namespace Shop.Tests.Domain;

public class OrderTests
{
    [Fact]
    public void Place_reserves_stock_and_snapshots_prices()
    {
        var keyboard = Make.Product("KB", price: 80m, stock: 5);
        var mouse = Make.Product("MS", price: 20m, stock: 5);

        var order = Make.Order(" Ada@Example.com ", (keyboard, 1), (mouse, 2));

        Assert.Equal("ada@example.com", order.CustomerEmail);
        Assert.Equal(OrderStatus.Placed, order.Status);
        Assert.Equal(120m, order.Total);
        Assert.Equal(4, keyboard.StockOnHand);
        Assert.Equal(3, mouse.StockOnHand);

        keyboard.Reprice(999m);
        Assert.Equal(120m, order.Total);
    }

    [Fact]
    public void Place_with_no_items_throws() =>
        Assert.Throws<ArgumentException>(() => Make.Order("ada@example.com"));

    [Theory]
    [InlineData("")]
    [InlineData("not-an-email")]
    public void Place_requires_a_valid_email(string email) =>
        Assert.ThrowsAny<ArgumentException>(() => Make.Order(email, (Make.Product(), 1)));

    [Fact]
    public void Place_rejects_the_same_product_twice()
    {
        var product = Make.Product();

        Assert.Throws<ArgumentException>(() => Make.Order("ada@example.com", (product, 1), (product, 1)));
    }

    [Fact]
    public void Place_propagates_insufficient_stock()
    {
        var plenty = Make.Product("A", stock: 5);
        var scarce = Make.Product("B", stock: 1);

        Assert.Throws<InsufficientStockException>(() => Make.Order("ada@example.com", (plenty, 2), (scarce, 2)));

        // The first reservation already happened in memory: this is why the unit of work
        // that loaded these products must be discarded, not committed.
        Assert.Equal(3, plenty.StockOnHand);
    }

    [Fact]
    public void Cancel_restocks_every_line_and_bumps_version()
    {
        var keyboard = Make.Product("KB", stock: 5);
        var mouse = Make.Product("MS", stock: 5);
        var order = Make.Order("ada@example.com", (keyboard, 1), (mouse, 2));

        order.Cancel(new Dictionary<Guid, Product> { [keyboard.Id] = keyboard, [mouse.Id] = mouse });

        Assert.Equal(OrderStatus.Cancelled, order.Status);
        Assert.Equal(1, order.Version);
        Assert.Equal(5, keyboard.StockOnHand);
        Assert.Equal(5, mouse.StockOnHand);
    }

    [Fact]
    public void Cancel_twice_throws()
    {
        var product = Make.Product();
        var order = Make.Order("ada@example.com", (product, 1));
        var products = new Dictionary<Guid, Product> { [product.Id] = product };
        order.Cancel(products);

        var ex = Assert.Throws<InvalidOrderStateException>(() => order.Cancel(products));

        Assert.Equal(OrderStatus.Cancelled, ex.Status);
        Assert.Equal(10, product.StockOnHand);
    }

    [Fact]
    public void Cancel_without_all_products_throws_before_changing_anything()
    {
        var a = Make.Product("A", stock: 5);
        var b = Make.Product("B", stock: 5);
        var order = Make.Order("ada@example.com", (a, 1), (b, 1));

        Assert.Throws<ArgumentException>(() => order.Cancel(new Dictionary<Guid, Product> { [a.Id] = a }));

        Assert.Equal(4, a.StockOnHand);
        Assert.Equal(OrderStatus.Placed, order.Status);
    }
}
