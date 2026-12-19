package dev.omar.bank.config;

import java.util.HashMap;
import java.util.Locale;
import java.util.Map;
import java.util.Objects;

/**
 * Which adapters to plug in. Values come from environment variables ({@code BANK_MODE},
 * {@code BANK_PERSISTENCE}, {@code BANK_JDBC_URL}, {@code BANK_JDBC_USER}, {@code BANK_JDBC_PASSWORD},
 * {@code BANK_PORT}) and are overridden by {@code --key=value} arguments.
 */
public record AppConfig(Mode mode, Persistence persistence, String jdbcUrl, String jdbcUser, String jdbcPassword, int port) {

    public enum Mode { REST, CLI }

    public enum Persistence { MEMORY, JDBC }

    public static final String DEFAULT_JDBC_URL = "jdbc:h2:mem:bank;DB_CLOSE_DELAY=-1";
    public static final int DEFAULT_PORT = 8080;

    static final String USAGE = """
            usage: bank [--mode=rest|cli] [--persistence=memory|jdbc] [--jdbc-url=URL]
                        [--jdbc-user=USER] [--jdbc-password=PASSWORD] [--port=N]""";

    public AppConfig {
        Objects.requireNonNull(mode, "mode");
        Objects.requireNonNull(persistence, "persistence");
        Objects.requireNonNull(jdbcUrl, "jdbcUrl");
        Objects.requireNonNull(jdbcUser, "jdbcUser");
        Objects.requireNonNull(jdbcPassword, "jdbcPassword");
        if (port < 0 || port > 65_535) {
            throw new IllegalArgumentException("port out of range: " + port);
        }
    }

    public static AppConfig from(String[] args, Map<String, String> env) {
        Map<String, String> values = new HashMap<>();
        env.forEach((key, value) -> {
            if (key.startsWith("BANK_")) {
                values.put(key.substring(5).toLowerCase(Locale.ROOT).replace('_', '-'), value);
            }
        });
        for (String arg : args) {
            if (arg.equals("--help") || arg.equals("-h")) {
                throw new IllegalArgumentException(USAGE);
            }
            if (!arg.startsWith("--") || !arg.contains("=")) {
                throw new IllegalArgumentException("unrecognised argument '" + arg + "'\n" + USAGE);
            }
            int eq = arg.indexOf('=');
            values.put(arg.substring(2, eq), arg.substring(eq + 1));
        }
        return new AppConfig(
                parseEnum(Mode.class, values.getOrDefault("mode", "rest"), "mode"),
                parseEnum(Persistence.class, values.getOrDefault("persistence", "memory"), "persistence"),
                values.getOrDefault("jdbc-url", DEFAULT_JDBC_URL),
                values.getOrDefault("jdbc-user", "sa"),
                values.getOrDefault("jdbc-password", ""),
                parsePort(values.getOrDefault("port", String.valueOf(DEFAULT_PORT))));
    }

    private static <E extends Enum<E>> E parseEnum(Class<E> type, String raw, String name) {
        try {
            return Enum.valueOf(type, raw.trim().toUpperCase(Locale.ROOT));
        } catch (IllegalArgumentException e) {
            throw new IllegalArgumentException("invalid " + name + " '" + raw + "'\n" + USAGE);
        }
    }

    private static int parsePort(String raw) {
        try {
            return Integer.parseInt(raw.trim());
        } catch (NumberFormatException e) {
            throw new IllegalArgumentException("invalid port '" + raw + "'\n" + USAGE);
        }
    }

    /** Never print the password. */
    @Override
    public String toString() {
        return "AppConfig[mode=" + mode + ", persistence=" + persistence + ", jdbcUrl=" + jdbcUrl
                + ", jdbcUser=" + jdbcUser + ", port=" + port + "]";
    }
}
