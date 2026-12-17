package dev.omar.isolation.interleave;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertInstanceOf;
import static org.junit.jupiter.api.Assertions.assertThrows;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.isolation.db.Accounts;
import dev.omar.isolation.db.IsolationLevel;
import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.db.Sql;
import dev.omar.isolation.db.SqlWork;
import dev.omar.isolation.interleave.Timeline.Event;
import dev.omar.isolation.testsupport.TestLab;
import java.sql.SQLException;
import java.util.ArrayList;
import java.util.List;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

class StageTest {
    private static final SqlWork<Integer> WITHDRAW_ONE =
            c -> Sql.update(c, "UPDATE accounts SET balance = balance - 1 WHERE id = 1");

    private LabDatabase database;
    private Stage stage;

    @BeforeEach
    void open() throws SQLException {
        database = TestLab.open();
        stage = new Stage(database);
    }

    @AfterEach
    void close() throws SQLException {
        stage.close();
        database.close();
    }

    @Test
    void recordsABlockedStepTwiceInTheOrderThingsHappened() throws SQLException {
        stage.t1().begin(IsolationLevel.READ_COMMITTED);
        stage.t1().run("write", WITHDRAW_ONE);
        Pending<Integer> blocked = stage.t2().start("write", WITHDRAW_ONE).awaitBlocked();
        stage.t1().commit();
        assertEquals(1, blocked.result().orThrow());

        assertEquals(List.of(
                new Event("T1", "BEGIN READ COMMITTED"),
                new Event("T1", "write -> 1"),
                new Event("T2", "write ... waits for a lock"),
                new Event("T1", "COMMIT"),
                new Event("T2", "... continues: write -> 1")), stage.timeline().events());
    }

    @Test
    void complainsWhenAStepThatShouldWaitDoesNot() {
        Pending<Integer> step = stage.t1().start("write", WITHDRAW_ONE);
        ScriptException e = assertThrows(ScriptException.class, step::awaitBlocked);
        assertEquals("T1 should have waited for a lock at: write", e.getMessage());
    }

    @Test
    void errorsAreValuesButUnexpectedOnesAreNotSwallowed() throws SQLException {
        StepResult<Integer> result = stage.t1().attempt("bad", c -> Sql.update(c, "SELEKT 1"));

        assertInstanceOf(StepResult.Failed.class, result);
        assertTrue(result.failedWith("42601"));
        SQLException e = assertThrows(SQLException.class, result::lostConflict);
        assertEquals("42601", e.getSQLState());
        assertTrue(stage.timeline().events().getLast().text().startsWith("bad -> ERROR 42601 syntax error"));
        assertFalse(stage.t1().attempt("good", WITHDRAW_ONE).lostConflict());
    }

    @Test
    void afterCommitActionsRunOnCommitOnly() throws SQLException {
        List<String> ran = new ArrayList<>();
        Session session = stage.t1();

        session.begin(IsolationLevel.READ_COMMITTED);
        session.afterCommit(() -> ran.add("rolled back"));
        session.rollback();

        session.begin(IsolationLevel.READ_COMMITTED);
        session.afterCommit(() -> ran.add("committed"));
        assertEquals(List.of(), ran);
        session.commit();
        session.begin(IsolationLevel.READ_COMMITTED);
        session.commit();

        assertEquals(List.of("committed"), ran, "each action runs once, and only for its own transaction");
    }

    @Test
    void closingReleasesLocksEvenWithAStepStillWaiting() throws SQLException {
        stage.t1().begin(IsolationLevel.READ_COMMITTED);
        stage.t1().run("write", WITHDRAW_ONE);
        stage.t2().start("write", WITHDRAW_ONE).awaitBlocked();

        stage.close();

        database.reset(); // TRUNCATE needs an exclusive lock, so this would time out if anything were left
        long balance = database.inspect(c -> Accounts.balance(c, 1));
        assertEquals(100, balance);
    }
}
