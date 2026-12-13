using Shop.Application.Abstractions;
using Shop.Domain;

namespace Shop.Application;

/// <summary>Order use cases. Each public method is one business transaction.</summary>
public sealed class OrderService
{
    private readonly UnitOfWorkRunner _runner;
    private readonly TimeProvider _clock;

    public OrderService(UnitOfWorkRunner runner, TimeProvider clock)
    {
        ArgumentNullException.ThrowIfNull(runner);
        ArgumentNullException.ThrowIfNull(clock);
        _runner = runner;
        _clock = clock;
    }

    /// <summary>
    /// Reserves stock for every item and records the order, all or nothing. Repeated SKUs
    /// are merged into one line.
    /// </summary>
    /// <returns>The new order's id.</returns>
    /// <exception cref="InvalidCommandException">Bad input or unknown SKUs.</exception>
    /// <exception cref="InsufficientStockException">An item is short; nothing was changed.</exception>
    public Task<Guid> PlaceOrderAsync(PlaceOrder command, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(command);
        var items = MergeItems(command);

        // The id is chosen once, outside the retry loop, so every attempt creates the same order.
        var orderId = Guid.NewGuid();
        return _runner.ExecuteAsync(
            async (unitOfWork, ct) =>
            {
                var products = await unitOfWork.Products.FindBySkusAsync(items.Keys, ct).ConfigureAwait(false);
                var bySku = products.ToDictionary(product => product.Sku, StringComparer.Ordinal);
                var unknown = items.Keys.Where(sku => !bySku.ContainsKey(sku)).Order(StringComparer.Ordinal).ToList();
                if (unknown.Count > 0)
                {
                    throw new InvalidCommandException($"Unknown SKU(s): {string.Join(", ", unknown)}.");
                }

                Order order;
                try
                {
                    order = Order.Place(
                        orderId,
                        command.CustomerEmail,
                        _clock.GetUtcNow(),
                        items.Select(item => (bySku[item.Key], item.Value)));
                }
                catch (ArgumentException ex)
                {
                    throw new InvalidCommandException(ex.Message, ex);
                }

                unitOfWork.Orders.Add(order);
                return order.Id;
            },
            cancellationToken);
    }

    /// <summary>Cancels a placed order and returns its stock, atomically.</summary>
    /// <exception cref="NotFoundException">No such order.</exception>
    /// <exception cref="InvalidOrderStateException">The order is already cancelled.</exception>
    public Task CancelOrderAsync(Guid orderId, CancellationToken cancellationToken = default) =>
        _runner.ExecuteAsync(
            async (unitOfWork, ct) =>
            {
                var order = await unitOfWork.Orders.FindAsync(orderId, ct).ConfigureAwait(false)
                    ?? throw new NotFoundException($"Order {orderId} does not exist.");
                var skus = order.Lines.Select(line => line.Sku).ToList();
                var products = await unitOfWork.Products.FindBySkusAsync(skus, ct).ConfigureAwait(false);
                order.Cancel(products.ToDictionary(product => product.Id));
            },
            cancellationToken);

    public Task<OrderSummary?> GetOrderAsync(Guid orderId, CancellationToken cancellationToken = default) =>
        _runner.QueryAsync(
            async (unitOfWork, ct) =>
            {
                var order = await unitOfWork.Orders.FindAsync(orderId, ct).ConfigureAwait(false);
                return order is null ? null : OrderSummary.From(order);
            },
            cancellationToken);

    public Task<IReadOnlyList<OrderSummary>> ListOrdersAsync(string customerEmail, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(customerEmail);
        var email = Order.NormalizeEmail(customerEmail);
        return _runner.QueryAsync<IReadOnlyList<OrderSummary>>(
            async (unitOfWork, ct) =>
            {
                var orders = await unitOfWork.Orders.ListByCustomerAsync(email, ct).ConfigureAwait(false);
                return orders.Select(OrderSummary.From).ToList();
            },
            cancellationToken);
    }

    private static Dictionary<string, int> MergeItems(PlaceOrder command)
    {
        if (command.Items is null || command.Items.Count == 0)
        {
            throw new InvalidCommandException("An order needs at least one item.");
        }

        var merged = new Dictionary<string, int>(StringComparer.Ordinal);
        foreach (var item in command.Items)
        {
            if (string.IsNullOrWhiteSpace(item.Sku))
            {
                throw new InvalidCommandException("Every item needs a SKU.");
            }

            if (item.Quantity <= 0)
            {
                throw new InvalidCommandException($"Quantity for {item.Sku} must be positive.");
            }

            var sku = Product.NormalizeSku(item.Sku);
            merged[sku] = checked(merged.GetValueOrDefault(sku) + item.Quantity);
        }

        return merged;
    }
}
