using Library.Domain;
using Xunit;
using static Library.Tests.TestData;

namespace Library.Tests;

public class IsbnTests
{
    [Theory]
    [InlineData("978-0-13-235088-4", "9780132350884")]
    [InlineData("9780132350884", "9780132350884")]
    [InlineData("0-201-63361-2", "9780201633610")]
    [InlineData("097522980x", "9780975229804")]
    [InlineData(" 978 1 4493 7332 0 ", "9781449373320")]
    public void Parse_normalises_to_isbn13(string raw, string expected) =>
        Assert.Equal(expected, Isbn.Parse(raw).Value);

    [Theory]
    [InlineData("9780132350885")]
    [InlineData("0201633613")]
    [InlineData("97801323508")]
    [InlineData("X780132350884")]
    [InlineData("")]
    [InlineData("   ")]
    public void Invalid_isbns_are_rejected(string raw)
    {
        Assert.False(Isbn.TryParse(raw, out _));
        Assert.Equal(DomainErrors.InvalidIsbn, Assert.Throws<DomainException>(() => Isbn.Parse(raw)).Code);
    }

    [Fact]
    public void Isbn10_and_isbn13_spellings_are_equal() =>
        Assert.Equal(Isbn.Parse("0-201-63361-2"), Isbn.Parse("978-0-201-63361-0"));

    [Fact]
    public void Member_ids_are_case_insensitive_and_validated()
    {
        Assert.Equal(MemberId.Parse("ada-1"), MemberId.Parse(" ADA-1 "));
        Assert.False(MemberId.TryParse("ab", out _));
        Assert.False(MemberId.TryParse("has space", out _));
    }
}

public class BookTests
{
    [Fact]
    public void Adding_a_book_raises_BookAdded()
    {
        var book = Book.Add(IsbnOf(CleanCode), "  Clean Code ", "Robert C. Martin", 2, Start);

        Assert.Equal("Clean Code", book.State.Title);
        Assert.Equal(2, book.State.Available);
        Assert.Equal(0, book.Version);
        Assert.Equal(new BookAdded(IsbnOf(CleanCode), "Clean Code", "Robert C. Martin", 2, Start), Assert.Single(book.PendingEvents));
    }

    [Theory]
    [InlineData(0)]
    [InlineData(1001)]
    public void Copies_must_be_in_range(int copies) =>
        Assert.Equal(DomainErrors.InvalidCopies, Assert.Throws<DomainException>(() => Book.Add(IsbnOf(CleanCode), "T", "A", copies, Start)).Code);

    [Fact]
    public void Adding_copies_updates_total()
    {
        var book = Book.Add(IsbnOf(CleanCode), "Clean Code", "Robert C. Martin", 2, Start);
        book.AddCopies(3, Start);

        Assert.Equal(5, book.State.TotalCopies);
        Assert.IsType<CopiesAdded>(book.PendingEvents[^1]);
    }
}

public class MemberTests
{
    private readonly Book _cleanCode = Book.Add(IsbnOf(CleanCode), "Clean Code", "Robert C. Martin", 1, Start);
    private readonly Book _patterns = Book.Add(IsbnOf(DesignPatterns), "Design Patterns", "Erich Gamma", 5, Start);
    private readonly Book _ddia = Book.Add(IsbnOf(Ddia), "DDIA", "Martin Kleppmann", 5, Start);
    private readonly Member _ada = Member.Register(MemberIdOf("ADA-1"), "Ada", Policy, Start);

    [Fact]
    public void Borrowing_takes_a_copy_and_sets_the_due_date()
    {
        var loanId = LoanId.New();
        _ada.Borrow(_cleanCode, loanId, Policy, Start);

        Assert.Equal(0, _cleanCode.State.Available);
        Assert.Equal(new DateOnly(2026, 3, 16), _ada.FindLoan(loanId)!.DueOn);
        var borrowed = Assert.IsType<BookBorrowed>(_ada.PendingEvents[^1]);
        Assert.Equal("Clean Code", borrowed.Title);
    }

