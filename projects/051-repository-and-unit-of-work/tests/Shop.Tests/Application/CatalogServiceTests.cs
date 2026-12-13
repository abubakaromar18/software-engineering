using Shop.Application;
using Shop.Persistence.InMemory;
using Xunit;

namespace Shop.Tests.Application;

public class CatalogServiceTests
{
    private readonly InMemoryShopStore _store = new();
    private readonly CatalogService _catalog;

    public CatalogServiceTests() => _catalog = new CatalogService(new UnitOfWorkRunner(_store));

    [Fact]
    public async Task AddProduct_then_list_in_sku_order()
    {
        await _catalog.AddProductAsync(new NewProduct("ms-02", "Mouse", 24.50m, 10));
        await _catalog.AddProductAsync(new NewProduct("KB-01", "Keyboard", 89m, 5));

        var products = await _catalog.ListProductsAsync();

        Assert.Equal(new[] { "KB-01", "MS-02" }, products.Select(product => product.Sku).ToList());
        Assert.Equal(24.50m, products[1].UnitPrice);
        Assert.Equal(10, products[1].StockOnHand);
    }

    [Fact]
    public async Task AddProduct_rejects_a_duplicate_sku_case_insensitively()
    {
        await _catalog.AddProductAsync(new NewProduct("KB-01", "Keyboard", 89m, 5));

        var ex = await Assert.ThrowsAsync<InvalidCommandException>(
            () => _catalog.AddProductAsync(new NewProduct("kb-01", "Another keyboard", 50m, 1)));

        Assert.Contains("KB-01", ex.Message);
        Assert.Single(await _catalog.ListProductsAsync());
    }

    [Fact]
    public async Task AddProduct_turns_invalid_fields_into_InvalidCommandException() =>
        await Assert.ThrowsAsync<InvalidCommandException>(() => _catalog.AddProductAsync(new NewProduct("KB", "Keyboard", -1m, 5)));

    [Fact]
    public async Task Restock_adds_to_existing_stock()
    {
        await _catalog.AddProductAsync(new NewProduct("KB-01", "Keyboard", 89m, 5));

        await _catalog.RestockAsync("kb-01", 7);

        Assert.Equal(12, Assert.Single(await _catalog.ListProductsAsync()).StockOnHand);
    }

    [Fact]
    public async Task Restock_of_unknown_sku_throws_NotFound() =>
        await Assert.ThrowsAsync<NotFoundException>(() => _catalog.RestockAsync("NOPE", 1));

    [Fact]
    public async Task Restock_requires_a_positive_quantity() =>
        await Assert.ThrowsAsync<InvalidCommandException>(() => _catalog.RestockAsync("KB-01", 0));
}
