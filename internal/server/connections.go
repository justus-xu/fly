package server

import (
	"context"
	"net/http"
	"time"

	"fly/internal/core"
	"fly/internal/doctor"
	"fly/internal/upgrade"
)

// handleConnections reports who is using fly: every live connection with the
// program that opened it, and a ten-minute summary per program. Nothing is stopped.
func (s *Server) handleConnections(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, core.ConnectionsSnapshot())
}

func (s *Server) handleCloseConnections(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]any{"ok": true, "closed": core.CloseConnections()})
}

func (s *Server) handleCloseConnection(w http.ResponseWriter, r *http.Request) {
	if !core.CloseConnection(r.PathValue("id")) {
		http.Error(w, "连接已不存在或无法断开", http.StatusNotFound)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "closed": 1})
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

// handleVersionCheck only compares the local build to the configured upstream.
// It never installs or restarts fly and accepts no source or remote override.
func (s *Server) handleVersionCheck(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	status, err := s.checkVersion(ctx)
	if err != nil {
		http.Error(w, "无法比较版本：请在终端运行 fly upgrade --check 查看原因", http.StatusServiceUnavailable)
		return
	}
	current := status.Current() && status.Behind == 0 && !status.Dirty
	note := "本地构建和上游一致"
	switch {
	case status.Dirty || status.Ahead > 0 && status.Behind > 0:
		note = "源码存在本地修改或分支已分叉，请先检查分支"
	case status.Behind > 0:
		note = "上游有新提交；请在终端运行 fly upgrade --check"
	case !status.Current():
		note = "正在运行的版本与本地源码不同；请检查构建版本"
	case status.Ahead > 0:
		note = "本地分支领先上游"
	}
	writeJSON(w, map[string]any{"up_to_date": current, "latest": upgrade.Short(status.UpstreamRef), "message": note})
}
