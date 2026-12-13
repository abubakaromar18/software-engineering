using Shop.Domain;

namespace Shop.Application.Abstractions;

// Repositories are collection-like and aggregate-specific: they expose the queries the use
// cases need, not IQueryable. Nothing here saves anything — Add only registers a new
// aggregate with the unit of work, and changes to loaded aggregates are tracked by it.
// Implementations return the same instance for the same id within one unit of work
// (identity map), so two lookups can never disagree about an aggregate's state.

public interface IProductRepository
{
    Task<Product?> FindAsync(Guid id, CancellationToken cancellationToken = default);

    /// <summary>Products whose SKU is in <paramref name="skus"/> (already normalised); unknown SKUs are simply absent.</summary>
    Task<IReadOnlyList<Product>> FindBySkusAsync(IReadOnlyCollection<string> skus, CancellationToken cancellationToken = default);

    /// <summary>All products, ordered by SKU (ordinal).</summary>
    Task<IReadOnlyList<Product>> ListAsync(CancellationToken cancellationToken = default);

    void Add(Product product);
}

public interface IOrderRepository
{
    Task<Order?> FindAsync(Guid id, CancellationToken cancellationToken = default);

    /// <summary>The customer's orders, oldest first. <paramref name="customerEmail"/> is already normalised.</summary>
    Task<IReadOnlyList<Order>> ListByCustomerAsync(string customerEmail, CancellationToken cancellationToken = default);

    void Add(Order order);
}
