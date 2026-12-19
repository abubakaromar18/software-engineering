package dev.omar.bank.architecture;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.io.IOException;
import java.io.UncheckedIOException;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.regex.Matcher;
import java.util.regex.Pattern;
import java.util.stream.Stream;
import org.junit.jupiter.api.BeforeAll;
import org.junit.jupiter.api.Test;

/**
 * Enforces the hexagon's dependency rule by reading the production sources: every reference to a
 * {@code dev.omar.bank.*} type must point inward (or stay within the same adapter).
 *
 * <pre>
 *   domain               -> nothing but the JDK
 *   application.port.*   -> domain
 *   application.service  -> domain, application.port
 *   adapter.in.X         -> domain, application.port.in, adapter.in.X
 *   adapter.out.X        -> domain, application.port.out, adapter.out.X
 *   config               -> anything (composition root)
 * </pre>
 *
 * ArchUnit would do this on bytecode; reading imports keeps the build dependency-free and catches
 * fully qualified references too.
 */
class DependencyRuleTest {

    private static final Path SOURCES = Path.of("src/main/java");
    private static final String ROOT = "dev.omar.bank.";
    private static final Pattern PACKAGE = Pattern.compile("^package\\s+([\\w.]+);", Pattern.MULTILINE);
    private static final Pattern REFERENCE = Pattern.compile("\\bdev\\.omar\\.bank\\.([a-z][\\w]*(?:\\.[a-z][\\w]*)*)");

    private record SourceFile(Path path, String packageName, String body) {}

    private static List<SourceFile> sources;

    @BeforeAll
    static void loadSources() throws IOException {
        assertTrue(Files.isDirectory(SOURCES), "run tests from the project root");
        try (Stream<Path> files = Files.walk(SOURCES)) {
            sources = files.filter(p -> p.toString().endsWith(".java")).map(DependencyRuleTest::read).toList();
        }
        assertFalse(sources.isEmpty());
    }

    private static SourceFile read(Path path) {
        try {
            String text = Files.readString(path);
            Matcher m = PACKAGE.matcher(text);
            if (!m.find()) {
                throw new IllegalStateException("no package declaration in " + path);
            }
            return new SourceFile(path, m.group(1), text.substring(m.end()));
        } catch (IOException e) {
            throw new UncheckedIOException(e);
        }
    }

    /** "dev.omar.bank.adapter.in.rest" -> "adapter.in.rest"; adapters keep three segments. */
    static String layerOf(String packageName) {
        String relative = packageName.startsWith(ROOT) ? packageName.substring(ROOT.length()) : packageName;
        String[] parts = relative.split("\\.");
        return switch (parts[0]) {
            case "domain", "config" -> parts[0];
            case "application" -> parts.length > 1 && parts[1].equals("port") && parts.length > 2
                    ? "application.port." + parts[2]
                    : "application." + (parts.length > 1 ? parts[1] : "");
            case "adapter" -> parts.length > 2 ? "adapter." + parts[1] + "." + parts[2] : relative;
            default -> relative;
        };
    }

    static boolean allowed(String from, String to) {
        if (from.equals(to) || to.equals("domain") || from.equals("config")) {
            return true;
        }
        if (from.equals("domain")) {
            return false;
        }
        if (from.startsWith("application.port.")) {
            return false; // ports know only the domain
        }
        if (from.equals("application.service")) {
            return to.startsWith("application.port.");
        }
        if (from.startsWith("adapter.in.")) {
            return to.equals("application.port.in");
        }
        if (from.startsWith("adapter.out.")) {
            return to.equals("application.port.out");
        }
        return false;
    }

    @Test
    void everySourceFileBelongsToAKnownLayer() {
        for (SourceFile file : sources) {
            String layer = layerOf(file.packageName());
            assertTrue(layer.matches("domain|config|application\\.service|application\\.port\\.(in|out)|adapter\\.(in|out)\\.\\w+"),
                    file.path() + " is in unexpected layer '" + layer + "'");
        }
    }

    @Test
    void dependenciesPointInward() {
        List<String> violations = new ArrayList<>();
        for (SourceFile file : sources) {
            String from = layerOf(file.packageName());
            Matcher m = REFERENCE.matcher(file.body());
            while (m.find()) {
                String to = layerOf(m.group(1));
                if (!allowed(from, to)) {
                    violations.add(file.path() + ": " + from + " -> " + to);
                }
            }
        }
        assertEquals(List.of(), violations);
    }

    @Test
    void domainUsesOnlyTheJdk() {
        for (SourceFile file : sources) {
            if (!layerOf(file.packageName()).equals("domain")) {
                continue;
            }
            file.body().lines()
                    .filter(line -> line.startsWith("import "))
                    .forEach(line -> assertTrue(line.matches("import (static )?java\\..*"),
                            file.path() + " imports outside the JDK: " + line));
        }
    }

    @Test
    void ruleTableItselfBehaves() {
        assertTrue(allowed("adapter.in.rest", "application.port.in"));
        assertFalse(allowed("adapter.in.rest", "application.service"));
        assertFalse(allowed("adapter.in.rest", "adapter.out.jdbc"));
        assertFalse(allowed("adapter.in.rest", "adapter.in.cli"));
        assertFalse(allowed("adapter.out.jdbc", "application.port.in"));
        assertFalse(allowed("domain", "application.port.out"));
        assertFalse(allowed("application.port.in", "application.port.out"));
        assertTrue(allowed("config", "adapter.out.memory"));
        assertEquals("adapter.out.jdbc", layerOf("dev.omar.bank.adapter.out.jdbc"));
        assertEquals("application.port.in", layerOf("dev.omar.bank.application.port.in"));
    }
}
