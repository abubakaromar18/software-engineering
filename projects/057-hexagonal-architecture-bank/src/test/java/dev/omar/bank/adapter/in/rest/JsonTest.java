package dev.omar.bank.adapter.in.rest;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertThrows;

import java.math.BigDecimal;
import java.util.Arrays;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.ValueSource;

class JsonTest {

    @Test
    void parsesNestedDocumentsWithExactNumbers() {
        Map<String, Object> doc = Json.parseObject("""
                { "owner": "Ada \\"the\\" Countess\\u0021", "amount": 0.10,
                  "tags": [true, false, null, {"x": -1e2}] }""");
        assertEquals("Ada \"the\" Countess!", doc.get("owner"));
        assertEquals(new BigDecimal("0.10"), doc.get("amount"));
        assertEquals(Arrays.asList(true, false, null, Map.of("x", new BigDecimal("-1e2"))), doc.get("tags"));
    }

    @Test
    void writesEscapedOutputInInsertionOrder() {
        Map<String, Object> m = new LinkedHashMap<>();
        m.put("b", "line\nbreak\t\"q\"");
        m.put("a", List.of(1, new BigDecimal("2.50"), true));
        m.put("n", null);
        assertEquals("{\"b\":\"line\\nbreak\\t\\\"q\\\"\",\"a\":[1,2.50,true],\"n\":null}", Json.write(m));
    }

    @Test
    void roundTrips() {
        String json = "{\"k\":\"v\",\"list\":[{\"deep\":[]}],\"num\":12.34}";
        assertEquals(json, Json.write(Json.parseObject(json)));
    }

    @ParameterizedTest
    @ValueSource(strings = {"", "[]", "{", "{\"a\":}", "{\"a\":1,}", "{\"a\":1} x", "{\"a\":tru}", "{\"a\":\"\\q\"}"})
    void rejectsMalformedInput(String text) {
        assertThrows(Json.JsonException.class, () -> Json.parseObject(text));
    }

    @Test
    void rejectsPathologicalNesting() {
        String deep = "{\"a\":".repeat(100) + "1" + "}".repeat(100);
        assertThrows(Json.JsonException.class, () -> Json.parseObject(deep));
    }
}
