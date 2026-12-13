using Shop.Domain;

namespace Shop.Tests.Support;

/// <summary>A clock that only moves when told to.</summary>
public sealed class ManualTimeProvider(DateTimeOffset start) : TimeProvider
{
    private DateTimeOffset _now = start;

    public ManualTimeProvider()
        : this(new DateTimeOffset(2026, 12, 1, 9, 0, 0, TimeSpan.Zero))
    {
    }

    public override DateTimeOffset GetUtcNow() => _now;

    public void Advance(TimeSpan by) => _now += by;
}

/// <summary>Object mother for domain objects with sensible defaults.</summary>
public static class Make
{
    public static readonly DateTimeOffset Now = new(2026, 12, 1, 9, 0, 0, TimeSpan.Zero);

    public static Product Product(string sku = "SKU-1", decimal price = 10.00m, int stock = 10, string? name = null) =>
        new(Guid.NewGuid(), sku, name ?? $"Product {sku}", price, stock);

    public static Order Order(string email, params (Product Product, int Quantity)[] items) =>
        Shop.Domain.Order.Place(Guid.NewGuid(), email, Now, items);

    public static Order Order(string email, DateTimeOffset placedAt, params (Product Product, int Quantity)[] items) =>
        Shop.Domain.Order.Place(Guid.NewGuid(), email, placedAt, items);
}
