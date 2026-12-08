namespace CustomerApi.Domain;

/// <summary>
/// Thread-safe in-memory store, seeded with a few customers so the API is useful out of the box.
/// A single lock keeps insertion order and the email-uniqueness check atomic; contention is
/// irrelevant at demo scale.
/// </summary>
public sealed class InMemoryCustomerRepository : ICustomerRepository
{
    public static readonly Guid AdaId = Guid.Parse("8a1c3f0e-0001-4c5e-9a1b-000000000001");
    public static readonly Guid GraceId = Guid.Parse("8a1c3f0e-0002-4c5e-9a1b-000000000002");
    public static readonly Guid LinusId = Guid.Parse("8a1c3f0e-0003-4c5e-9a1b-000000000003");

    private readonly object _gate = new();
    private readonly List<Customer> _customers =
    [
        new(AdaId, "Ada", "Lovelace", "ada@example.com", CustomerTier.Platinum, new DateOnly(2019, 3, 14)),
        new(GraceId, "Grace", "Hopper", "grace@example.com", CustomerTier.Gold, new DateOnly(2021, 9, 9)),
        new(LinusId, "Linus", "Torvalds", "linus@example.com", CustomerTier.Standard, new DateOnly(2024, 1, 2)),
    ];

    private readonly TimeProvider _time;

    public InMemoryCustomerRepository(TimeProvider time) => _time = time;

    public int Count()
    {
        lock (_gate)
        {
            return _customers.Count;
        }
    }

    public IReadOnlyList<Customer> List(int offset, int limit)
    {
        ArgumentOutOfRangeException.ThrowIfNegative(offset);
        ArgumentOutOfRangeException.ThrowIfNegative(limit);
        lock (_gate)
        {
            return _customers.Skip(offset).Take(limit).ToList();
        }
    }

    public Customer? Find(Guid id)
    {
        lock (_gate)
        {
            return _customers.Find(c => c.Id == id);
        }
    }

    public Customer? TryAdd(NewCustomer customer)
    {
        ArgumentNullException.ThrowIfNull(customer);
        lock (_gate)
        {
            if (_customers.Exists(c => c.Email.Equals(customer.Email, StringComparison.OrdinalIgnoreCase)))
            {
                return null;
            }

            var created = new Customer(
                Guid.NewGuid(),
                customer.GivenName,
                customer.FamilyName,
                customer.Email,
                customer.Tier,
                DateOnly.FromDateTime(_time.GetUtcNow().UtcDateTime));
            _customers.Add(created);
            return created;
        }
    }
}
