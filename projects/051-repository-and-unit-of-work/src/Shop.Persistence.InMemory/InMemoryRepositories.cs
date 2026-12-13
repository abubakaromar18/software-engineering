using Shop.Application.Abstractions;
using Shop.Domain;

namespace Shop.Persistence.InMemory;

internal sealed class InMemoryProductRepository(InMemoryUnitOfWork unitOfWork) : IProductRepository
{
    public Task<Product?> FindAsync(Guid id, CancellationToken cancellationToken = default) =>
        Task.FromResult(unitOfWork.Find<Product>(id));

    public Task<IReadOnlyList<Product>> FindBySkusAsync(IReadOnlyCollection<string> skus, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(skus);
        var wanted = skus.ToHashSet(StringComparer.Ordinal);
        return Task.FromResult(unitOfWork.Query<Product>(product => wanted.Contains(product.Sku)));
    }

    public Task<IReadOnlyList<Product>> ListAsync(CancellationToken cancellationToken = default) =>
        Task.FromResult<IReadOnlyList<Product>>(
            unitOfWork.Query<Product>(_ => true).OrderBy(product => product.Sku, StringComparer.Ordinal).ToList());

    public void Add(Product product) => unitOfWork.Add(product);
}

internal sealed class InMemoryOrderRepository(InMemoryUnitOfWork unitOfWork) : IOrderRepository
{
    public Task<Order?> FindAsync(Guid id, CancellationToken cancellationToken = default) =>
        Task.FromResult(unitOfWork.Find<Order>(id));

    public Task<IReadOnlyList<Order>> ListByCustomerAsync(string customerEmail, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(customerEmail);
        return Task.FromResult<IReadOnlyList<Order>>(
            unitOfWork.Query<Order>(order => order.CustomerEmail == customerEmail).OrderBy(order => order.PlacedAt).ToList());
    }

    public void Add(Order order) => unitOfWork.Add(order);
}
