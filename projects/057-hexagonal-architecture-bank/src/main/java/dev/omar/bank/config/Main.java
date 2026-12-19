package dev.omar.bank.config;

import dev.omar.bank.adapter.in.cli.CliAdapter;
import dev.omar.bank.adapter.in.rest.RestAdapter;
import dev.omar.bank.application.port.in.BankingOperations;
import java.io.BufferedReader;
import java.io.IOException;
import java.io.InputStreamReader;
import java.io.PrintWriter;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.Locale;
import java.util.concurrent.CountDownLatch;

/** Entry point: read config, wire the hexagon, start the chosen driving adapter. */
public final class Main {

    private Main() {}

    public static void main(String[] args) throws IOException, InterruptedException {
        AppConfig config;
        try {
            config = AppConfig.from(args, System.getenv());
        } catch (IllegalArgumentException e) {
            System.err.println(e.getMessage());
            System.exit(2);
            return;
        }

        BankingOperations bank = Wiring.bank(config);
        switch (config.mode()) {
            case CLI -> {
                var in = new BufferedReader(new InputStreamReader(System.in, StandardCharsets.UTF_8));
                var out = new PrintWriter(System.out, true, StandardCharsets.UTF_8);
                new CliAdapter(bank, in, out, System.console() != null).run();
            }
            case REST -> {
                RestAdapter rest = RestAdapter.start(bank, new InetSocketAddress(config.port()));
                System.out.printf("REST adapter listening on http://localhost:%d (%s persistence)%n",
                        rest.port(), config.persistence().name().toLowerCase(Locale.ROOT));
                CountDownLatch stopped = new CountDownLatch(1);
                Runtime.getRuntime().addShutdownHook(new Thread(() -> {
                    rest.close();
                    stopped.countDown();
                }));
                stopped.await();
            }
        }
    }
}
