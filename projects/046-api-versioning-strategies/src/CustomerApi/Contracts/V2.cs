using CustomerApi.Domain;

namespace CustomerApi.Contracts.V2;

/// <summary>
/// Breaking changes from v1, each a reason to bump the major version:
/// <c>name</c> becomes an object, <c>tier</c> and <c>customerSince</c> are added, and lists
/// are wrapped in a page envelope (a bare JSON array can never grow metadata).
/// </summary>
public sealed record CustomerV2(Guid Id, PersonNameV2 Name, string Email, CustomerTier Tier, DateOnly CustomerSince)
{
    public static CustomerV2 From(Customer customer)
    {
        ArgumentNullException.ThrowIfNull(customer);
        return new CustomerV2(
            customer.Id,
            new PersonNameV2(customer.GivenName, customer.FamilyName),
            customer.Email,
            customer.Tier,
            customer.CustomerSince);
    }
}

public sealed record PersonNameV2(string Given, string Family);

public sealed record CustomerPageV2(IReadOnlyList<CustomerV2> Items, int Offset, int Limit, int Total);

/// <summary>Request body for <c>POST /customers</c> (v2 only). Fields are nullable so validation can report all problems at once.</summary>
public sealed record CreateCustomerV2(string? GivenName, string? FamilyName, string? Email, CustomerTier? Tier)
{
    public Dictionary<string, string[]> Validate()
    {
        var errors = new Dictionary<string, string[]>();
        if (string.IsNullOrWhiteSpace(GivenName))
        {
            errors["givenName"] = ["Required."];
        }

        if (string.IsNullOrWhiteSpace(FamilyName))
        {
            errors["familyName"] = ["Required."];
        }

        // Deliberately shallow: real address validation means sending a confirmation email.
        if (string.IsNullOrWhiteSpace(Email) || Email.IndexOf('@', StringComparison.Ordinal) is <= 0 || Email.EndsWith('@'))
        {
            errors["email"] = ["A valid email address is required."];
        }

        return errors;
    }

    /// <summary>Call only after <see cref="Validate"/> returned no errors.</summary>
    public NewCustomer ToDomain() =>
        new(GivenName!.Trim(), FamilyName!.Trim(), Email!.Trim(), Tier ?? CustomerTier.Standard);
}
