package catalog

import (
	"errors"
	"net/http"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/httpx"
)

// RegisterRoutes mounts the catalog's HTTP adapter under /catalog.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /catalog/products", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, m.Products(r.Context()))
	})
	mux.HandleFunc("GET /catalog/products/{sku}", func(w http.ResponseWriter, r *http.Request) {
		p, err := m.Product(r.Context(), r.PathValue("sku"))
		if err != nil {
			writeErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, p)
	})
	mux.HandleFunc("POST /catalog/products", func(w http.ResponseWriter, r *http.Request) {
		var in Product
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		p, err := m.AddProduct(r.Context(), in)
		if err != nil {
			writeErr(w, err)
			return
		}
		httpx.WriteJSON(w, http.StatusCreated, p)
	})
}

func writeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, ErrConflict):
		httpx.WriteError(w, http.StatusConflict, err.Error())
	case errors.Is(err, ErrInvalid):
		httpx.WriteError(w, http.StatusUnprocessableEntity, err.Error())
	default:
		httpx.WriteError(w, http.StatusInternalServerError, "internal error")
	}
}
