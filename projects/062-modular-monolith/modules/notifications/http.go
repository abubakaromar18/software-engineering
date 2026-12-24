package notifications

import (
	"net/http"

	"github.com/abubakaromar18/software-engineering/projects/062-modular-monolith/internal/platform/httpx"
)

// RegisterRoutes mounts the read-only notifications endpoint.
func (m *Module) RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /notifications", func(w http.ResponseWriter, r *http.Request) {
		httpx.WriteJSON(w, http.StatusOK, m.Notifications(r.Context()))
	})
}
