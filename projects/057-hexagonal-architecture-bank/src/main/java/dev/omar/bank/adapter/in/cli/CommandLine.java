package dev.omar.bank.adapter.in.cli;

import java.util.ArrayList;
import java.util.List;

/** Splits a line into words, honouring "double quotes" so owners can contain spaces. */
final class CommandLine {

    private CommandLine() {}

    static List<String> tokenize(String line) {
        List<String> tokens = new ArrayList<>();
        StringBuilder current = new StringBuilder();
        boolean inQuotes = false;
        boolean hasToken = false;
        for (int i = 0; i < line.length(); i++) {
            char c = line.charAt(i);
            if (c == '"') {
                inQuotes = !inQuotes;
                hasToken = true;
            } else if (Character.isWhitespace(c) && !inQuotes) {
                if (hasToken) {
                    tokens.add(current.toString());
                    current.setLength(0);
                    hasToken = false;
                }
            } else {
                current.append(c);
                hasToken = true;
            }
        }
        if (inQuotes) {
            throw new IllegalArgumentException("unterminated quote");
        }
        if (hasToken) {
            tokens.add(current.toString());
        }
        return tokens;
    }
}
