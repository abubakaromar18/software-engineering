using Library.Domain;
using Library.Messaging;
using Library.ReadModel;
using Library.WriteModel;

namespace Library.Infrastructure;

public sealed record LibraryOptions
{
    public LoanPolicy Policy { get; init; } = LoanPolicy.Default;

    public ProjectionEngineOptions Projections { get; init; } = ProjectionEngineOptions.Default;

    /// <summary>How long a query with a MinPosition waits for the read model before answering stale.</summary>
    public TimeSpan ConsistencyTimeout { get; init; } = TimeSpan.FromSeconds(2);

    public int MaxConflictRetries { get; init; } = 5;
}

/// <summary>
/// Composition root: wires the write side and the read side to the same in-memory
/// database. This is the only type that knows about both models.
/// </summary>
public sealed class LibrarySystem : IAsyncDisposable
{
    private readonly CancellationTokenSource _shutdown = new();
    private Task? _projectionLoop;

    private LibrarySystem(TimeProvider clock, LibraryOptions options)
    {
        Database = new InMemoryWriteDatabase();

        var validators = new CommandValidators();
        var handlers = new CommandHandlers(Database, options.Policy, clock);
        Commands = new CommandBus()
            .Use(new ValidationMiddleware()
                .Register<AddBook>(validators)
                .Register<AddCopies>(validators)
                .Register<RegisterMember>(validators)
                .Register<BorrowBook>(validators)
                .Register<RenewLoan>(validators)
                .Register<ReturnBook>(validators))
            .Use(new RetryOnConflictMiddleware(options.MaxConflictRetries))
            .Register<AddBook>(handlers)
            .Register<AddCopies>(handlers)
            .Register<RegisterMember>(handlers)
            .Register<BorrowBook>(handlers)
            .Register<RenewLoan>(handlers)
            .Register<ReturnBook>(handlers);

        Catalog = new CatalogProjection();
        MemberLoans = new MemberLoansProjection();
        DueDates = new DueDateProjection();
        Projections = new ProjectionEngine(Database, [Catalog, MemberLoans, DueDates], options.Projections);

        var queries = new QueryHandlers(Projections, Catalog, MemberLoans, DueDates, clock, options.ConsistencyTimeout);
        Queries = new QueryBus()
            .Register<GetBook, ReadResult<BookAvailabilityView?>>(queries)
            .Register<SearchCatalog, ReadResult<Page<BookAvailabilityView>>>(queries)
            .Register<GetPopularBooks, ReadResult<IReadOnlyList<BookAvailabilityView>>>(queries)
            .Register<GetMemberLoans, ReadResult<MemberLoansView?>>(queries)
            .Register<GetOverdueLoans, ReadResult<IReadOnlyList<OverdueLoanView>>>(queries);
    }

    public CommandBus Commands { get; }

    public QueryBus Queries { get; }

    public ProjectionEngine Projections { get; }

    public InMemoryWriteDatabase Database { get; }

    public CatalogProjection Catalog { get; }

    public MemberLoansProjection MemberLoans { get; }

    public DueDateProjection DueDates { get; }

    public static LibrarySystem Create(TimeProvider clock, LibraryOptions? options = null)
    {
        ArgumentNullException.ThrowIfNull(clock);
        return new LibrarySystem(clock, options ?? new LibraryOptions());
    }

    /// <summary>Starts the background projection loop. Without it, read models only move on <see cref="ProjectionEngine.CatchUpAsync"/>.</summary>
    public void StartProjections()
    {
        if (_projectionLoop is not null)
        {
            throw new InvalidOperationException("Projections are already running.");
        }

        _projectionLoop = Task.Run(() => Projections.RunAsync(_shutdown.Token));
    }

    public async ValueTask DisposeAsync()
    {
        await _shutdown.CancelAsync();
        if (_projectionLoop is not null)
        {
            try
            {
                await _projectionLoop;
            }
            catch (OperationCanceledException)
            {
                // Expected: the loop ends by cancellation.
            }
        }

        Projections.Dispose();
        _shutdown.Dispose();
    }
}
