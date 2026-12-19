package dev.omar.bank.adapter.in.rest;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import dev.omar.bank.application.port.in.AccountNotFoundException;
import dev.omar.bank.application.port.in.BankingOperations;
import dev.omar.bank.application.port.in.ConflictException;
import dev.omar.bank.application.port.in.OpenAccountUseCase.OpenAccountCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferCommand;
import dev.omar.bank.application.port.in.TransferUseCase.TransferReceipt;
import dev.omar.bank.domain.Account;
import dev.omar.bank.domain.AccountId;
import dev.omar.bank.domain.DomainException;
import dev.omar.bank.domain.InsufficientFundsException;
import dev.omar.bank.domain.InvalidAmountException;
import dev.omar.bank.domain.Money;
import java.io.IOException;
import java.io.InputStream;
import java.io.OutputStream;
import java.net.InetSocketAddress;
import java.nio.charset.StandardCharsets;
import java.util.LinkedHashMap;
import java.util.List;
import java.util.Map;
import java.util.Objects;
import java.util.concurrent.ExecutorService;
import java.util.concurrent.Executors;
import java.util.logging.Level;
import java.util.logging.Logger;
import java.util.regex.Matcher;
import java.util.regex.Pattern;

/**
 * Driving adapter: a JSON-over-HTTP API on the JDK's built-in {@link HttpServer}, one virtual
 * thread per request. It translates HTTP into use-case calls and exceptions into status codes,
 * and contains no business logic.
 *
 * <pre>
 *   POST /accounts                     {"owner","initialDeposit"?,"overdraftLimit"?}  -> 201
 *   GET  /accounts/{id}                                                                -> 200
 *   POST /accounts/{id}/deposits       {"amount"}                                     -> 200
 *   POST /accounts/{id}/withdrawals    {"amount"}                                     -> 200
 *   GET  /accounts/{id}/statement                                                      -> 200
 *   POST /transfers                    {"from","to","amount"}                         -> 201
 *   GET  /health                                                                       -> 200
 * </pre>
 */
public final class RestAdapter implements AutoCloseable {

    private static final Logger LOG = Logger.getLogger(RestAdapter.class.getName());
    private static final int MAX_BODY_BYTES = 16 * 1024;
    private static final String ID = "([A-Za-z0-9._-]{1,64})";

    private record Response(int status, Object body) {}

    @FunctionalInterface
    private interface Handler {
        Response handle(Matcher path, Map<String, Object> body);
    }

    private record Route(String method, Pattern path, boolean hasBody, Handler handler) {}

    private final BankingOperations bank;
    private final List<Route> routes;
    private final HttpServer server;
    private final ExecutorService executor;

    private RestAdapter(BankingOperations bank, InetSocketAddress address) throws IOException {
        this.bank = Objects.requireNonNull(bank, "bank");
        this.routes = List.of(
                new Route("POST", Pattern.compile("/accounts"), true, this::openAccount),
                new Route("GET", Pattern.compile("/accounts/" + ID), false, this::getAccount),
                new Route("POST", Pattern.compile("/accounts/" + ID + "/deposits"), true, this::deposit),
                new Route("POST", Pattern.compile("/accounts/" + ID + "/withdrawals"), true, this::withdraw),
                new Route("GET", Pattern.compile("/accounts/" + ID + "/statement"), false, this::statement),
                new Route("POST", Pattern.compile("/transfers"), true, this::transfer),
                new Route("GET", Pattern.compile("/health"), false, (p, b) -> new Response(200, Map.of("status", "up"))));
        this.executor = Executors.newVirtualThreadPerTaskExecutor();
        this.server = HttpServer.create(address, 0);
        this.server.setExecutor(executor);
        this.server.createContext("/", this::dispatch);
    }

    /** Binds and starts serving. Use port 0 to let the OS choose (handy in tests). */
    public static RestAdapter start(BankingOperations bank, InetSocketAddress address) throws IOException {
        RestAdapter adapter = new RestAdapter(bank, address);
        adapter.server.start();
        return adapter;
    }

    public int port() {
        return server.getAddress().getPort();
    }

    @Override
    public void close() {
        server.stop(0);
        executor.close();
    }

    // ---------------------------------------------------------------- handlers

    private Response openAccount(Matcher path, Map<String, Object> body) {
        Account account = bank.open(new OpenAccountCommand(
                Representations.requiredString(body, "owner"),
                Representations.money(body, "initialDeposit", Money.ZERO),
                Representations.money(body, "overdraftLimit", Money.ZERO)));
        return new Response(201, Representations.account(account));
    }

