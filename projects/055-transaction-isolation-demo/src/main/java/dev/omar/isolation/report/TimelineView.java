package dev.omar.isolation.report;

import dev.omar.isolation.experiment.Report;
import dev.omar.isolation.interleave.Timeline.Event;

/** Prints one experiment as two columns, T1 on the left and T2 on the right, with time running down. */
public final class TimelineView {
    private static final int MINIMUM_COLUMN = 30;
    private static final String GAP = "  | ";

    private TimelineView() {
    }

    public static String render(Report report) {
        int width = report.timeline().stream()
                .filter(event -> event.session().equals("T1"))
                .mapToInt(event -> event.text().length())
                .reduce(MINIMUM_COLUMN, Math::max);

        StringBuilder out = new StringBuilder();
        out.append(report.experiment().id()).append('\n');
        out.append(report.experiment().summary()).append("\n\n");
        appendRow(out, width, "T1", "T2");
        appendRow(out, width, "-".repeat(width), "-".repeat(MINIMUM_COLUMN));
        for (Event event : report.timeline()) {
            boolean left = event.session().equals("T1");
            appendRow(out, width, left ? event.text() : "", left ? "" : event.text());
        }
        out.append('\n').append(report.observation().verdict())
                .append(": ").append(report.observation().evidence()).append('\n');
        return out.toString();
    }

    private static void appendRow(StringBuilder out, int width, String left, String right) {
        String row = "  " + left + " ".repeat(width - left.length()) + GAP + right;
        out.append(row.stripTrailing()).append('\n');
    }
}
