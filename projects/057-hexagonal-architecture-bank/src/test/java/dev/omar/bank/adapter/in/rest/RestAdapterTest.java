package dev.omar.bank.adapter.in.rest;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertTrue;

import dev.omar.bank.config.Wiring;
import dev.omar.bank.support.TestSupport;
import dev.omar.bank.support.TestSupport.SequentialIds;
import java.io.IOException;
import java.net.InetSocketAddress;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.util.List;
import java.util.Map;
import org.junit.jupiter.api.AfterEach;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;

/** Drives the real HTTP server on an ephemeral port, backed by in-memory persistence. */
class RestAdapterTest {

    private RestAdapter server;
    private HttpClient client;

    private record Reply(int status, Map<String, Object> body) {}

    @BeforeEach
    void start() throws IOException {
        var bank = Wiring.bank(Wiring.inMemory(), new SequentialIds(), TestSupport.fixedClock());
        server = RestAdapter.start(bank, new InetSocketAddress("127.0.0.1", 0));
        client = HttpClient.newBuilder().proxy(HttpClient.Builder.NO_PROXY).build();
    }

    @AfterEach
    void stop() {
        server.close();
        client.close();
    }

    private Reply call(String method, String path, String body) throws Exception {
        HttpRequest.BodyPublisher publisher = body == null
                ? HttpRequest.BodyPublishers.noBody()
                : HttpRequest.BodyPublishers.ofString(body);
        HttpRequest request = HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + server.port() + path))
                .method(method, publisher)
                .header("Content-Type", "application/json")
                .build();
        HttpResponse<String> response = client.send(request, HttpResponse.BodyHandlers.ofString());
        assertEquals("application/json; charset=utf-8", response.headers().firstValue("Content-Type").orElse(""));
        return new Reply(response.statusCode(), Json.parseObject(response.body()));
    }

    private String openAccount(String owner, String initial) throws Exception {
        Reply r = call("POST", "/accounts", "{\"owner\":\"" + owner + "\",\"initialDeposit\":\"" + initial + "\"}");
        assertEquals(201, r.status());
        return (String) r.body().get("id");
    }

    @Test
    void fullHappyPath() throws Exception {
        String ada = openAccount("Ada", "100.00");
        String grace = openAccount("Grace", "0");

        Reply deposit = call("POST", "/accounts/" + ada + "/deposits", "{\"amount\": 25.5}");
        assertEquals(200, deposit.status());
        assertEquals("125.50", deposit.body().get("balance"));

        Reply withdraw = call("POST", "/accounts/" + ada + "/withdrawals", "{\"amount\":\"5.50\"}");
        assertEquals("120.00", withdraw.body().get("balance"));

        Reply transfer = call("POST", "/transfers",
                "{\"from\":\"" + ada + "\",\"to\":\"" + grace + "\",\"amount\":\"20\"}");
        assertEquals(201, transfer.status());
        assertEquals("100.00", ((Map<?, ?>) transfer.body().get("from")).get("balance"));
        assertEquals("20.00", ((Map<?, ?>) transfer.body().get("to")).get("balance"));

        Reply account = call("GET", "/accounts/" + grace, null);
        assertEquals(Map.of("id", grace, "owner", "Grace", "balance", "20.00",
                "overdraftLimit", "0.00", "available", "20.00"), account.body());

        Reply statement = call("GET", "/accounts/" + ada + "/statement", null);
        List<?> entries = (List<?>) statement.body().get("entries");
        assertEquals(List.of("DEPOSIT", "DEPOSIT", "WITHDRAWAL", "TRANSFER_OUT"),
                entries.stream().map(e -> ((Map<?, ?>) e).get("type")).toList());
        assertEquals("2026-12-19T12:00:00Z", ((Map<?, ?>) entries.getFirst()).get("occurredAt"));
    }

    @Test
    void mapsFailuresToStatusCodes() throws Exception {
        String ada = openAccount("Ada", "10");

        assertError(call("GET", "/accounts/nope", null), 404, "account_not_found");
        assertError(call("POST", "/accounts/" + ada + "/withdrawals", "{\"amount\":\"10.01\"}"), 422, "insufficient_funds");
        assertError(call("POST", "/accounts/" + ada + "/deposits", "{\"amount\":\"-1\"}"), 400, "invalid_amount");
        assertError(call("POST", "/accounts/" + ada + "/deposits", "{\"amount\":\"1.001\"}"), 400, "invalid_amount");
        assertError(call("POST", "/accounts/" + ada + "/deposits", "{}"), 400, "bad_request");
        assertError(call("POST", "/accounts/" + ada + "/deposits", "not json"), 400, "bad_request");
        assertError(call("POST", "/accounts", "{\"owner\":42}"), 400, "bad_request");
        assertError(call("POST", "/transfers", "{\"from\":\"" + ada + "\",\"to\":\"" + ada + "\",\"amount\":\"1\"}"),
                422, "rule_violation");
        assertError(call("DELETE", "/accounts/" + ada, null), 405, "method_not_allowed");
        assertError(call("GET", "/nowhere", null), 404, "not_found");
    }

    @Test
    void rejectsOversizedBodies() throws Exception {
        String huge = "{\"owner\":\"" + "x".repeat(20_000) + "\"}";
        assertError(call("POST", "/accounts", huge), 400, "bad_request");
    }

    @Test
    void healthCheck() throws Exception {
        Reply r = call("GET", "/health", null);
        assertEquals(200, r.status());
        assertEquals("up", r.body().get("status"));
    }

    private static void assertError(Reply reply, int status, String code) {
        assertEquals(status, reply.status(), () -> "body: " + reply.body());
        assertEquals(code, reply.body().get("error"));
        assertTrue(reply.body().get("message") instanceof String);
    }
}
