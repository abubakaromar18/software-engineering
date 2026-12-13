using Microsoft.EntityFrameworkCore;
using Shop.Application.Abstractions;
using Shop.Domain;

namespace Shop.Infrastructure.EfCore;

internal sealed class EfProductRepository(ShopDbContext db) : IProductRepository
{
    public Task<Product?> FindAsync(Guid id, CancellationToken cancellationToken = default) =>
        db.Products.FindAsync([id], cancellationToken).AsTask();

    public async Task<IReadOnlyList<Product>> FindBySkusAsync(IReadOnlyCollection<string> skus, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(skus);
        var wanted = skus.ToList();
        return await db.Products.Where(product => wanted.Contains(product.Sku)).ToListAsync(cancellationToken).ConfigureAwait(false);
    }

    public async Task<IReadOnlyList<Product>> ListAsync(CancellationToken cancellationToken = default) =>
        await db.Products.OrderBy(product => product.Sku).ToListAsync(cancellationToken).ConfigureAwait(false);

    public void Add(Product product) => db.Products.Add(product);
}

internal sealed class EfOrderRepository(ShopDbContext db) : IOrderRepository
{
    // FindAsync checks the change tracker first (identity map) and loads owned lines with the order.
    public Task<Order?> FindAsync(Guid id, CancellationToken cancellationToken = default) =>
        db.Orders.FindAsync([id], cancellationToken).AsTask();

    public async Task<IReadOnlyList<Order>> ListByCustomerAsync(string customerEmail, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(customerEmail);
        return await db.Orders
            .Where(order => order.CustomerEmail == customerEmail)
            .OrderBy(order => order.PlacedAt)
            .ToListAsync(cancellationToken)
            .ConfigureAwait(false);
    }

    public void Add(Order order) => db.Orders.Add(order);
}
