package dev.omar.bank.application.service;

import dev.omar.bank.application.port.in.AccountNotFoundException;
import dev.omar.bank.application.port.in.BankingOperations;
import dev.omar.bank.application.port.in.ConflictException;
import dev.omar.bank.application.port.out.AccountRepository;
import dev.omar.bank.application.port.out.ConcurrentUpdateException;
import dev.omar.bank.application.port.out.IdGenerator;
import dev.omar.bank.application.port.out.LedgerRepository;
import dev.omar.bank.application.port.out.TransactionManager;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.DomainException;
import dev.omar.bank.domain.InvalidAmountException;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.LedgerEntry.EntryType;
import dev.omar.bank.domain.Money;
import java.time.Clock;
import java.time.Duration;
import java.util.List;
import java.util.Objects;
import java.util.function.Supplier;

/**
 * The application core. Implements every driving port using only driven ports, so it has no idea
 * whether it is being called over HTTP or from a terminal, or whether data lives in a HashMap or a
 * database.
 *
 * <p>Responsibilities: transaction boundaries, optimistic-lock retries, ledger bookkeeping and
 * write ordering. Business rules themselves live in {@link Account}.
 */
public final class BankService implements BankingOperations {

    private final AccountRepository accounts;
    private final LedgerRepository ledger;
    private final TransactionManager transactions;
    private final IdGenerator ids;
    private final Clock clock;
    private final RetryPolicy retryPolicy;

    public BankService(
            AccountRepository accounts,
            LedgerRepository ledger,
            TransactionManager transactions,
            IdGenerator ids,
            Clock clock) {
        this(accounts, ledger, transactions, ids, clock, RetryPolicy.DEFAULT);
    }

    public BankService(
            AccountRepository accounts,
            LedgerRepository ledger,
            TransactionManager transactions,
            IdGenerator ids,
            Clock clock,
            RetryPolicy retryPolicy) {
        this.accounts = Objects.requireNonNull(accounts, "accounts");
        this.ledger = Objects.requireNonNull(ledger, "ledger");
        this.transactions = Objects.requireNonNull(transactions, "transactions");
        this.ids = Objects.requireNonNull(ids, "ids");
        this.clock = Objects.requireNonNull(clock, "clock");
        this.retryPolicy = Objects.requireNonNull(retryPolicy, "retryPolicy");
    }

    @Override
    public Account open(OpenAccountCommand command) {
        if (command.initialDeposit().isNegative()) {
            throw new InvalidAmountException("initial deposit must not be negative");
        }
        return transactions.inTransaction(() -> {
            Account account = Account.open(new AccountId(ids.next()), command.owner(), command.overdraftLimit());
            if (!command.initialDeposit().isPositive()) {
                return accounts.insert(account);
            }
            Account saved = accounts.insert(account.deposit(command.initialDeposit()));
            record(saved, EntryType.DEPOSIT, command.initialDeposit(), "initial-deposit");
            return saved;
        });
    }

    @Override
    public Account deposit(AccountId accountId, Money amount) {
        return withRetry(() -> transactions.inTransaction(() -> {
            Account saved = accounts.update(load(accountId).deposit(amount));
            record(saved, EntryType.DEPOSIT, amount, ids.next());
            return saved;
        }));
    }

    @Override
    public Account withdraw(AccountId accountId, Money amount) {
        return withRetry(() -> transactions.inTransaction(() -> {
            Account saved = accounts.update(load(accountId).withdraw(amount));
            record(saved, EntryType.WITHDRAWAL, amount, ids.next());
            return saved;
        }));
    }

    @Override
    public TransferReceipt transfer(TransferCommand command) {
        if (command.from().equals(command.to())) {
            throw new DomainException("cannot transfer an account to itself");
        }
        return withRetry(() -> transactions.inTransaction(() -> {
            Account debited = load(command.from()).withdraw(command.amount());
            Account credited = load(command.to()).deposit(command.amount());

            // Always write the lower id first. Two opposite transfers (A->B, B->A) then lock rows
            // in the same order, so a row-locking database cannot deadlock on them.
            Account savedFrom;
            Account savedTo;
            if (debited.id().compareTo(credited.id()) < 0) {
                savedFrom = accounts.update(debited);
                savedTo = accounts.update(credited);
            } else {
                savedTo = accounts.update(credited);
                savedFrom = accounts.update(debited);
            }

            String reference = ids.next();
            record(savedFrom, EntryType.TRANSFER_OUT, command.amount(), reference);
            record(savedTo, EntryType.TRANSFER_IN, command.amount(), reference);
            return new TransferReceipt(reference, savedFrom, savedTo);
        }));
    }

    @Override
    public Account account(AccountId accountId) {
        return transactions.inTransaction(() -> load(accountId));
    }

    @Override
    public List<LedgerEntry> statement(AccountId accountId) {
        return transactions.inTransaction(() -> {
            load(accountId); // distinguish "no such account" from "no entries yet"
            return List.copyOf(ledger.findByAccount(accountId));
        });
    }

    private Account load(AccountId id) {
        return accounts.findById(id).orElseThrow(() -> new AccountNotFoundException(id));
    }

    private void record(Account after, EntryType type, Money amount, String reference) {
        ledger.append(new LedgerEntry(ids.next(), after.id(), type, amount, after.balance(), clock.instant(), reference));
    }

    /**
     * Optimistic concurrency: re-run the whole unit of work (fresh reads included) when a version
     * check fails. Every attempt is its own transaction, so a failed one leaves nothing behind.
     */
    private <T> T withRetry(Supplier<T> unitOfWork) {
        ConcurrentUpdateException last = null;
        for (int attempt = 1; attempt <= retryPolicy.maxAttempts(); attempt++) {
            try {
                return unitOfWork.get();
            } catch (ConcurrentUpdateException e) {
                last = e;
                if (attempt < retryPolicy.maxAttempts()) {
                    sleep(retryPolicy.backoffAfter(attempt));
                }
            }
        }
        throw new ConflictException(
                "gave up after " + retryPolicy.maxAttempts() + " attempts; account is busy, retry later", last);
    }

    private static void sleep(Duration delay) {
        if (delay.isZero()) {
            return;
        }
        try {
            Thread.sleep(delay);
        } catch (InterruptedException e) {
            Thread.currentThread().interrupt();
            throw new ConflictException("interrupted while retrying", e);
        }
    }
}
