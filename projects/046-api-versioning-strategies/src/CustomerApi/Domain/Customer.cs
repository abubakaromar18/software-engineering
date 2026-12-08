namespace CustomerApi.Domain;

public enum CustomerTier
{
    Standard,
    Gold,
    Platinum,
}

/// <summary>
/// The one domain model behind every API version. Versions differ only in their contracts
/// (<c>Contracts/V1</c>, <c>Contracts/V2</c>), which map from this type; the domain never knows
/// that versions exist.
/// </summary>
public sealed record Customer(Guid Id, string GivenName, string FamilyName, string Email, CustomerTier Tier, DateOnly CustomerSince);

/// <summary>Data needed to create a customer; the repository assigns identity and timestamps.</summary>
public sealed record NewCustomer(string GivenName, string FamilyName, string Email, CustomerTier Tier);
