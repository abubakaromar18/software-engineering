using Library.Domain;
using Library.Messaging;

namespace Library.WriteModel;

/// <summary>
/// Write-side use cases. Each handler follows the same shape: load the aggregates it
/// needs, call one domain method, save atomically, return the log position.
/// </summary>
public sealed class CommandHandlers :
    ICommandHandler<AddBook>,
    ICommandHandler<AddCopies>,
    ICommandHandler<RegisterMember>,
    ICommandHandler<BorrowBook>,
    ICommandHandler<RenewLoan>,
    ICommandHandler<ReturnBook>
{
    private readonly IWriteStore _store;
    private readonly LoanPolicy _policy;
    private readonly TimeProvider _clock;

    public CommandHandlers(IWriteStore store, LoanPolicy policy, TimeProvider clock)
    {
        _store = store ?? throw new ArgumentNullException(nameof(store));
        _policy = policy ?? throw new ArgumentNullException(nameof(policy));
        _clock = clock ?? throw new ArgumentNullException(nameof(clock));
    }

    public async Task<CommandResult> HandleAsync(AddBook command, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        var isbn = Isbn.Parse(command.Isbn);
        if (await _store.FindBookAsync(isbn, cancellationToken) is not null)
        {
            throw new DomainException(DomainErrors.InvalidBook, $"A book with ISBN {isbn} is already in the catalogue.");
        }

        var book = Book.Add(isbn, command.Title, command.Author, command.Copies, _clock.GetUtcNow());
        return await SaveAsync(cancellationToken, book);
    }

    public async Task<CommandResult> HandleAsync(AddCopies command, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        var book = await RequireBookAsync(Isbn.Parse(command.Isbn), cancellationToken);
        book.AddCopies(command.Count, _clock.GetUtcNow());
        return await SaveAsync(cancellationToken, book);
    }

    public async Task<CommandResult> HandleAsync(RegisterMember command, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        var id = MemberId.Parse(command.MemberId);
        if (await _store.FindMemberAsync(id, cancellationToken) is not null)
        {
            throw new DomainException(DomainErrors.InvalidMember, $"Member {id} is already registered.");
        }

        var member = Member.Register(id, command.Name, _policy, _clock.GetUtcNow());
        return await SaveAsync(cancellationToken, member);
    }

    /// <summary>
    /// Changes two aggregates in one transaction. That is a deliberate trade-off: the
    /// stock check must be strongly consistent, and the in-process store makes a
    /// multi-aggregate commit cheap. Across services this would become a saga.
    /// </summary>
    public async Task<CommandResult> HandleAsync(BorrowBook command, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        var member = await RequireMemberAsync(MemberId.Parse(command.MemberId), cancellationToken);
        var book = await RequireBookAsync(Isbn.Parse(command.Isbn), cancellationToken);
        member.Borrow(book, new LoanId(command.LoanId), _policy, _clock.GetUtcNow());
        return await SaveAsync(cancellationToken, member, book);
    }

    public async Task<CommandResult> HandleAsync(RenewLoan command, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        var member = await RequireMemberAsync(MemberId.Parse(command.MemberId), cancellationToken);
        member.Renew(new LoanId(command.LoanId), _policy, _clock.GetUtcNow());
        return await SaveAsync(cancellationToken, member);
    }

    public async Task<CommandResult> HandleAsync(ReturnBook command, CancellationToken cancellationToken)
    {
        ArgumentNullException.ThrowIfNull(command);
        var member = await RequireMemberAsync(MemberId.Parse(command.MemberId), cancellationToken);
        var loanId = new LoanId(command.LoanId);
        var loan = member.FindLoan(loanId)
            ?? throw new DomainException(DomainErrors.LoanNotFound, $"{member.State.Name} has no loan {loanId}.");
        var book = await RequireBookAsync(loan.Isbn, cancellationToken);
        member.Return(loanId, book, _policy, _clock.GetUtcNow());
        return await SaveAsync(cancellationToken, member, book);
    }

    private async Task<Book> RequireBookAsync(Isbn isbn, CancellationToken cancellationToken) =>
        await _store.FindBookAsync(isbn, cancellationToken) ?? throw new NotFoundException("Book", isbn.Value);

    private async Task<Member> RequireMemberAsync(MemberId id, CancellationToken cancellationToken) =>
        await _store.FindMemberAsync(id, cancellationToken) ?? throw new NotFoundException("Member", id.Value);

    private async Task<CommandResult> SaveAsync(CancellationToken cancellationToken, params AggregateRoot[] aggregates) =>
        new(await _store.SaveAsync(aggregates, cancellationToken));
}
