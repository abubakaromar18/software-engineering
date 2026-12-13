using Shop.Domain;

namespace Shop.Application;

// Commands and read models. Use cases return these instead of entities so tracked,
// mutable aggregates never escape the unit of work that loaded them.

public sealed record NewProduct(string Sku, string Name, decimal UnitPrice, int InitialStock);

public sealed record OrderItem(string Sku, int Quantity);

public sealed record PlaceOrder(string CustomerEmail, IReadOnlyList<OrderItem> Items);

public sealed record ProductSummary(Guid Id, string Sku, string Name, decimal UnitPrice, int StockOnHand)
{
    internal static ProductSummary From(Product product) =>
        new(product.Id, product.Sku, product.Name, product.UnitPrice, product.StockOnHand);
}

public sealed record OrderLineSummary(string Sku, int Quantity, decimal UnitPrice, decimal LineTotal);

public sealed record OrderSummary(
    Guid Id,
    string CustomerEmail,
    DateTimeOffset PlacedAt,
    OrderStatus Status,
    decimal Total,
    IReadOnlyList<OrderLineSummary> Lines)
{
    internal static OrderSummary From(Order order) => new(
        order.Id,
        order.CustomerEmail,
        order.PlacedAt,
        order.Status,
        order.Total,
        order.Lines
            .OrderBy(line => line.Sku, StringComparer.Ordinal)
            .Select(line => new OrderLineSummary(line.Sku, line.Quantity, line.UnitPrice, line.LineTotal))
            .ToList());
}
