namespace Shop.Domain;

/// <summary>A business rule was violated. The operation must not be persisted.</summary>
public abstract class DomainException(string message) : Exception(message);

public sealed class InsufficientStockException(string sku, int requested, int available)
    : DomainException($"Cannot reserve {requested} x {sku}: only {available} in stock.")
{
    public string Sku { get; } = sku;

    public int Requested { get; } = requested;

    public int Available { get; } = available;
}

public sealed class InvalidOrderStateException(Guid orderId, OrderStatus status, string attempted)
    : DomainException($"Order {orderId} is {status}; cannot {attempted}.")
{
    public Guid OrderId { get; } = orderId;

    public OrderStatus Status { get; } = status;
}