    private Response getAccount(Matcher path, Map<String, Object> body) {
        return new Response(200, Representations.account(bank.account(idFrom(path))));
    }

    private Response deposit(Matcher path, Map<String, Object> body) {
        Account account = bank.deposit(idFrom(path), Representations.requiredMoney(body, "amount"));
        return new Response(200, Representations.account(account));
    }

    private Response withdraw(Matcher path, Map<String, Object> body) {
        Account account = bank.withdraw(idFrom(path), Representations.requiredMoney(body, "amount"));
        return new Response(200, Representations.account(account));
    }

    private Response statement(Matcher path, Map<String, Object> body) {
        AccountId id = idFrom(path);
        return new Response(200, Representations.statement(bank.account(id), bank.statement(id)));
    }

    private Response transfer(Matcher path, Map<String, Object> body) {
        TransferReceipt receipt = bank.transfer(new TransferCommand(
                new AccountId(Representations.requiredString(body, "from")),
                new AccountId(Representations.requiredString(body, "to")),
                Representations.requiredMoney(body, "amount")));
        Map<String, Object> out = new LinkedHashMap<>();
        out.put("reference", receipt.reference());
        out.put("from", Representations.account(receipt.from()));
        out.put("to", Representations.account(receipt.to()));
        return new Response(201, out);
    }

    private static AccountId idFrom(Matcher path) {
        return new AccountId(path.group(1));
    }

    // ---------------------------------------------------------------- plumbing

    private void dispatch(HttpExchange exchange) throws IOException {
        try (exchange) {
            Response response;
            try {
                response = route(exchange);
            } catch (RuntimeException e) {
                response = toErrorResponse(e);
            }
            send(exchange, response);
        }
    }

    private Response route(HttpExchange exchange) throws IOException {
        String path = exchange.getRequestURI().getPath();
        boolean pathKnown = false;
        for (Route route : routes) {
            Matcher matcher = route.path().matcher(path);
            if (!matcher.matches()) {
                continue;
            }
            pathKnown = true;
            if (route.method().equals(exchange.getRequestMethod())) {
                Map<String, Object> body = route.hasBody() ? Json.parseObject(readBody(exchange)) : Map.of();
                return route.handler().handle(matcher, body);
            }
        }
        return pathKnown
                ? new Response(405, Representations.error("method_not_allowed", exchange.getRequestMethod() + " not allowed"))
                : new Response(404, Representations.error("not_found", "no route for " + path));
    }

    /** The single place where failures become HTTP status codes. Order matters: most specific first. */
    private static Response toErrorResponse(RuntimeException e) {
        return switch (e) {
            case Json.JsonException j -> new Response(400, Representations.error("bad_request", j.getMessage()));
            case InvalidAmountException i -> new Response(400, Representations.error("invalid_amount", i.getMessage()));
            case AccountNotFoundException n -> new Response(404, Representations.error("account_not_found", n.getMessage()));
            case InsufficientFundsException f -> new Response(422, Representations.error("insufficient_funds", f.getMessage()));
            case DomainException d -> new Response(422, Representations.error("rule_violation", d.getMessage()));
            case ConflictException c -> new Response(409, Representations.error("conflict", c.getMessage()));
            default -> {
                LOG.log(Level.SEVERE, "unhandled error", e);
                yield new Response(500, Representations.error("internal_error", "unexpected server error"));
            }
        };
    }

    private static String readBody(HttpExchange exchange) throws IOException {
        try (InputStream in = exchange.getRequestBody()) {
            byte[] bytes = in.readNBytes(MAX_BODY_BYTES + 1);
            if (bytes.length > MAX_BODY_BYTES) {
                throw new Json.JsonException("request body larger than " + MAX_BODY_BYTES + " bytes");
            }
            return new String(bytes, StandardCharsets.UTF_8);
        }
    }

    private static void send(HttpExchange exchange, Response response) throws IOException {
        byte[] bytes = Json.write(response.body()).getBytes(StandardCharsets.UTF_8);
        exchange.getResponseHeaders().set("Content-Type", "application/json; charset=utf-8");
        exchange.sendResponseHeaders(response.status(), bytes.length);
        try (OutputStream out = exchange.getResponseBody()) {
            out.write(bytes);
        }
    }
}
