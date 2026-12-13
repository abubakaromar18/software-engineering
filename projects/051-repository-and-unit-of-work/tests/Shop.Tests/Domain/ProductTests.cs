using Shop.Domain;
using Shop.Tests.Support;
using Xunit;

namespace Shop.Tests.Domain;

public class ProductTests
{
    [Fact]
    public void Constructor_normalises_sku_and_trims_name()
    {
        var product = new Product(Guid.NewGuid(), "  kb-01 ", "  Keyboard ", 89.99m, 3);

        Assert.Equal("KB-01", product.Sku);
        Assert.Equal("Keyboard", product.Name);
        Assert.Equal(0, product.Version);
    }

    [Theory]
    [InlineData("", "Name", 1.0, 1)]
    [InlineData("SKU", " ", 1.0, 1)]
    [InlineData("SKU", "Name", -1.0, 1)]
    [InlineData("SKU", "Name", 1.005, 1)]
    [InlineData("SKU", "Name", 1.0, -1)]
    [InlineData("THIS-SKU-IS-FAR-TOO-LONG-TO-BE-STORED", "Name", 1.0, 1)]
    public void Constructor_rejects_invalid_values(string sku, string name, double price, int stock) =>
        Assert.ThrowsAny<ArgumentException>(() => new Product(Guid.NewGuid(), sku, name, (decimal)price, stock));

    [Fact]
    public void Constructor_rejects_empty_id() =>
        Assert.Throws<ArgumentException>(() => new Product(Guid.Empty, "SKU", "Name", 1m, 1));

    [Fact]
    public void Reserve_takes_stock_and_bumps_version()
    {
        var product = Make.Product(stock: 5);

        product.Reserve(3);

        Assert.Equal(2, product.StockOnHand);
        Assert.Equal(1, product.Version);
    }

    [Fact]
    public void Reserve_more_than_available_throws_and_changes_nothing()
    {
        var product = Make.Product("KB-01", stock: 2);

        var ex = Assert.Throws<InsufficientStockException>(() => product.Reserve(3));

        Assert.Equal("KB-01", ex.Sku);
        Assert.Equal(3, ex.Requested);
        Assert.Equal(2, ex.Available);
        Assert.Equal(2, product.StockOnHand);
        Assert.Equal(0, product.Version);
    }

    [Theory]
    [InlineData(0)]
    [InlineData(-1)]
    public void Reserve_and_restock_require_positive_quantities(int quantity)
    {
        var product = Make.Product();

        Assert.Throws<ArgumentOutOfRangeException>(() => product.Reserve(quantity));
        Assert.Throws<ArgumentOutOfRangeException>(() => product.Restock(quantity));
    }

    [Fact]
    public void Restock_adds_stock_and_bumps_version()
    {
        var product = Make.Product(stock: 1);

        product.Restock(4);

        Assert.Equal(5, product.StockOnHand);
        Assert.Equal(1, product.Version);
    }

    [Fact]
    public void Reprice_validates_and_bumps_version()
    {
        var product = Make.Product(price: 10m);

        product.Reprice(12.50m);

        Assert.Equal(12.50m, product.UnitPrice);
        Assert.Equal(1, product.Version);
        Assert.Throws<ArgumentException>(() => product.Reprice(1.234m));
    }
}
