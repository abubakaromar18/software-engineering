package dev.omar.isolation.experiment;

/** The concurrency anomalies the lab covers, from weakest to strongest. */
public enum Anomaly {
    DIRTY_READ("Dirty read", "reading a value that was never committed"),
    NON_REPEATABLE_READ("Non-repeatable read", "reading one row twice and getting two values"),
    PHANTOM("Phantom", "running one query twice and getting different rows"),
    LOST_UPDATE("Lost update", "overwriting a concurrent change without having seen it"),
    WRITE_SKEW("Write skew", "two transactions read the same rows, write different ones, and break a shared rule"),
    DOUBLE_BOOKING("Double booking", "write skew where the conflicting row does not exist yet");

    private final String title;
    private final String definition;

    Anomaly(String title, String definition) {
        this.title = title;
        this.definition = definition;
    }

    public String title() {
        return title;
    }

    public String definition() {
        return definition;
    }
}
