namespace Shop.Domain;

/// <summary>A sellable item and its stock level. Stock never goes negative.</summary>
public sealed class Product : Entity
{
    public const int MaxSkuLength = 32;
    public const int MaxNameLength = 200;

    public Product(Guid id, string sku, string name, decimal unitPrice, int stockOnHand)
        : base(id)
    {
        ArgumentException.ThrowIfNullOrWhiteSpace(sku);
        ArgumentException.ThrowIfNullOrWhiteSpace(name);
        ArgumentOutOfRangeException.ThrowIfNegative(stockOnHand);
        if (sku.Length > MaxSkuLength)
        {
            throw new ArgumentException($"SKU must be at most {MaxSkuLength} characters.", nameof(sku));
        }

        if (name.Length > MaxNameLength)
        {
            throw new ArgumentException($"Name must be at most {MaxNameLength} characters.", nameof(name));
        }

        Sku = NormalizeSku(sku);
        Name = name.Trim();
        UnitPrice = ValidatePrice(unitPrice);
        StockOnHand = stockOnHand;
    }

    private Product()
    {
        Sku = string.Empty;
        Name = string.Empty;
    }

    public string Sku { get; private set; }

    public string Name { get; private set; }

    public decimal UnitPrice { get; private set; }

    public int StockOnHand { get; private set; }

    /// <summary>SKUs are case-insensitive identifiers, stored upper-case.</summary>
    public static string NormalizeSku(string sku)
    {
        ArgumentNullException.ThrowIfNull(sku);
        return sku.Trim().ToUpperInvariant();
    }

    /// <summary>Takes <paramref name="quantity"/> units out of stock for an order.</summary>
    public void Reserve(int quantity)
    {
        ArgumentOutOfRangeException.ThrowIfNegativeOrZero(quantity);
        if (quantity > StockOnHand)
        {
            throw new InsufficientStockException(Sku, quantity, StockOnHand);
        }

        StockOnHand -= quantity;
        Touch();
    }

    /// <summary>Puts units back into stock: a delivery, or a cancelled order's reservation.</summary>
    public void Restock(int quantity)
    {
        ArgumentOutOfRangeException.ThrowIfNegativeOrZero(quantity);
        StockOnHand = checked(StockOnHand + quantity);
        Touch();
    }

    public void Reprice(decimal unitPrice)
    {
        UnitPrice = ValidatePrice(unitPrice);
        Touch();
    }

    private static decimal ValidatePrice(decimal unitPrice)
    {
        ArgumentOutOfRangeException.ThrowIfNegative(unitPrice);
        if (decimal.Round(unitPrice, 2) != unitPrice)
        {
            throw new ArgumentException("Prices have at most two decimal places.", nameof(unitPrice));
        }

        return unitPrice;
    }
}
