package dev.omar.payments.web;

import static org.hamcrest.Matchers.containsString;
import static org.hamcrest.Matchers.startsWith;
import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.get;
import static org.springframework.test.web.servlet.request.MockMvcRequestBuilders.post;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.header;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.jsonPath;
import static org.springframework.test.web.servlet.result.MockMvcResultMatchers.status;

import com.jayway.jsonpath.JsonPath;
import dev.omar.payments.payment.SimulatedPaymentGateway;
import java.util.UUID;
import org.junit.jupiter.api.BeforeEach;
import org.junit.jupiter.api.Test;
import org.springframework.beans.factory.annotation.Autowired;
import org.springframework.boot.test.autoconfigure.web.servlet.AutoConfigureMockMvc;
import org.springframework.boot.test.context.SpringBootTest;
import org.springframework.http.MediaType;
import org.springframework.test.web.servlet.MockMvc;
import org.springframework.test.web.servlet.MvcResult;
import org.springframework.test.web.servlet.ResultActions;

/**
 * Full-stack HTTP tests through Spring MVC. Each test uses a fresh key, and charge counts are
 * compared as deltas, so tests stay independent while sharing one application context.
 */
@SpringBootTest
@AutoConfigureMockMvc
class PaymentApiTest {

    private static final String BODY = """
            {"amount": 1999, "currency": "USD", "source": "tok_visa", "description": "Coffee"}""";

    @Autowired
    private MockMvc mvc;

    @Autowired
    private SimulatedPaymentGateway gateway;

    private String key;
    private int chargesBefore;

    @BeforeEach
    void freshKey() {
        key = UUID.randomUUID().toString();
        chargesBefore = gateway.chargesMade();
    }

    private ResultActions postPayment(String idempotencyKey, String body) throws Exception {
        return mvc.perform(post("/payments")
                .header(PaymentController.IDEMPOTENCY_KEY, idempotencyKey)
                .header(PaymentController.CLIENT_ID, "shop-42")
                .contentType(MediaType.APPLICATION_JSON)
                .content(body));
    }

    private int newCharges() {
        return gateway.chargesMade() - chargesBefore;
    }

    @Test
    void firstRequestCreatesThePayment() throws Exception {
        postPayment(key, BODY)
                .andExpect(status().isCreated())
                .andExpect(header().string("Location", startsWith("/payments/pay_")))
                .andExpect(header().doesNotExist(PaymentController.REPLAYED))
                .andExpect(jsonPath("$.status").value("succeeded"))
                .andExpect(jsonPath("$.amount").value(1999));
        assertEquals(1, newCharges());
    }

    @Test
    void retryReplaysTheIdenticalResponseAndDoesNotChargeAgain() throws Exception {
        MvcResult first = postPayment(key, BODY).andExpect(status().isCreated()).andReturn();

        MvcResult retry = postPayment(key, BODY)
                .andExpect(status().isCreated())
                .andExpect(header().string(PaymentController.REPLAYED, "true"))
                .andExpect(header().string("Location", first.getResponse().getHeader("Location")))
                .andReturn();

        assertEquals(first.getResponse().getContentAsString(), retry.getResponse().getContentAsString());
        assertEquals(1, newCharges());
    }

    @Test
    void retryWithReorderedJsonIsStillTheSameRequest() throws Exception {
        postPayment(key, BODY).andExpect(status().isCreated());

        String reordered = """
                {"description":"Coffee","source":"tok_visa","currency":"USD","amount":1999}""";
        postPayment(key, reordered)
                .andExpect(status().isCreated())
                .andExpect(header().string(PaymentController.REPLAYED, "true"));
        assertEquals(1, newCharges());
    }

    @Test
    void reusingAKeyForADifferentPaymentIsRejected() throws Exception {
        postPayment(key, BODY).andExpect(status().isCreated());

        postPayment(key, BODY.replace("1999", "250000"))
                .andExpect(status().isUnprocessableEntity())
                .andExpect(jsonPath("$.type").value("urn:problem:idempotency-key-reused"));
        assertEquals(1, newCharges());
    }

    @Test
    void sameKeyFromAnotherClientIsAnotherPayment() throws Exception {
        postPayment(key, BODY).andExpect(status().isCreated());

        mvc.perform(post("/payments")
                        .header(PaymentController.IDEMPOTENCY_KEY, key)
                        .header(PaymentController.CLIENT_ID, "another-shop")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(BODY))
                .andExpect(status().isCreated())
                .andExpect(header().doesNotExist(PaymentController.REPLAYED));
        assertEquals(2, newCharges());
    }

    @Test
    void processorOutageIsNotCachedSoTheRetrySucceeds() throws Exception {
        gateway.failNextCalls(1);

        postPayment(key, BODY)
                .andExpect(status().isServiceUnavailable())
                .andExpect(header().string("Retry-After", "1"))
                .andExpect(jsonPath("$.type").value("urn:problem:payment-processor-unavailable"));

        postPayment(key, BODY)
                .andExpect(status().isCreated())
                .andExpect(header().doesNotExist(PaymentController.REPLAYED));
        assertEquals(1, newCharges());
    }

    @Test
    void declineIsStoredAndReplayed() throws Exception {
        String declined = BODY.replace("tok_visa", SimulatedPaymentGateway.DECLINED_TOKEN);

        postPayment(key, declined)
                .andExpect(status().isPaymentRequired())
                .andExpect(jsonPath("$.declineReason").value("card_declined"));
        postPayment(key, declined)
                .andExpect(status().isPaymentRequired())
                .andExpect(header().string(PaymentController.REPLAYED, "true"));
    }

    @Test
    void missingKeyIsABadRequest() throws Exception {
        mvc.perform(post("/payments")
                        .header(PaymentController.CLIENT_ID, "shop-42")
                        .contentType(MediaType.APPLICATION_JSON)
                        .content(BODY))
                .andExpect(status().isBadRequest())
                .andExpect(jsonPath("$.detail", containsString(PaymentController.IDEMPOTENCY_KEY)));
        assertEquals(0, newCharges());
    }

    @Test
    void malformedKeyIsABadRequest() throws Exception {
        postPayment("not a valid key!", BODY)
                .andExpect(status().isBadRequest())
                .andExpect(jsonPath("$.type").value("urn:problem:invalid-idempotency-key"));
    }

    @Test
    void invalidBodyDoesNotBurnTheKey() throws Exception {
        postPayment(key, BODY.replace("\"USD\"", "\"usd\"")).andExpect(status().isBadRequest());

        // The client fixes the body and retries with the same key: it must execute, not 422.
        postPayment(key, BODY).andExpect(status().isCreated());
        assertEquals(1, newCharges());
    }

    @Test
    void createdPaymentCanBeFetched() throws Exception {
        MvcResult created = postPayment(key, BODY).andReturn();
        String id = JsonPath.read(created.getResponse().getContentAsString(), "$.id");

        mvc.perform(get("/payments/{id}", id))
                .andExpect(status().isOk())
                .andExpect(jsonPath("$.id").value(id))
                .andExpect(jsonPath("$.currency").value("USD"));
    }

    @Test
    void unknownPaymentIsNotFound() throws Exception {
        mvc.perform(get("/payments/{id}", "pay_nope"))
                .andExpect(status().isNotFound())
                .andExpect(jsonPath("$.type").value("urn:problem:payment-not-found"));
    }
}
