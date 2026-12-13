using Shop.Domain;

namespace Shop.Application;

/// <summary>Catalog and stock-keeping use cases.</summary>
public sealed class CatalogService
{
    private readonly UnitOfWorkRunner _runner;

    public CatalogService(UnitOfWorkRunner runner)
    {
        ArgumentNullException.ThrowIfNull(runner);
        _runner = runner;
    }

    /// <exception cref="InvalidCommandException">Invalid fields or a SKU that already exists.</exception>
    public Task<Guid> AddProductAsync(NewProduct command, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(command);
        Product product;
        try
        {
            product = new Product(Guid.NewGuid(), command.Sku, command.Name, command.UnitPrice, command.InitialStock);
        }
        catch (ArgumentException ex)
        {
            throw new InvalidCommandException(ex.Message, ex);
        }

        // Friendly check for the common case. The database's unique index on SKU remains the
        // real guarantee against two concurrent inserts of the same SKU.
        return _runner.ExecuteAsync(
            async (unitOfWork, ct) =>
            {
                var existing = await unitOfWork.Products.FindBySkusAsync([product.Sku], ct).ConfigureAwait(false);
                if (existing.Count > 0)
                {
                    throw new InvalidCommandException($"SKU {product.Sku} already exists.");
                }

                unitOfWork.Products.Add(product);
                return product.Id;
            },
            cancellationToken);
    }

    /// <exception cref="NotFoundException">Unknown SKU.</exception>
    public Task RestockAsync(string sku, int quantity, CancellationToken cancellationToken = default)
    {
        ArgumentNullException.ThrowIfNull(sku);
        if (quantity <= 0)
        {
            throw new InvalidCommandException("Restock quantity must be positive.");
        }

        var normalized = Product.NormalizeSku(sku);
        return _runner.ExecuteAsync(
            async (unitOfWork, ct) =>
            {
                var products = await unitOfWork.Products.FindBySkusAsync([normalized], ct).ConfigureAwait(false);
                var product = products.Count == 1 ? products[0] : throw new NotFoundException($"SKU {normalized} does not exist.");
                product.Restock(quantity);
            },
            cancellationToken);
    }

    public Task<IReadOnlyList<ProductSummary>> ListProductsAsync(CancellationToken cancellationToken = default) =>
        _runner.QueryAsync<IReadOnlyList<ProductSummary>>(
            async (unitOfWork, ct) =>
            {
                var products = await unitOfWork.Products.ListAsync(ct).ConfigureAwait(false);
                return products.Select(ProductSummary.From).ToList();
            },
            cancellationToken);
}
