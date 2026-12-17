package dev.omar.isolation.interleave;

import java.util.ArrayList;
import java.util.List;

/** What happened, in the order the script saw it. Only the script's own thread writes to it. */
public final class Timeline {

    /** One entry. {@code session} names the transaction, or is empty for a remark about both. */
    public record Event(String session, String text) {
    }

    private final List<Event> events = new ArrayList<>();

    void record(String session, String text) {
        events.add(new Event(session, text));
    }

    public List<Event> events() {
        return List.copyOf(events);
    }
}
