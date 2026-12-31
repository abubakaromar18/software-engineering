package dev.omar.deadlock.demo;

import java.time.Duration;
import java.util.function.Consumer;

/**
 * Command-line entry point.
 *
 * <pre>
 *   java -cp target/classes dev.omar.deadlock.demo.Main transfer [transfersPerThread]
 *   java -cp target/classes dev.omar.deadlock.demo.Main philosophers [count] [mealsEach]
 * </pre>
 */
public final class Main {

    private static final Duration SCAN_INTERVAL = Duration.ofMillis(20);
    private static final Duration JOIN_TIMEOUT = Duration.ofSeconds(30);
    private static final String USAGE = """
            usage: Main transfer [transfersPerThread=50]
                   Main philosophers [count=5] [mealsEach=20]""";

    private Main() {
    }

    public static void main(String[] args) throws InterruptedException {
        Consumer<String> out = System.out::println;
        try {
            if (args.length == 0) {
                throw new IllegalArgumentException("missing demo name");
            }
            switch (args[0]) {
                case "transfer" -> new TransferDemo(intArg(args, 1, 50), SCAN_INTERVAL, JOIN_TIMEOUT, out).run();
                case "philosophers" -> new PhilosophersDemo(intArg(args, 1, 5), intArg(args, 2, 20), JOIN_TIMEOUT, out).run();
                default -> throw new IllegalArgumentException("unknown demo: " + args[0]);
            }
        } catch (IllegalArgumentException e) {
            System.err.println("error: " + e.getMessage());
            System.err.println(USAGE);
            System.exit(2);
        }
    }

    private static int intArg(String[] args, int index, int fallback) {
        if (args.length <= index) {
            return fallback;
        }
        try {
            return Integer.parseInt(args[index]);
        } catch (NumberFormatException e) {
            throw new IllegalArgumentException("not a number: " + args[index], e);
        }
    }
}
