using CustomerApi.Domain;

namespace CustomerApi.Contracts.V1;

/// <summary>
/// The original contract: a single display name and nothing else. It cannot be changed without
/// breaking clients that parse <c>name</c>, which is exactly why v2 exists.
/// </summary>
public sealed record CustomerV1(Guid Id, string Name, string Email)
{
    public static CustomerV1 From(Customer customer)
    {
        ArgumentNullException.ThrowIfNull(customer);
        return new CustomerV1(customer.Id, $"{customer.GivenName} {customer.FamilyName}", customer.Email);
    }
}
