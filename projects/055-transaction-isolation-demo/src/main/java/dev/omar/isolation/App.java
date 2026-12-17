package dev.omar.isolation;

import dev.omar.isolation.db.DatabaseConfig;
import dev.omar.isolation.db.LabDatabase;
import dev.omar.isolation.experiment.Catalog;
import dev.omar.isolation.experiment.Experiment;
import dev.omar.isolation.experiment.Laboratory;
import dev.omar.isolation.experiment.Report;
import dev.omar.isolation.report.TextTable;
import dev.omar.isolation.report.TimelineView;
import dev.omar.isolation.stress.HotAccountStress;
import dev.omar.isolation.stress.StressResult;
import dev.omar.isolation.stress.WithdrawalStrategy;
import java.io.PrintStream;
import java.sql.SQLException;
import java.util.List;
import java.util.Locale;

/** Command-line entry point. */
public final class App {
    static final int OK = 0;
    static final int UNEXPECTED_RESULT = 1;
    static final int USAGE_ERROR = 2;
    static final int DATABASE_ERROR = 3;

    private static final int DEFAULT_WORKERS = 8;
    private static final int DEFAULT_WITHDRAWALS = 200;
    private static final String USAGE = """
            usage: isolation-lab <command>

              list                           list the experiments
              matrix                         run them all and compare with what is expected
              show <experiment>              run one and print its timeline
              stress [workers] [withdrawals] compare the lost-update fixes under contention

            The database is set with LAB_DB_URL, LAB_DB_USER and LAB_DB_PASSWORD.
            """;

    private final DatabaseConfig config;
    private final PrintStream out;
    private final PrintStream err;

    App(DatabaseConfig config, PrintStream out, PrintStream err) {
        this.config = config;
        this.out = out;
        this.err = err;
    }

    public static void main(String[] args) throws InterruptedException {
        DatabaseConfig config = DatabaseConfig.fromEnvironment(System.getenv());
        System.exit(new App(config, System.out, System.err).run(List.of(args)));
    }

    int run(List<String> args) throws InterruptedException {
        String command = args.isEmpty() ? "" : args.getFirst();
        List<String> rest = args.isEmpty() ? args : args.subList(1, args.size());
        try {
            return switch (command) {
                case "list" -> rest.isEmpty() ? list() : usage("list takes no arguments");
                case "matrix" -> rest.isEmpty() ? matrix() : usage("matrix takes no arguments");
                case "show" -> rest.size() == 1 ? show(rest.getFirst()) : usage("show takes one experiment");
                case "stress" -> rest.size() <= 2 ? stress(rest) : usage("stress takes at most two numbers");
                case "" -> usage("no command given");
                default -> usage("unknown command: " + command);
            };
        } catch (SQLException e) {
            err.println("database error on " + config + ": " + e.getMessage());
            return DATABASE_ERROR;
        }
    }

    private int list() {
        TextTable table = new TextTable("EXPERIMENT", "EXPECTED", "DEFENCE");
        for (Experiment experiment : Catalog.all()) {
            table.addRow(experiment.id(), experiment.expected().name(), experiment.summary());
        }
        out.print(table.render());
        return OK;
    }

    private int matrix() throws SQLException {
        TextTable table = new TextTable("EXPERIMENT", "RESULT", "EVIDENCE");
        int surprises = 0;
        try (LabDatabase database = LabDatabase.open(config)) {
            Laboratory laboratory = new Laboratory(database);
            for (Experiment experiment : Catalog.all()) {
                Report report = laboratory.run(experiment);
                String result = report.observation().verdict().name();
                if (!report.asExpected()) {
                    surprises++;
                    result += " (expected " + experiment.expected() + ")";
                }
                table.addRow(experiment.id(), result, report.observation().evidence());
            }
        }
        out.print(table.render());
        out.printf("%n%d experiments, %d unexpected%n", Catalog.all().size(), surprises);
        return surprises == 0 ? OK : UNEXPECTED_RESULT;
    }

    private int show(String id) throws SQLException {
        Experiment experiment = Catalog.find(id).orElse(null);
        if (experiment == null) {
            return usage("no such experiment: " + id + " (try 'list')");
        }
        try (LabDatabase database = LabDatabase.open(config)) {
            Report report = new Laboratory(database).run(experiment);
            out.println(experiment.anomaly().title() + ": " + experiment.anomaly().definition());
            out.print(TimelineView.render(report));
            return report.asExpected() ? OK : UNEXPECTED_RESULT;
        }
    }

    private int stress(List<String> args) throws SQLException, InterruptedException {
        int workers;
        int withdrawals;
        try {
            workers = args.isEmpty() ? DEFAULT_WORKERS : positive(args.get(0));
            withdrawals = args.size() < 2 ? DEFAULT_WITHDRAWALS : positive(args.get(1));
        } catch (NumberFormatException e) {
            return usage("stress needs positive whole numbers");
        }

        TextTable table = new TextTable("STRATEGY", "COMMITTED", "LOST", "RETRIES", "COMMITS/S");
        boolean safeStrategyLost = false;
        try (LabDatabase database = LabDatabase.open(config)) {
            HotAccountStress stress = new HotAccountStress(database, workers, withdrawals);
            for (WithdrawalStrategy strategy : WithdrawalStrategy.values()) {
                StressResult result = stress.run(strategy);
                safeStrategyLost |= strategy.isSafe() && result.lost() != 0;
                table.addRow(strategy.label(), Long.toString(result.committed()), Long.toString(result.lost()),
                        Long.toString(result.retries()),
                        String.format(Locale.ROOT, "%.0f", result.commitsPerSecond()));
            }
        }
        out.printf("%d workers, %d withdrawals each, all from one account%n%n", workers, withdrawals);
        out.print(table.render());
        return safeStrategyLost ? UNEXPECTED_RESULT : OK;
    }

    private static int positive(String text) {
        int value = Integer.parseInt(text);
        if (value < 1) {
            throw new NumberFormatException("not positive: " + text);
        }
        return value;
    }

    private int usage(String problem) {
        err.println(problem);
        err.println();
        err.print(USAGE);
        return USAGE_ERROR;
    }
}
