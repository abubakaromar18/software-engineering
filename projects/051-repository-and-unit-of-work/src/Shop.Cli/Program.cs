using System.Globalization;
using Shop.Application;
using Shop.Domain;
using Shop.Infrastructure.EfCore;

// Walks through the unit-of-work guarantees against a real SQLite file:
// a successful multi-product order, a failing one that leaves no trace, and a cancellation.
// Configuration: SHOP_DB (connection string), default "Data Source=shop.db".
var connectionString = Environment.GetEnvironmentVariable("SHOP_DB") ?? "Data Source=shop.db";

var factory = EfUnitOfWorkFactory.ForSqlite(connectionString);
await factory.EnsureSchemaAsync();

var runner = new UnitOfWorkRunner(factory);
var catalog = new CatalogService(runner);
var orders = new OrderService(runner, TimeProvider.System);

if ((await catalog.ListProductsAsync()).Count == 0)
{
    await catalog.AddProductAsync(new NewProduct("KB-01", "Mechanical keyboard", 89.00m, 5));
    await catalog.AddProductAsync(new NewProduct("MS-02", "Wireless mouse", 24.50m, 10));
    await catalog.AddProductAsync(new NewProduct("HUB-7", "USB-C hub", 39.99m, 2));
}

await PrintStockAsync("Stock before");

var orderId = await orders.PlaceOrderAsync(new PlaceOrder(
    "ada@example.com",
    [new OrderItem("KB-01", 1), new OrderItem("MS-02", 2)]));
var placed = await orders.GetOrderAsync(orderId);
Console.WriteLine($"Placed order {orderId} for {placed!.CustomerEmail}: total {Money(placed.Total)}");

try
{
    // MS-02 would be reserved first, then HUB-7 fails: the whole unit of work is discarded.
    await orders.PlaceOrderAsync(new PlaceOrder(
        "grace@example.com",
        [new OrderItem("MS-02", 1), new OrderItem("HUB-7", 50)]));
}
catch (InsufficientStockException ex)
{
    Console.WriteLine($"Rejected second order: {ex.Message} (MS-02 untouched)");
}

await PrintStockAsync("Stock after order");

await orders.CancelOrderAsync(orderId);
Console.WriteLine($"Cancelled order {orderId}");
await PrintStockAsync("Stock after cancel");

async Task PrintStockAsync(string title)
{
    Console.WriteLine($"\n{title}:");
    foreach (var product in await catalog.ListProductsAsync())
    {
        Console.WriteLine($"  {product.Sku,-6} {product.Name,-22} {Money(product.UnitPrice),9} {product.StockOnHand,4} in stock");
    }

    Console.WriteLine();
}

static string Money(decimal amount) => amount.ToString("C", CultureInfo.GetCultureInfo("en-US"));
