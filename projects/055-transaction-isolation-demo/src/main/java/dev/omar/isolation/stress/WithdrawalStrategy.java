package dev.omar.isolation.stress;

import dev.omar.isolation.db.Accounts;
import dev.omar.isolation.db.IsolationLevel;
import java.sql.Connection;
import java.sql.SQLException;

/** Ways to take money out of an account when many clients do it at once. */
public enum WithdrawalStrategy {
    NAIVE("read-committed", IsolationLevel.READ_COMMITTED, false) {
        @Override
        void withdraw(Connection c, int account, long amount) throws SQLException {
            Accounts.setBalance(c, account, Accounts.balance(c, account) - amount);
        }
    },
    REPEATABLE_READ("repeatable-read + retry", IsolationLevel.REPEATABLE_READ, true) {
        @Override
        void withdraw(Connection c, int account, long amount) throws SQLException {
            Accounts.setBalance(c, account, Accounts.balance(c, account) - amount);
        }
    },
    SERIALIZABLE("serializable + retry", IsolationLevel.SERIALIZABLE, true) {
        @Override
        void withdraw(Connection c, int account, long amount) throws SQLException {
            Accounts.setBalance(c, account, Accounts.balance(c, account) - amount);
        }
    },
    VERSION_CHECK("version check + retry", IsolationLevel.READ_COMMITTED, true) {
        @Override
        void withdraw(Connection c, int account, long amount) throws SQLException {
            Accounts.Versioned seen = Accounts.versioned(c, account);
            Accounts.setBalanceIfUnchanged(c, account, seen.balance() - amount, seen.version());
        }
    },
    SELECT_FOR_UPDATE("select for update", IsolationLevel.READ_COMMITTED, true) {
        @Override
        void withdraw(Connection c, int account, long amount) throws SQLException {
            Accounts.setBalance(c, account, Accounts.balanceForUpdate(c, account) - amount);
        }
    },
    ATOMIC_UPDATE("atomic update", IsolationLevel.READ_COMMITTED, true) {
        @Override
        void withdraw(Connection c, int account, long amount) throws SQLException {
            Accounts.withdrawAtomically(c, account, amount);
        }
    };

    private final String label;
    private final IsolationLevel level;
    private final boolean safe;

    WithdrawalStrategy(String label, IsolationLevel level, boolean safe) {
        this.label = label;
        this.level = level;
        this.safe = safe;
    }

    /** Runs inside a transaction at {@link #level()}. The caller repeats it after a conflict. */
    abstract void withdraw(Connection c, int account, long amount) throws SQLException;

    public String label() {
        return label;
    }

    public IsolationLevel level() {
        return level;
    }

    /** Whether the strategy must never lose a withdrawal. */
    public boolean isSafe() {
        return safe;
    }
}
