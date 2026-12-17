package dev.omar.isolation.scenario;

import dev.omar.isolation.db.Sql;
import java.sql.Connection;
import java.sql.SQLException;
import java.util.List;

/** SQL for the booking tables, shared by the phantom and double-booking experiments. */
final class Bookings {

    /** A half-open range of hours: a meeting from 9 to 10 does not clash with one from 10 to 11. */
    record Slot(int startHour, int endHour) {
        @Override
        public String toString() {
            return startHour + "-" + endHour;
        }
    }

    private static final String OVERLAPPING = " WHERE room_id = ? AND start_hour < ? AND end_hour > ?";

    private Bookings() {
    }

    static long countOverlapping(Connection c, int room, Slot slot) throws SQLException {
        return Sql.one(c, row -> row.getLong(1), "SELECT count(*) FROM bookings" + OVERLAPPING,
                room, slot.endHour(), slot.startHour());
    }

    /** Locks the overlapping rows and returns how many there were. Rows that do not exist cannot be locked. */
    static long lockOverlapping(Connection c, int room, Slot slot) throws SQLException {
        // FOR UPDATE is not allowed with aggregates, so the rows are fetched and counted here.
        List<Long> ids = Sql.list(c, row -> row.getLong(1),
                "SELECT id FROM bookings" + OVERLAPPING + " FOR UPDATE",
                room, slot.endHour(), slot.startHour());
        return ids.size();
    }

    /** Locks the room itself, which always exists, so all bookings of one room queue up behind it. */
    static void lockRoom(Connection c, int room) throws SQLException {
        Sql.one(c, row -> row.getInt(1), "SELECT id FROM rooms WHERE id = ? FOR UPDATE", room);
    }

    static void insert(Connection c, int room, Slot slot, String bookedBy) throws SQLException {
        Sql.update(c, "INSERT INTO bookings (room_id, start_hour, end_hour, booked_by) VALUES (?, ?, ?, ?)",
                room, slot.startHour(), slot.endHour(), bookedBy);
    }

    /** Inserts into the table whose exclusion constraint rejects overlaps. */
    static void insertGuarded(Connection c, int room, Slot slot, String bookedBy) throws SQLException {
        Sql.update(c,
                "INSERT INTO guarded_bookings (room_id, start_hour, end_hour, booked_by) VALUES (?, ?, ?, ?)",
                room, slot.startHour(), slot.endHour(), bookedBy);
    }

    /** Everyone holding a booking, from both tables; an experiment only ever fills one of them. */
    static List<String> holders(Connection c) throws SQLException {
        return Sql.list(c, row -> row.getString(1), """
                SELECT booked_by || ' ' || start_hour || '-' || end_hour FROM (
                    SELECT * FROM bookings UNION ALL SELECT * FROM guarded_bookings) AS b
                ORDER BY booked_by""");
    }

    /** The number of pairs of bookings that break the rule. */
    static long overlappingPairs(Connection c) throws SQLException {
        return Sql.one(c, row -> row.getLong(1), """
                WITH b AS (SELECT 'plain' AS source, * FROM bookings
                           UNION ALL SELECT 'guarded', * FROM guarded_bookings)
                SELECT count(*) FROM b AS x JOIN b AS y
                    ON x.source = y.source AND x.id < y.id AND x.room_id = y.room_id
                   AND x.start_hour < y.end_hour AND x.end_hour > y.start_hour""");
    }
}
