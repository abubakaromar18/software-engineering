namespace CustomerApi.Domain;

public interface ICustomerRepository
{
    int Count();

    /// <summary>A page of customers in a stable order (oldest first).</summary>
    IReadOnlyList<Customer> List(int offset, int limit);

    Customer? Find(Guid id);

    /// <summary>Adds a customer; returns <c>null</c> if the email is already taken.</summary>
    Customer? TryAdd(NewCustomer customer);
}
