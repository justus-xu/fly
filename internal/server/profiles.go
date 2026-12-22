package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"fly/internal/app"
	"fly/internal/config"
	"fly/internal/sub"
)

// profileBody carries the editable fields of a profile; Content marks a local import.
type profileBody struct {
	Name          string  `json:"name"`
	URL           string  `json:"url"`
	DownloadProxy string  `json:"download_proxy"`
	UserAgent     string  `json:"user_agent"`
	InsecureTLS   bool    `json:"insecure_tls"`
	RefreshHours  *int    `json:"refresh_hours"` // absent keeps the current value
	Content       *string `json:"content"`
}

// apply returns the profile an edit describes: existing with the given fields replaced.
func (b profileBody) apply(existing config.Profile) (config.Profile, []byte) {
	p := existing
	if b.RefreshHours != nil {
		p.RefreshHours = *b.RefreshHours
	}
	p.Name, p.URL, p.DownloadProxy, p.UserAgent, p.InsecureTLS = b.Name, b.URL, b.DownloadProxy, b.UserAgent, b.InsecureTLS
	var content []byte
	if b.Content != nil {
		content = []byte(*b.Content)
	}
	return p, content
}

func decodeProfile(w http.ResponseWriter, r *http.Request) (profileBody, bool) {
	var body profileBody
	r.Body = http.MaxBytesReader(w, r.Body, 2*sub.MaxBody+65536)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "输入无效或文件超过 8 MiB", 400)
		return body, false
	}
	return body, true
}

// begin admits one profile change at a time and never while the core is starting.
func (s *Server) begin(w http.ResponseWriter) bool {
	if s.app.Starting() {
		http.Error(w, "正在启动，请稍后再试", 409)
		return false
	}
	if !s.updating.CompareAndSwap(false, true) {
		http.Error(w, "订阅正在更新，请稍后再试", 409)
		return false
	}
	s.updateEr.Store("")
	_ = s.checks.Cancel("", "正在替换订阅，请完成后重新测试")
	return true
}

// profileError reports a failed change. Neither the response nor the polled
// update_err ever contains a subscription address.
func (s *Server) profileError(w http.ResponseWriter, err error) {
	safe := sub.Redact(err.Error())
	s.updateEr.Store(safe)
	status := http.StatusBadRequest
	switch {
	case errors.Is(err, app.ErrNoProfile):
		status = http.StatusNotFound
	case strings.Contains(safe, "保存") || strings.Contains(safe, "磁盘"):
		status = http.StatusInternalServerError
	}
	http.Error(w, safe, status)
}

// profileView is one saved subscription as the console lists it.
func profileView(st app.ProfileState) map[string]any {
	p := st.Profile
	view := map[string]any{
		"id": p.ID, "name": p.Name, "url": p.URL, "imported": p.Imported, "host": p.Host(),
		"download_proxy": p.DownloadProxy, "user_agent": p.UserAgent, "insecure_tls": p.InsecureTLS,
		"refresh_hours": p.RefreshHours, "current": st.Current, "error": st.Err,
	}
	if !p.Updated.IsZero() {
		view["updated"] = p.Updated.Unix()
	}
	if st.Info != nil {
		view["info"] = map[string]any{
			"used": st.Info.Used(), "total": st.Info.Total, "expire": st.Info.Expire,
			"fetched_at": st.Info.FetchedAt.Unix(), "nodes": st.Info.Nodes, "skipped": st.Info.Skipped,
			"title": st.Info.Title, "home": st.Info.Home, "refresh_hint": st.Info.RefreshHint,
			"dns_applied": st.Info.DNS, "groups": st.Info.Groups,
		}
	}
	return view
}

func (s *Server) handleProfiles(w http.ResponseWriter, r *http.Request) {
	list, current := []map[string]any{}, map[string]any(nil)
	for _, st := range s.app.ProfileStates() {
		view := profileView(st)
		list = append(list, view)
		if st.Current {
			current = view
		}
	}
	writeJSON(w, map[string]any{"profiles": list, "current": current, "updating": s.updating.Load()})
}

func (s *Server) handleAddProfile(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeProfile(w, r)
	if !ok {
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.updating.Store(false)
	p, content := body.apply(config.Profile{RefreshHours: config.DefaultRefreshHours})
	p, err := s.app.AddProfile(r.Context(), p, content)
	if err != nil {
		s.profileError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "id": p.ID, "message": "订阅已验证并启用"})
}

func (s *Server) handleUpdateProfile(w http.ResponseWriter, r *http.Request) {
	body, ok := decodeProfile(w, r)
	if !ok {
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.updating.Store(false)
	existing, _, found := s.app.ConfigSnapshot().Find(r.PathValue("id"))
	if !found {
		http.Error(w, "订阅不存在", 404)
		return
	}
	p, content := body.apply(existing)
	if _, err := s.app.UpdateProfile(r.Context(), existing.ID, p, content); err != nil {
		s.profileError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "id": p.ID, "message": "订阅已保存"})
}

func (s *Server) handleActivateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&body) != nil {
		http.Error(w, "订阅无效", 400)
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.updating.Store(false)
	query := body.ID
	if query == "" {
		query = body.Name
	}
	if err := s.app.ActivateProfile(r.Context(), query); err != nil {
		s.profileError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "已切换订阅"})
}

func (s *Server) handleRemoveProfile(w http.ResponseWriter, r *http.Request) {
	if !s.begin(w) {
		return
	}
	defer s.updating.Store(false)
	if err := s.app.RemoveProfile(r.Context(), r.PathValue("id")); err != nil {
		s.profileError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "订阅已删除"})
}

// handleRefreshProfile re-downloads one profile. The running one reloads in the
// background like /api/update; another one is updated before the response so the
// caller learns the outcome directly.
func (s *Server) handleRefreshProfile(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	profile, _, found := s.app.ConfigSnapshot().Find(id)
	if !found {
		http.Error(w, "订阅不存在", 404)
		return
	}
	if profile.ID == s.app.ConfigSnapshot().Current {
		s.startRefresh(w)
		return
	}
	if !s.begin(w) {
		return
	}
	defer s.updating.Store(false)
	if err := s.app.RefreshProfile(profile.ID); err != nil {
		s.profileError(w, err)
		return
	}
	writeJSON(w, map[string]any{"ok": true, "message": "订阅已更新"})
}
