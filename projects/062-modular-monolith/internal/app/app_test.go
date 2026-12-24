package app

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/config"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/notifications"
)

// End-to-end test across all four modules through the real HTTP surface.

func newServer(t *testing.T) (*httptest.Server, *notifications.MemorySender) {
	t.Helper()
	sender := &notifications.MemorySender{}
	a, err := New(config.Config{Seed: true}, slog.New(slog.NewTextHandler(io.Discard, nil)), Options{Sender: sender})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(a.Handler())
	t.Cleanup(srv.Close)
	return srv, sender
}

func call(t *testing.T, srv *httptest.Server, method, path, body string, out any) int {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, bytes.NewBufferString(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			t.Fatalf("%s %s: decode: %v", method, path, err)
		}
	}
	return resp.StatusCode
}

func TestOrderLifecycleAcrossModules(t *testing.T) {
	srv, sender := newServer(t)

	var level struct{ Available int }
	call(t, srv, "GET", "/inventory/BOOK-GO", "", &level)
	if level.Available != 3 {
		t.Fatalf("seeded stock = %d", level.Available)
	}

	var order struct {
		ID         string
		Status     string
		TotalCents int64 `json:"total_cents"`
	}
	code := call(t, srv, "POST", "/orders", `{"customer":"ada","lines":[{"sku":"BOOK-GO","qty":2},{"sku":"pen-01","qty":4}]}`, &order)
	if code != http.StatusCreated || order.TotalCents != 2*3999+4*150 {
		t.Fatalf("place: %d %+v", code, order)
	}

	call(t, srv, "GET", "/inventory/BOOK-GO", "", &level)
	if level.Available != 1 {
		t.Fatalf("stock after order = %d, want 1", level.Available)
	}

	var errBody map[string]string
	if code := call(t, srv, "POST", "/orders", `{"customer":"bob","lines":[{"sku":"BOOK-GO","qty":2}]}`, &errBody); code != http.StatusConflict {
		t.Fatalf("oversell: status %d %v", code, errBody)
	}

	if code := call(t, srv, "POST", "/orders/"+order.ID+"/cancel", "", &order); code != http.StatusOK || order.Status != "cancelled" {
		t.Fatalf("cancel: %d %+v", code, order)
	}
	call(t, srv, "GET", "/inventory/BOOK-GO", "", &level)
	if level.Available != 3 {
		t.Fatalf("stock after cancel = %d, want 3", level.Available)
	}

	var notes []notifications.Notification
	call(t, srv, "GET", "/notifications", "", &notes)
	if len(notes) != 2 || len(sender.Sent) != 2 {
		t.Fatalf("notifications = %+v, sent = %d", notes, len(sender.Sent))
	}
}

func TestHTTPErrorMapping(t *testing.T) {
	srv, _ := newServer(t)
	cases := []struct {
		method, path, body string
		want               int
	}{
		{"GET", "/healthz", "", http.StatusOK},
		{"GET", "/catalog/products/NOPE", "", http.StatusNotFound},
		{"POST", "/catalog/products", `{"sku":"PEN-01","name":"dup","price_cents":1}`, http.StatusConflict},
		{"POST", "/catalog/products", `{"sku":"X","name":"bad","price_cents":1}`, http.StatusUnprocessableEntity},
		{"POST", "/catalog/products", `{"unknown":true}`, http.StatusBadRequest},
		{"POST", "/inventory/PEN-01/restock", `{"qty":0}`, http.StatusUnprocessableEntity},
		{"POST", "/orders", `{"customer":"ada","lines":[{"sku":"GHOST","qty":1}]}`, http.StatusUnprocessableEntity},
		{"GET", "/orders/ord-999", "", http.StatusNotFound},
	}
	for _, tc := range cases {
		if got := call(t, srv, tc.method, tc.path, tc.body, nil); got != tc.want {
			t.Errorf("%s %s = %d, want %d", tc.method, tc.path, got, tc.want)
		}
	}
}
