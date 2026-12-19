package dev.omar.bank.adapter.in.cli;

import dev.omar.bank.application.port.in.AccountNotFoundException;
import dev.omar.bank.application.port.in.BankingOperations;
import dev.omar.bank.application.port.in.ConflictException;
import dev.omar.bank.application.port.in.OpenAccountUseCase.OpenAccountCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferReceipt;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.DomainException;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.Money;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.PrintWriter;
import java.io.UncheckedIOException;
import java.util.List;
import java.util.Locale;
import java.util.Objects;
import java.util.logging.Level;
import java.util.logging.Logger;

/**
 * Driving adapter: a line-oriented REPL over the same use cases the REST adapter exposes. It reads
 * from any {@link BufferedReader} and writes to any {@link PrintWriter}, so tests drive it with
 * strings instead of a real terminal.
 */
public final class CliAdapter {

    private static final Logger LOG = Logger.getLogger(CliAdapter.class.getName());

    static final String HELP = """
            commands:
              open <owner> [initial-deposit] [overdraft-limit]   quote owners with spaces: "Ada Lovelace"
              deposit <account> <amount>
              withdraw <account> <amount>
              transfer <from> <to> <amount>
              balance <account>
              statement <account>
              help
              quit""";

    private final BankingOperations bank;
    private final BufferedReader in;
    private final PrintWriter out;
    private final boolean interactive;

    public CliAdapter(BankingOperations bank, BufferedReader in, PrintWriter out, boolean interactive) {
        this.bank = Objects.requireNonNull(bank, "bank");
        this.in = Objects.requireNonNull(in, "in");
        this.out = Objects.requireNonNull(out, "out");
        this.interactive = interactive;
    }

    /** Runs until {@code quit} or end of input. */
    public void run() {
        if (interactive) {
            out.println("hexagonal bank - type 'help' for commands");
        }
        try {
            while (true) {
                if (interactive) {
                    out.print("bank> ");
                    out.flush();
                }
                String line = in.readLine();
                if (line == null || !execute(line)) {
                    break;
                }
                out.flush();
            }
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        } finally {
            out.flush();
        }
    }

    /** Executes one line; returns {@code false} when the session should end. */
    boolean execute(String line) {
        try {
            List<String> words = CommandLine.tokenize(line);
            if (words.isEmpty()) {
                return true;
            }
            String command = words.getFirst().toLowerCase(Locale.ROOT);
            List<String> args = words.subList(1, words.size());
            switch (command) {
                case "open" -> open(args);
                case "deposit" -> {
                    arity(args, 2, "deposit <account> <amount>");
                    printAccount("deposited", bank.deposit(new AccountId(args.get(0)), Money.parse(args.get(1))));
                }
                case "withdraw" -> {
                    arity(args, 2, "withdraw <account> <amount>");
                    printAccount("withdrew", bank.withdraw(new AccountId(args.get(0)), Money.parse(args.get(1))));
                }
                case "transfer" -> transfer(args);
                case "balance" -> {
                    arity(args, 1, "balance <account>");
                    printAccount("balance", bank.account(new AccountId(args.get(0))));
                }
                case "statement" -> statement(args);
                case "help" -> out.println(HELP);
                case "quit", "exit" -> {
                    out.println("bye");
                    return false;
                }
                default -> out.println("error: unknown command '" + command + "' (try 'help')");
            }
        } catch (DomainException | AccountNotFoundException | ConflictException | IllegalArgumentException e) {
            out.println("error: " + e.getMessage());
        } catch (RuntimeException e) {
            LOG.log(Level.SEVERE, "command failed: " + line, e);
            out.println("error: unexpected failure, see log");
        }
        return true;
    }

    private void open(List<String> args) {
        if (args.isEmpty() || args.size() > 3) {
            throw new IllegalArgumentException("usage: open <owner> [initial-deposit] [overdraft-limit]");
        }
        Money initial = args.size() > 1 ? Money.parse(args.get(1)) : Money.ZERO;
        Money overdraft = args.size() > 2 ? Money.parse(args.get(2)) : Money.ZERO;
        Account account = bank.open(new OpenAccountCommand(args.get(0), initial, overdraft));
        out.printf("opened %s for %s, balance %s%n", account.id(), account.owner(), account.balance());
    }

    private void transfer(List<String> args) {
        arity(args, 3, "transfer <from> <to> <amount>");
        TransferReceipt receipt = bank.transfer(new TransferCommand(
                new AccountId(args.get(0)), new AccountId(args.get(1)), Money.parse(args.get(2))));
        out.printf("transferred %s (ref %s): %s now %s, %s now %s%n",
                args.get(2), receipt.reference(),
                receipt.from().id(), receipt.from().balance(),
                receipt.to().id(), receipt.to().balance());
    }

    private void statement(List<String> args) {
        arity(args, 1, "statement <account>");
        AccountId id = new AccountId(args.get(0));
        Account account = bank.account(id);
        List<LedgerEntry> entries = bank.statement(id);
        out.printf("statement for %s (%s)%n", account.id(), account.owner());
        if (entries.isEmpty()) {
            out.println("  (no entries)");
        }
        for (LedgerEntry e : entries) {
            String sign = switch (e.type()) {
                case DEPOSIT, TRANSFER_IN -> "+";
                case WITHDRAWAL, TRANSFER_OUT -> "-";
            };
            out.printf("  %-24s %-12s %s%10s  balance %10s%n",
                    e.occurredAt(), e.type(), sign, e.amount(), e.balanceAfter());
        }
        out.printf("  available %s (overdraft %s)%n", account.available(), account.overdraftLimit());
    }

    private void printAccount(String verb, Account account) {
        out.printf("%s: %s balance %s, available %s%n", verb, account.id(), account.balance(), account.available());
    }

    private static void arity(List<String> args, int expected, String usage) {
        if (args.size() != expected) {
            throw new IllegalArgumentException("usage: " + usage);
        }
    }
}
