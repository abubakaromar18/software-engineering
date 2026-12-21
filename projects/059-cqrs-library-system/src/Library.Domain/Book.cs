namespace Library.Domain;

public sealed record BookState(Isbn Isbn, string Title, string Author, int TotalCopies, int OnLoan)
{
    public int Available => TotalCopies - OnLoan;
}

/// <summary>A catalogue title and its stock of physical copies.</summary>
public sealed class Book : AggregateRoot<BookState>
{
    public const int MaxCopies = 1_000;
    public const int MaxTextLength = 200;

    private Book(BookState state, long version)
        : base(state, version)
    {
    }

    public override string StreamId => StreamIdFor(State.Isbn);

    public static string StreamIdFor(Isbn isbn) => $"book-{isbn}";

    public static Book Rehydrate(BookState state, long version) => new(state, version);

    public static Book Add(Isbn isbn, string title, string author, int copies, DateTimeOffset now)
    {
        title = RequireText(title, nameof(title));
        author = RequireText(author, nameof(author));
        RequireCopies(copies);

        var book = new Book(new BookState(isbn, title, author, copies, OnLoan: 0), version: 0);
        book.Raise(new BookAdded(isbn, title, author, copies, now));
        return book;
    }

    public void AddCopies(int count, DateTimeOffset now)
    {
        if (count < 1)
        {
            throw new DomainException(DomainErrors.InvalidCopies, "At least one copy must be added.");
        }

        var total = State.TotalCopies + count;
        RequireCopies(total);
        Mutate(State with { TotalCopies = total });
        Raise(new CopiesAdded(State.Isbn, count, total, now));
    }

    /// <summary>
    /// Takes a copy off the shelf. Internal: only <see cref="Member.Borrow"/> may lend,
    /// which keeps the "stock never goes negative" and "member limits" rules together.
    /// The loan event is raised by the member, so this changes state without an event.
    /// </summary>
    internal void Lend()
    {
        if (State.Available <= 0)
        {
            throw new DomainException(DomainErrors.NoCopiesAvailable, $"No copies of '{State.Title}' are available.");
        }

        Mutate(State with { OnLoan = State.OnLoan + 1 });
    }

    internal void TakeBack()
    {
        if (State.OnLoan == 0)
        {
            throw new InvalidOperationException($"Book {State.Isbn} has no copies on loan.");
        }

        Mutate(State with { OnLoan = State.OnLoan - 1 });
    }

    private static string RequireText(string? value, string field)
    {
        var trimmed = value?.Trim();
        return string.IsNullOrEmpty(trimmed) || trimmed.Length > MaxTextLength
            ? throw new DomainException(DomainErrors.InvalidBook, $"Book {field} must be 1–{MaxTextLength} characters.")
            : trimmed;
    }

    private static void RequireCopies(int copies)
    {
        if (copies is < 1 or > MaxCopies)
        {
            throw new DomainException(DomainErrors.InvalidCopies, $"A title must have 1–{MaxCopies} copies.");
        }
    }
}
