// Package app is the composition root: the only place that knows every module.
// It builds the shared event bus, wires each module's dependencies through
// their public APIs and mounts their HTTP adapters on one mux.
package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/config"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/eventbus"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/httpx"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/catalog"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/inventory"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/notifications"
	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/modules/ordering"
)

// App holds the wired modules. Fields are exported so integration tests and
// the seeder can drive modules directly without going through HTTP.
type App struct {
	Catalog       *catalog.Module
	Inventory     *inventory.Module
	Ordering      *ordering.Module
	Notifications *notifications.Module

	handler http.Handler
}

// Options let tests replace infrastructure adapters.
type Options struct {
	Sender notifications.Sender // nil uses the logging sender
}

// New wires the application.
func New(cfg config.Config, logger *slog.Logger, opts Options) (*App, error) {
	bus := eventbus.New(func(e eventbus.Event, err error) {
		logger.Error("event subscriber failed", "event", e.EventName(), "err", err)
	})

	a := &App{
		Catalog:   catalog.New(),
		Inventory: inventory.New(),
	}
	var err error
	a.Ordering, err = ordering.New(ordering.Deps{Catalog: a.Catalog, Inventory: a.Inventory, Events: bus})
	if err != nil {
		return nil, err
	}
	a.Notifications = notifications.New(bus, opts.Sender, logger)

	if cfg.Seed {
		if err := a.seed(context.Background()); err != nil {
			return nil, fmt.Errorf("app: seed: %w", err)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	a.Catalog.RegisterRoutes(mux)
	a.Inventory.RegisterRoutes(mux)
	a.Ordering.RegisterRoutes(mux)
	a.Notifications.RegisterRoutes(mux)
	a.handler = withRecovery(withLogging(mux, logger), logger)
	return a, nil
}

// Handler returns the root HTTP handler.
func (a *App) Handler() http.Handler { return a.handler }

func (a *App) seed(ctx context.Context) error {
	items := []struct {
		p   catalog.Product
		qty int
	}{
		{catalog.Product{SKU: "PEN-01", Name: "Gel pen", PriceCents: 150}, 100},
		{catalog.Product{SKU: "NOTEBOOK-A5", Name: "A5 dotted notebook", PriceCents: 899}, 25},
		{catalog.Product{SKU: "BOOK-GO", Name: "The Go Programming Language", PriceCents: 3999}, 3},
	}
	for _, it := range items {
		if _, err := a.Catalog.AddProduct(ctx, it.p); err != nil && !errors.Is(err, catalog.ErrConflict) {
			return err
		}
		if _, err := a.Inventory.Restock(ctx, it.p.SKU, it.qty); err != nil {
			return err
		}
	}
	return nil
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func withLogging(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		logger.Debug("request", "method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start))
	})
}

func withRecovery(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				logger.Error("panic serving request", "path", r.URL.Path, "panic", v)
				httpx.WriteError(w, http.StatusInternalServerError, "internal error")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
