package dev.omar.bank.adapter.out.jdbc;

import java.io.IOException;
import java.io.InputStream;
import java.io.UncheckedIOException;
import java.nio.charset.StandardCharsets;
import java.sql.Connection;
import java.sql.SQLException;
import java.sql.Statement;
import java.util.Arrays;
import java.util.Objects;

/**
 * Applies {@code db/schema.sql} (idempotent {@code CREATE ... IF NOT EXISTS}). A real service
 * would use Flyway or Liquibase; this keeps the project dependency-free.
 */
public final class SchemaInitializer {

    private static final String SCHEMA_RESOURCE = "/db/schema.sql";

    private SchemaInitializer() {}

    public static void apply(ConnectionFactory connections) {
        Objects.requireNonNull(connections, "connections");
        String script = readSchema();
        try (Connection connection = connections.open(); Statement statement = connection.createStatement()) {
            for (String sql : statements(script)) {
                statement.execute(sql);
            }
        } catch (SQLException e) {
            throw new PersistenceException("could not apply schema", e);
        }
    }

    private static String[] statements(String script) {
        String withoutComments = script.lines()
                .filter(line -> !line.strip().startsWith("--"))
                .reduce("", (a, b) -> a + "\n" + b);
        return Arrays.stream(withoutComments.split(";"))
                .map(String::strip)
                .filter(s -> !s.isEmpty())
                .toArray(String[]::new);
    }

    private static String readSchema() {
        try (InputStream in = SchemaInitializer.class.getResourceAsStream(SCHEMA_RESOURCE)) {
            if (in == null) {
                throw new IllegalStateException(SCHEMA_RESOURCE + " is missing from the classpath");
            }
            return new String(in.readAllBytes(), StandardCharsets.UTF_8);
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }
}
