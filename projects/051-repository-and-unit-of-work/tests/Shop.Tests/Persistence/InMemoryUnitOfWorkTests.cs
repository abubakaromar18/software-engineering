using Shop.Application.Abstractions;
using Shop.Domain;
using Shop.Persistence.InMemory;
using Shop.Tests.Support;
using Xunit;

namespace Shop.Tests.Persistence;

/// <summary>Runs the shared contract against the in-memory double.</summary>
public class InMemoryUnitOfWorkContractTests : UnitOfWorkContract
{
    protected override Task<IUnitOfWorkFactory> CreateFactoryAsync() =>
        Task.FromResult<IUnitOfWorkFactory>(new InMemoryShopStore());
}

/// <summary>Behaviour specific to the double: isolation from the store and its test hooks.</summary>
public class InMemoryShopStoreTests
{
    private readonly InMemoryShopStore _store = new();

    [Fact]
    public void Seeded_entities_are_copied_not_shared()
    {
        var product = Make.Product(stock: 10);
        _store.Seed(product);

        product.Reserve(5);

        Assert.Equal(10, _store.Get<Product>(product.Id)!.StockOnHand);
    }

    [Fact]
    public void Seeding_a_duplicate_id_throws()
    {
        var product = Make.Product();
        _store.Seed(product);

        Assert.Throws<InvalidOperationException>(() => _store.Seed(product));
    }

    [Fact]
    public async Task Changes_after_commit_do_not_leak_into_the_store()
    {
        var product = Make.Product(stock: 10);
        _store.Seed(product);
        await using var unitOfWork = _store.Create();
        var loaded = await unitOfWork.Products.FindAsync(product.Id);
        loaded!.Reserve(1);
        await unitOfWork.CommitAsync();

        loaded.Reserve(1);

        Assert.Equal(9, _store.Get<Product>(product.Id)!.StockOnHand);
    }

    [Fact]
    public async Task Order_lines_are_deep_copied()
    {
        var product = Make.Product(stock: 10);
        _store.Seed(product);
        var order = Make.Order("ada@example.com", (product, 2));
        _store.Seed(order);

        await using var unitOfWork = _store.Create();
        var loaded = await unitOfWork.Orders.FindAsync(order.Id);

        Assert.NotSame(order.Lines[0], loaded!.Lines[0]);
        Assert.Equal(order.Total, loaded.Total);
    }

    [Fact]
    public async Task Commit_without_changes_is_a_no_op()
    {
        _store.Seed(Make.Product());
        await using var unitOfWork = _store.Create();
        await unitOfWork.Products.ListAsync();

        await unitOfWork.CommitAsync();

        Assert.Equal(0, _store.CommitCount);
    }

    [Fact]
    public async Task Update_simulates_an_external_writer()
    {
        var product = Make.Product(stock: 10);
        _store.Seed(product);
        await using var unitOfWork = _store.Create();
        var loaded = await unitOfWork.Products.FindAsync(product.Id);

        _store.Update<Product>(product.Id, p => p.Restock(1));
        loaded!.Reserve(1);

        await Assert.ThrowsAsync<ConcurrencyConflictException>(() => unitOfWork.CommitAsync());
        Assert.Equal(11, _store.Get<Product>(product.Id)!.StockOnHand);
    }

    [Fact]
    public void Update_of_unknown_entity_throws() =>
        Assert.Throws<KeyNotFoundException>(() => _store.Update<Product>(Guid.NewGuid(), p => p.Restock(1)));

    [Fact]
    public async Task Adding_an_id_twice_in_one_unit_of_work_throws()
    {
        var product = Make.Product();
        await using var unitOfWork = _store.Create();
        unitOfWork.Products.Add(product);

        Assert.Throws<InvalidOperationException>(() => unitOfWork.Products.Add(product));
    }

    [Fact]
    public async Task Inserting_an_id_that_was_committed_meanwhile_throws()
    {
        var product = Make.Product();
        await using var unitOfWork = _store.Create();
        unitOfWork.Products.Add(product);
        _store.Seed(product);

        await Assert.ThrowsAsync<InvalidOperationException>(() => unitOfWork.CommitAsync());
    }

    [Fact]
    public async Task A_disposed_unit_of_work_cannot_be_used()
    {
        var unitOfWork = _store.Create();
        await unitOfWork.DisposeAsync();

        await Assert.ThrowsAsync<ObjectDisposedException>(() => unitOfWork.Products.FindAsync(Guid.NewGuid()));
        await Assert.ThrowsAsync<ObjectDisposedException>(() => unitOfWork.CommitAsync());
    }
}