    [Fact]
    public void Cannot_borrow_when_no_copies_are_left()
    {
        _ada.Borrow(_cleanCode, LoanId.New(), Policy, Start);
        var alan = Member.Register(MemberIdOf("ALAN-2"), "Alan", Policy, Start);

        AssertRule(DomainErrors.NoCopiesAvailable, () => alan.Borrow(_cleanCode, LoanId.New(), Policy, Start));
    }

    [Fact]
    public void Loan_limit_is_enforced()
    {
        _ada.Borrow(_cleanCode, LoanId.New(), Policy, Start);
        _ada.Borrow(_patterns, LoanId.New(), Policy, Start);

        AssertRule(DomainErrors.LoanLimitReached, () => _ada.Borrow(_ddia, LoanId.New(), Policy, Start));
        Assert.Equal(5, _ddia.State.Available);
    }

    [Fact]
    public void Cannot_borrow_the_same_title_twice() =>
        AssertRule(DomainErrors.AlreadyBorrowed, () =>
        {
            _ada.Borrow(_patterns, LoanId.New(), Policy, Start);
            _ada.Borrow(_patterns, LoanId.New(), Policy, Start);
        });

    [Fact]
    public void Reusing_a_loan_id_is_rejected()
    {
        var loanId = LoanId.New();
        _ada.Borrow(_patterns, loanId, Policy, Start);

        AssertRule(DomainErrors.DuplicateLoan, () => _ada.Borrow(_ddia, loanId, Policy, Start));
    }

    [Fact]
    public void Overdue_loans_block_new_borrowing()
    {
        _ada.Borrow(_patterns, LoanId.New(), Policy, Start);

        AssertRule(DomainErrors.HasOverdueLoans, () => _ada.Borrow(_ddia, LoanId.New(), Policy, Start.AddDays(15)));
    }

    [Fact]
    public void Renewal_restarts_the_period_up_to_the_limit()
    {
        var loanId = LoanId.New();
        _ada.Borrow(_patterns, loanId, Policy, Start);
        _ada.Renew(loanId, Policy, Start.AddDays(10));

        Assert.Equal(new DateOnly(2026, 3, 26), _ada.FindLoan(loanId)!.DueOn);
        AssertRule(DomainErrors.RenewalLimitReached, () => _ada.Renew(loanId, Policy, Start.AddDays(11)));
    }

    [Fact]
    public void Overdue_loans_cannot_be_renewed()
    {
        var loanId = LoanId.New();
        _ada.Borrow(_patterns, loanId, Policy, Start);

        AssertRule(DomainErrors.LoanOverdue, () => _ada.Renew(loanId, Policy, Start.AddDays(20)));
    }

    [Theory]
    [InlineData(14, 0, 0)]
    [InlineData(17, 3, 1.5)]
    [InlineData(60, 46, 5)]
    public void Returning_charges_capped_late_fines(int daysLater, int expectedDaysLate, double expectedFine)
    {
        var loanId = LoanId.New();
        _ada.Borrow(_patterns, loanId, Policy, Start);

        var receipt = _ada.Return(loanId, _patterns, Policy, Start.AddDays(daysLater));

        Assert.Equal(new ReturnReceipt(expectedDaysLate, (decimal)expectedFine), receipt);
        Assert.Equal(5, _patterns.State.Available);
        Assert.Null(_ada.FindLoan(loanId));
    }

    [Fact]
    public void Returning_with_the_wrong_book_is_rejected()
    {
        var loanId = LoanId.New();
        _ada.Borrow(_patterns, loanId, Policy, Start);

        AssertRule(DomainErrors.WrongBook, () => _ada.Return(loanId, _ddia, Policy, Start));
        AssertRule(DomainErrors.LoanNotFound, () => _ada.Return(LoanId.New(), _patterns, Policy, Start));
    }

    private static void AssertRule(string code, Action action) =>
        Assert.Equal(code, Assert.Throws<DomainException>(action).Code);
}
