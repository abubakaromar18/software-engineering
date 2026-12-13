namespace Shop.Domain;

public enum OrderStatus
{
    Placed,
    Cancelled,
}

/// <summary>
/// A customer's order. Placing it reserves stock on every product it contains and
/// cancelling it puts that stock back, so an order always changes several aggregates at
/// once. That is exactly the write a unit of work has to make atomic.
/// </summary>
public sealed class Order : Entity
{
    public const int MaxEmailLength = 320;

    private readonly List<OrderLine> _lines = [];

    private Order(Guid id, string customerEmail, DateTimeOffset placedAt)
        : base(id)
    {
        CustomerEmail = customerEmail;
        PlacedAt = placedAt;
        Status = OrderStatus.Placed;
    }

    private Order()
    {
        CustomerEmail = string.Empty;
    }

    public string CustomerEmail { get; private set; }

    public DateTimeOffset PlacedAt { get; private set; }

    public OrderStatus Status { get; private set; }

    public IReadOnlyList<OrderLine> Lines => _lines;

    public decimal Total => _lines.Sum(line => line.LineTotal);

    /// <summary>Lower-cased, trimmed address; orders are looked up by it.</summary>
    public static string NormalizeEmail(string email)
    {
        ArgumentNullException.ThrowIfNull(email);
        return email.Trim().ToLowerInvariant();
    }

    /// <summary>
    /// Creates an order and reserves stock for each item. The unit price is copied onto the
    /// line, so later price changes don't alter what the customer was charged.
    /// </summary>
    /// <exception cref="InsufficientStockException">Any item is short. Products reserved
    /// before the failing one have already been changed in memory; the caller's unit of work
    /// must be discarded, not committed.</exception>
    public static Order Place(Guid id, string customerEmail, DateTimeOffset placedAt, IEnumerable<(Product Product, int Quantity)> items)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(customerEmail);
        ArgumentNullException.ThrowIfNull(items);
        var email = NormalizeEmail(customerEmail);
        if (email.Length > MaxEmailLength || !email.Contains('@', StringComparison.Ordinal))
        {
            throw new ArgumentException("A valid customer email is required.", nameof(customerEmail));
        }

        var order = new Order(id, email, placedAt);
        foreach (var (product, quantity) in items)
        {
            ArgumentNullException.ThrowIfNull(product);
            if (order._lines.Any(line => line.ProductId == product.Id))
            {
                throw new ArgumentException($"Product {product.Sku} appears more than once.", nameof(items));
            }

            product.Reserve(quantity);
            order._lines.Add(new OrderLine(product.Id, product.Sku, quantity, product.UnitPrice));
        }

        if (order._lines.Count == 0)
        {
            throw new ArgumentException("An order needs at least one line.", nameof(items));
        }

        return order;
    }

    /// <summary>Cancels the order and restocks every line.</summary>
    /// <param name="products">The order's products, keyed by id; every line's product must be present.</param>
    public void Cancel(IReadOnlyDictionary<Guid, Product> products)
    {
        ArgumentNullException.ThrowIfNull(products);
        if (Status != OrderStatus.Placed)
        {
            throw new InvalidOrderStateException(Id, Status, "cancel");
        }

        var missing = _lines.Where(line => !products.ContainsKey(line.ProductId)).Select(line => line.Sku).ToList();
        if (missing.Count > 0)
        {
            throw new ArgumentException($"Products missing for lines: {string.Join(", ", missing)}.", nameof(products));
        }

        foreach (var line in _lines)
        {
            products[line.ProductId].Restock(line.Quantity);
        }

        Status = OrderStatus.Cancelled;
        Touch();
    }
}

/// <summary>One product on an order, with the price as it was when the order was placed.</summary>
public sealed class OrderLine
{
    internal OrderLine(Guid productId, string sku, int quantity, decimal unitPrice)
    {
        ProductId = productId;
        Sku = sku;
        Quantity = quantity;
        UnitPrice = unitPrice;
    }

    private OrderLine()
    {
        Sku = string.Empty;
    }

    public Guid ProductId { get; private set; }

    public string Sku { get; private set; }

    public int Quantity { get; private set; }

    public decimal UnitPrice { get; private set; }

    public decimal LineTotal => UnitPrice * Quantity;
}
