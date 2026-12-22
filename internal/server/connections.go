package server

import (
	"context"
	"net/http"
	"time"

	"fly/internal/core"
	"fly/internal/doctor"
)

// handleConnections reports who is using fly: every live connection with the
// program that opened it, and a ten-minute summary per program. Nothing is stopped.
func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, core.ConnectionsSnapshot())
}

func (s *Server) handleCloseConnections(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "closed": core.CloseConnections()})
}

// examiner runs the environment checks; a server examines with doctor.Run.
type examiner func(ctx context.Context, system doctor.System) []doctor.Finding

// handleDoctor runs the environment checks from inside the daemon. The daemon
// holds its own ports, so they are not among the ones expected to be free.
func (s *Server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	writeJSON(w, map[string]any{"findings": s.examine(ctx, s.app.DoctorSystem())})
}
