package dev.omar.bank.adapter.out.jdbc;

import dev.omar.bank.application.port.out.LedgerRepository;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.LedgerEntry;
import dev.omar.bank.domain.LedgerEntry.EntryType;
import dev.omar.bank.domain.Money;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.time.OffsetDateTime;
import java.time.ZoneOffset;
import java.util.ArrayList;
import java.util.List;
import java.util.Objects;

/** Append-only ledger table. An identity column ({@code seq}) preserves insertion order. */
public final class JdbcLedgerRepository implements LedgerRepository {

    private final JdbcTransactionManager tx;

    public JdbcLedgerRepository(JdbcTransactionManager tx) {
        this.tx = Objects.requireNonNull(tx, "tx");
    }

    @Override
    public void append(LedgerEntry entry) {
        String sql = "INSERT INTO ledger_entries (id, account_id, entry_type, amount, balance_after, occurred_at, reference)"
                + " VALUES (?, ?, ?, ?, ?, ?, ?)";
        try (PreparedStatement ps = tx.connection().prepareStatement(sql)) {
            ps.setString(1, entry.id());
            ps.setString(2, entry.accountId().value());
            ps.setString(3, entry.type().name());
            ps.setBigDecimal(4, entry.amount().amount());
            ps.setBigDecimal(5, entry.balanceAfter().amount());
            ps.setObject(6, OffsetDateTime.ofInstant(entry.occurredAt(), ZoneOffset.UTC));
            ps.setString(7, entry.reference());
            ps.executeUpdate();
        } catch (SQLException e) {
            throw new PersistenceException("could not append ledger entry " + entry.id(), e);
        }
    }

    @Override
    public List<LedgerEntry> findByAccount(AccountId accountId) {
        String sql = "SELECT id, account_id, entry_type, amount, balance_after, occurred_at, reference"
                + " FROM ledger_entries WHERE account_id = ? ORDER BY seq";
        try (PreparedStatement ps = tx.connection().prepareStatement(sql)) {
            ps.setString(1, accountId.value());
            try (ResultSet rs = ps.executeQuery()) {
                List<LedgerEntry> entries = new ArrayList<>();
                while (rs.next()) {
                    entries.add(new LedgerEntry(
                            rs.getString("id"),
                            new AccountId(rs.getString("account_id")),
                            EntryType.valueOf(rs.getString("entry_type")),
                            new Money(rs.getBigDecimal("amount")),
                            new Money(rs.getBigDecimal("balance_after")),
                            rs.getObject("occurred_at", OffsetDateTime.class).toInstant(),
                            rs.getString("reference")));
                }
                return entries;
            }
        } catch (SQLException e) {
            throw new PersistenceException("could not load ledger for " + accountId, e);
        }
    }
}
