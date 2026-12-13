using Microsoft.EntityFrameworkCore;
using Shop.Domain;

namespace Shop.Infrastructure.EfCore;

/// <summary>
/// EF Core session. A DbContext already *is* a unit of work with an identity map; the
/// adapter classes put the application's narrower interfaces in front of it so use cases
/// can't reach for IQueryable or EF-specific APIs.
/// </summary>
public sealed class ShopDbContext(DbContextOptions<ShopDbContext> options) : DbContext(options)
{
    public DbSet<Product> Products => Set<Product>();

    public DbSet<Order> Orders => Set<Order>();

    protected override void OnModelCreating(ModelBuilder modelBuilder) =>
        modelBuilder.ApplyConfigurationsFromAssembly(typeof(ShopDbContext).Assembly);
}
