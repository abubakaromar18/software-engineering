package inventory

import (
	"errors"
	"net/http"
	"strings"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/httpx"
)

// RegisterRoutes mounts the inventory HTTP adapter under /inventory.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /inventory/{sku}", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, m.Available(r.Context(), strings.ToUpper(r.PathValue("sku"))))
	})
	mux.HandleFunc("POST /inventory/{sku}/restock", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Qty int `json:"qty"`
		}
		if err := httpx.DecodeJSON(w, r, &in); err != nil {
			httpx.WriteError(w, http.StatusBadRequest, err.Error())
			return
		}
		lvl, err := m.Restock(r.Context(), strings.ToUpper(r.PathValue("sku")), in.Qty)
		if errors.Is(err, ErrInvalid) {
			httpx.WriteError(w, http.StatusUnprocessableEntity, err.Error())
			return
		} else if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, "internal error")
			return
		}
		httpx.WriteJSON(w, http.StatusOK, lvl)
	})
}
