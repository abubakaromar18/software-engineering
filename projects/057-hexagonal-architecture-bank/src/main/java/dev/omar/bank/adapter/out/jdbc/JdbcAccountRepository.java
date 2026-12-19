package dev.omar.bank.adapter.out.jdbc;

import dev.omar.bank.application.port.out.AccountRepository;
import dev.omar.bank.application.port.out.ConcurrentUpdateException;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.Money;
import java.sql.PreparedStatement;
import java.sql.ResultSet;
import java.sql.SQLException;
import java.util.Objects;
import java.util.Optional;

/** Accounts table with optimistic locking: {@code UPDATE ... WHERE version = ?}. */
public final class JdbcAccountRepository implements AccountRepository {

    private final JdbcTransactionManager tx;

    public JdbcAccountRepository(JdbcTransactionManager tx) {
        this.tx = Objects.requireNonNull(tx, "tx");
    }

    @Override
    public Optional<Account> findById(AccountId id) {
        String sql = "SELECT id, owner, balance, overdraft_limit, version FROM accounts WHERE id = ?";
        try (PreparedStatement ps = tx.connection().prepareStatement(sql)) {
            ps.setString(1, id.value());
            try (ResultSet rs = ps.executeQuery()) {
                return rs.next() ? Optional.of(map(rs)) : Optional.empty();
            }
        } catch (SQLException e) {
            throw new PersistenceException("could not load account " + id, e);
        }
    }

    @Override
    public Account insert(Account account) {
        if (account.version() != 0) {
            throw new IllegalArgumentException("only unsaved (version 0) accounts can be inserted");
        }
        String sql = "INSERT INTO accounts (id, owner, balance, overdraft_limit, version) VALUES (?, ?, ?, ?, 1)";
        try (PreparedStatement ps = tx.connection().prepareStatement(sql)) {
            ps.setString(1, account.id().value());
            ps.setString(2, account.owner());
            ps.setBigDecimal(3, account.balance().amount());
            ps.setBigDecimal(4, account.overdraftLimit().amount());
            ps.executeUpdate();
            return account.withVersion(1);
        } catch (SQLException e) {
            throw new PersistenceException("could not insert account " + account.id(), e);
        }
    }

    @Override
    public Account update(Account account) {
        String sql = "UPDATE accounts SET owner = ?, balance = ?, overdraft_limit = ?, version = version + 1"
                + " WHERE id = ? AND version = ?";
        try (PreparedStatement ps = tx.connection().prepareStatement(sql)) {
            ps.setString(1, account.owner());
            ps.setBigDecimal(2, account.balance().amount());
            ps.setBigDecimal(3, account.overdraftLimit().amount());
            ps.setString(4, account.id().value());
            ps.setLong(5, account.version());
            if (ps.executeUpdate() != 1) {
                throw new ConcurrentUpdateException("account " + account.id() + " was modified or removed concurrently");
            }
            return account.withVersion(account.version() + 1);
        } catch (SQLException e) {
            throw new PersistenceException("could not update account " + account.id(), e);
        }
    }

    private static Account map(ResultSet rs) throws SQLException {
        return new Account(
                new AccountId(rs.getString("id")),
                rs.getString("owner"),
                new Money(rs.getBigDecimal("balance")),
                new Money(rs.getBigDecimal("overdraft_limit")),
                rs.getLong("version"));
    }
}
