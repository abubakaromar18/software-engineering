package dev.omar.isolation.db;

import java.sql.Connection;
import java.sql.DriverManager;
import java.sql.SQLException;
import java.util.Map;
import java.util.Properties;

/** Where the lab's PostgreSQL server is. The defaults match docker-compose.yml. */
public record DatabaseConfig(String url, String user, String password) {
    /** A broken script must fail with an error, never hang, so the server cancels long statements. */
    private static final String STATEMENT_TIMEOUT = "-c statement_timeout=15s";

    public static DatabaseConfig fromEnvironment(Map<String, String> environment) {
        return new DatabaseConfig(
                environment.getOrDefault("LAB_DB_URL", "jdbc:postgresql://localhost:5433/lab"),
                environment.getOrDefault("LAB_DB_USER", "lab"),
                environment.getOrDefault("LAB_DB_PASSWORD", "lab"));
    }

    public Connection connect(String applicationName) throws SQLException {
        Properties properties = new Properties();
        properties.setProperty("user", user);
        properties.setProperty("password", password);
        properties.setProperty("ApplicationName", applicationName);
        properties.setProperty("currentSchema", LabDatabase.SCHEMA);
        properties.setProperty("options", STATEMENT_TIMEOUT);
        return DriverManager.getConnection(url, properties);
    }

    /** Keeps the password out of logs and error messages. */
    @Override
    public String toString() {
        return url + " (user " + user + ")";
    }
}
