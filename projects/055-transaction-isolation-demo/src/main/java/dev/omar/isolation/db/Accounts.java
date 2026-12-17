package dev.omar.isolation.db;

import java.sql.Connection;
import java.sql.SQLException;

/** SQL for the accounts table. The scripted experiments and the stress run use the same statements. */
public final class Accounts {

    public record Versioned(long balance, int version) {
    }

    private Accounts() {
    }

    public static long balance(Connection c, int id) throws SQLException {
        return Sql.one(c, row -> row.getLong(1), "SELECT balance FROM accounts WHERE id = ?", id);
    }

    /** Reads the balance and keeps every other writer out until the transaction ends. */
    public static long balanceForUpdate(Connection c, int id) throws SQLException {
        return Sql.one(c, row -> row.getLong(1), "SELECT balance FROM accounts WHERE id = ? FOR UPDATE", id);
    }

    /** Reads the balance, letting other readers lock it too but keeping writers out. */
    public static long balanceForShare(Connection c, int id) throws SQLException {
        return Sql.one(c, row -> row.getLong(1), "SELECT balance FROM accounts WHERE id = ? FOR SHARE", id);
    }

    public static Versioned versioned(Connection c, int id) throws SQLException {
        return Sql.one(c, row -> new Versioned(row.getLong(1), row.getInt(2)),
                "SELECT balance, version FROM accounts WHERE id = ?", id);
    }

    /** Overwrites the balance with a value computed by the client. Only safe if nothing changed since the read. */
    public static void setBalance(Connection c, int id, long balance) throws SQLException {
        requireOneRow(Sql.update(c, "UPDATE accounts SET balance = ? WHERE id = ?", balance, id), id);
    }

    /** Lets the server compute the new balance from the latest committed row. */
    public static void withdrawAtomically(Connection c, int id, long amount) throws SQLException {
        requireOneRow(Sql.update(c, "UPDATE accounts SET balance = balance - ? WHERE id = ?", amount, id), id);
    }

    /** Overwrites the balance only if the row is still at the version that was read. */
    public static void setBalanceIfUnchanged(Connection c, int id, long balance, int readVersion)
            throws SQLException {
        int updated = Sql.update(c,
                "UPDATE accounts SET balance = ?, version = version + 1 WHERE id = ? AND version = ?",
                balance, id, readVersion);
        if (updated == 0) {
            throw new StaleVersionException(id, readVersion);
        }
    }

    private static void requireOneRow(int updated, int id) throws SQLException {
        if (updated != 1) {
            throw new SQLException("no account with id " + id);
        }
    }
}
