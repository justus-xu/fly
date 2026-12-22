package server

import (
	"encoding/json"
	"fly/internal/app"
	"fly/internal/config"
	"fly/internal/core"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// call sends a request to the console the way the page does and records the response.
func call(s *Server, method, path, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:7889"+path, strings.NewReader(body))
	w := httptest.NewRecorder()
	s.http.Handler.ServeHTTP(w, r)
	return w
}

type listed struct {
	Profiles []struct {
		ID           string `json:"id"`
		Name         string `json:"name"`
		URL          string `json:"url"`
		Imported     bool   `json:"imported"`
		Host         string `json:"host"`
		Current      bool   `json:"current"`
		RefreshHours int    `json:"refresh_hours"`
		Error        string `json:"error"`
		Info         *struct {
			Nodes int `json:"nodes"`
		} `json:"info"`
	} `json:"profiles"`
	Current json.RawMessage `json:"current"`
}

func listProfiles(t *testing.T, s *Server) listed {
	t.Helper()
	w := call(s, "GET", "/api/profiles", "")
	if w.Code != 200 {
		t.Fatalf("list returned %d: %s", w.Code, w.Body.String())
	}
	var out listed
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestProfilesAPI(t *testing.T) {
	if err := core.Init(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	defer core.StopMixed()
	cfg := config.Default("")
	holder, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	cfg.MixedPort = holder.Addr().(*net.TCPAddr).Port
	holder.Close()
	a := &app.App{Dir: t.TempDir(), Cfg: cfg}
	s := New(a, "test")

	if out := listProfiles(t, s); len(out.Profiles) != 0 || strings.TrimSpace(string(out.Current)) != "null" {
		t.Fatalf("fresh install lists profiles: %+v %s", out.Profiles, out.Current)
	}
	content := "proxies:\\n- {name: local, type: http, server: 127.0.0.1, port: 1}\\nrules:\\n- MATCH,DIRECT\\n"
	w := call(s, "POST", "/api/profiles", `{"name":"Local","refresh_hours":0,"content":"`+content+`"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"`) {
		t.Fatalf("add returned %d: %s", w.Code, w.Body.String())
	}
	first := listProfiles(t, s).Profiles[0]
	if !first.Current || !first.Imported || first.Host != "本地文件" || first.RefreshHours != 0 || first.Info == nil || first.Info.Nodes != 1 {
		t.Fatalf("added profile listed wrong: %+v", first)
	}

	// The single-subscription endpoints earlier pages used describe the current profile.
	w = call(s, "GET", "/api/subscription", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"Local"`) || !strings.Contains(w.Body.String(), `"imported":true`) {
		t.Fatalf("legacy read = %d %s", w.Code, w.Body.String())
	}
	w = call(s, "GET", "/api/info", "")
	if !strings.Contains(w.Body.String(), `"profile":{"id":"`+first.ID+`","imported":false,"name":"Local"`) && !strings.Contains(w.Body.String(), `"name":"Local"`) {
		t.Fatalf("info lacks the current profile: %s", w.Body.String())
	}

	// A refused profile is reported without its address and leaves the list alone.
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>login</html>")) }))
	defer bad.Close()
	w = call(s, "POST", "/api/profiles", `{"name":"Bad","url":"`+bad.URL+`"}`)
	if w.Code != 400 || strings.Contains(w.Body.String(), bad.URL) || len(listProfiles(t, s).Profiles) != 1 {
		t.Fatalf("bad add = %d %q", w.Code, w.Body.String())
	}
	w = call(s, "POST", "/api/profiles", `{"name":"Local","content":"`+content+`"}`)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "已有名为") {
		t.Fatalf("duplicate name = %d %q", w.Code, w.Body.String())
	}
	w = call(s, "POST", "/api/profiles", `not json`)
	if w.Code != 400 {
		t.Fatalf("garbage accepted: %d", w.Code)
	}

	// A second profile becomes the current one; switching back works by name.
	w = call(s, "POST", "/api/profiles", `{"name":"Second","content":"`+content+`"}`)
	if w.Code != 200 {
		t.Fatalf("second add = %d %s", w.Code, w.Body.String())
	}
	out := listProfiles(t, s)
	if len(out.Profiles) != 2 || !out.Profiles[1].Current || out.Profiles[0].Current {
		t.Fatalf("second profile not active: %+v", out.Profiles)
	}
	second := out.Profiles[1]
	w = call(s, "PUT", "/api/profiles/current", `{"name":"LOCAL"}`)
	if w.Code != 200 {
		t.Fatalf("switch = %d %s", w.Code, w.Body.String())
	}
	w = call(s, "PUT", "/api/profiles/current", `{"id":"missing"}`)
	if w.Code != 404 {
		t.Fatalf("switch to unknown = %d", w.Code)
	}

	// Editing replaces the listed fields; an absent interval keeps its value.
	w = call(s, "PATCH", "/api/profiles/"+first.ID, `{"name":"Renamed","insecure_tls":true}`)
	if w.Code != 200 {
		t.Fatalf("edit = %d %s", w.Code, w.Body.String())
	}
	out = listProfiles(t, s)
	if out.Profiles[0].Name != "Renamed" || out.Profiles[0].RefreshHours != 0 || !out.Profiles[0].Current {
		t.Fatalf("edit not applied: %+v", out.Profiles[0])
	}
	w = call(s, "PATCH", "/api/profiles/missing", `{"name":"x"}`)
	if w.Code != 404 {
		t.Fatalf("editing an unknown profile = %d", w.Code)
	}
	w = call(s, "PATCH", "/api/profiles/"+second.ID, `{"name":"Renamed"}`)
	if w.Code != 400 {
		t.Fatalf("rename to a taken name = %d", w.Code)
	}

	// An inactive profile updates synchronously and reports its outcome.
	s.updating.Store(true)
	w = call(s, "POST", "/api/profiles/"+second.ID+"/update", "")
	s.updating.Store(false)
	if w.Code != 409 {
		t.Fatalf("updating while updating = %d, want 409", w.Code)
	}
	w = call(s, "POST", "/api/profiles/"+second.ID+"/update", "")
	if w.Code != 400 {
		t.Fatalf("updating an import = %d %s", w.Code, w.Body.String())
	}
	w = call(s, "POST", "/api/profiles/missing/update", "")
	if w.Code != 404 {
		t.Fatalf("updating an unknown profile = %d", w.Code)
	}

	// Deleting follows the same rule as the CLI: remove, then switch or stop.
	w = call(s, "DELETE", "/api/profiles/"+second.ID, "")
	if w.Code != 200 || len(listProfiles(t, s).Profiles) != 1 {
		t.Fatalf("delete = %d %s", w.Code, w.Body.String())
	}
	if !listProfiles(t, s).Profiles[0].Current {
		t.Fatal("deleting an inactive profile changed the current one")
	}
	w = call(s, "DELETE", "/api/profiles/Renamed", "")
	if w.Code != 200 || a.HasSubscription() || len(listProfiles(t, s).Profiles) != 0 {
		t.Fatalf("delete by name = %d %s", w.Code, w.Body.String())
	}
	w = call(s, "DELETE", "/api/profiles/"+first.ID, "")
	if w.Code != 404 {
		t.Fatalf("deleting twice = %d", w.Code)
	}
}

func TestProfileChangesWaitForOtherWork(t *testing.T) {
	a := &app.App{Dir: t.TempDir(), Cfg: config.Default("")}
	s := New(a, "test")
	for _, target := range []struct{ method, path, body string }{
		{"POST", "/api/profiles", `{"url":"https://example.org/sub"}`},
		{"PUT", "/api/profiles/current", `{"id":"x"}`},
		{"PATCH", "/api/profiles/x", `{"name":"x"}`},
		{"DELETE", "/api/profiles/x", ""},
	} {
		s.updating.Store(true)
		if w := call(s, target.method, target.path, target.body); w.Code != 409 {
			t.Fatalf("%s %s while updating = %d, want 409", target.method, target.path, w.Code)
		}
		s.updating.Store(false)
		a.SetStarting(true)
		if w := call(s, target.method, target.path, target.body); w.Code != 409 {
			t.Fatalf("%s %s while starting = %d, want 409", target.method, target.path, w.Code)
		}
		a.SetStarting(false)
	}
}
