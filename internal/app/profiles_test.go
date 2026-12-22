package app

import (
	"bytes"
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/sub"
)

// nodeName is a subscription whose single node can be renamed while it runs.
type nodeName struct{ atomic.Value }

func nodeSource(name string) *nodeName {
	n := &nodeName{}
	n.Store(name)
	return n
}
func (n *nodeName) set(name string) { n.Store(name) }

func (n *nodeName) serve() *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "proxies:\n- {name: %s, type: http, server: 127.0.0.1, port: 1}\nrules:\n- MATCH,DIRECT\n", n.Load())
	}))
}

// newTestApp runs real transactions against a proxy port nobody else holds.
func newTestApp(t *testing.T) *App {
	t.Helper()
	cfg := config.Default("")
	var err error
	if cfg.MixedPort, err = freePort(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(core.StopMixed)
	return &App{Dir: t.TempDir(), Cfg: cfg}
}

// freePort reserves a loopback port and releases it for the core to bind.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port, nil
}

func mustAdd(t *testing.T, a *App, name, url string) config.Profile {
	t.Helper()
	p, err := a.AddProfile(context.Background(), config.Profile{Name: name, URL: url, RefreshHours: 24}, nil)
	if err != nil {
		t.Fatalf("add %s: %v", name, err)
	}
	return p
}

func runningNode(t *testing.T) string {
	t.Helper()
	selected, err := core.SelectedProxy()
	if err != nil {
		t.Fatal(err)
	}
	return selected.Name()
}

func mustLoad(t *testing.T, a *App) config.Config {
	t.Helper()
	persisted, err := config.Load(a.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return *persisted
}

func TestProfilesSwitchWithoutSharingContent(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first, second := one.serve(), two.serve()
	defer first.Close()
	defer second.Close()
	p := mustAdd(t, a, "One", first.URL)
	if a.Active().ID != p.ID || a.Nodes != 1 || runningNode(t) != "one" {
		t.Fatalf("first profile not running: %+v nodes=%d", a.Active(), a.Nodes)
	}
	q := mustAdd(t, a, "Two", second.URL)
	if persisted := mustLoad(t, a); len(persisted.Profiles) != 2 || persisted.Current != q.ID {
		t.Fatalf("saved list = %+v", persisted)
	}
	if runningNode(t) != "two" {
		t.Fatal("adding a profile did not activate it")
	}
	if err := a.ActivateProfile(context.Background(), "ONE"); err != nil {
		t.Fatal(err)
	}
	if runningNode(t) != "one" || a.Active().ID != p.ID || mustLoad(t, a).Current != p.ID {
		t.Fatal("switch by name did not activate the first profile")
	}
	// Each profile keeps its own cached copy under its own address.
	for _, url := range []string{first.URL, second.URL} {
		if _, _, ok := sub.LoadSourceCache(a.Dir, url); !ok {
			t.Fatalf("cache of %s missing", url)
		}
	}
	states := a.ProfileStates()
	if len(states) != 2 || !states[0].Current || states[0].Info == nil || states[0].Info.Nodes != 1 || states[1].Info == nil || states[1].Info.Nodes != 1 {
		t.Fatalf("listing = %+v", states)
	}
	if a.SubscriptionURL() != first.URL {
		t.Fatal("SubscriptionURL does not describe the running profile")
	}
}

func TestFailedAddKeepsCurrentProfile(t *testing.T) {
	a := newTestApp(t)
	one := nodeSource("one")
	first := one.serve()
	defer first.Close()
	p := mustAdd(t, a, "One", first.URL)
	before := mustLoad(t, a)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<!doctype html><title>Login</title>"))
	}))
	defer bad.Close()
	if _, err := a.AddProfile(context.Background(), config.Profile{Name: "Bad", URL: bad.URL, RefreshHours: 24}, nil); err == nil {
		t.Fatal("HTML page accepted as a profile")
	}
	if after := mustLoad(t, a); len(after.Profiles) != 1 || after.Current != before.Current {
		t.Fatalf("failed add changed the saved list: %+v", after)
	}
	if _, err := a.AddProfile(context.Background(), config.Profile{Name: "One", URL: first.URL, RefreshHours: 24}, nil); err == nil || !strings.Contains(err.Error(), "已有名为") {
		t.Fatalf("duplicate name accepted: %v", err)
	}
	if a.Active().ID != p.ID || runningNode(t) != "one" {
		t.Fatal("failed adds changed the running profile")
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, bad.URL); ok {
		t.Fatal("rejected profile left a cache behind")
	}
}

func TestFailedSwitchKeepsRunningProfile(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first, second := one.serve(), two.serve()
	defer first.Close()
	p := mustAdd(t, a, "One", first.URL)
	q := mustAdd(t, a, "Two", second.URL)
	if err := a.ActivateProfile(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	second.Close()
	if err := sub.RemoveSourceCache(a.Dir, second.URL); err != nil {
		t.Fatal(err)
	}
	if err := a.ActivateProfile(context.Background(), q.ID); err == nil {
		t.Fatal("switch to a profile without any content accepted")
	}
	if err := a.ActivateProfile(context.Background(), "missing"); err == nil {
		t.Fatal("switch to an unknown profile accepted")
	}
	if runningNode(t) != "one" || a.Active().ID != p.ID || mustLoad(t, a).Current != p.ID {
		t.Fatal("failed switch changed the running profile")
	}
}

func TestSwitchUsesOnlyTheTargetsOwnCache(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first, second := one.serve(), two.serve()
	p := mustAdd(t, a, "One", first.URL)
	q := mustAdd(t, a, "Two", second.URL)
	if err := a.ActivateProfile(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	// Two is offline but has an accepted copy of its own.
	second.Close()
	if err := a.ActivateProfile(context.Background(), q.ID); err != nil {
		t.Fatalf("switch with cache refused: %v", err)
	}
	if runningNode(t) != "two" || !strings.Contains(a.LastErr, "缓存") || mustLoad(t, a).Current != q.ID {
		t.Fatalf("cached switch state: node=%s warning=%q", runningNode(t), a.LastErr)
	}
	// One is offline and has no copy: the running copy of Two is never borrowed for it.
	first.Close()
	if err := sub.RemoveSourceCache(a.Dir, first.URL); err != nil {
		t.Fatal(err)
	}
	if err := a.ActivateProfile(context.Background(), p.ID); err == nil {
		t.Fatal("switch borrowed another profile's cache")
	}
	if runningNode(t) != "two" || mustLoad(t, a).Current != q.ID {
		t.Fatal("failed switch did not stay on the cached profile")
	}
}

func TestRefreshingInactiveProfileNeverReloadsCore(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two-v1")
	first, second := one.serve(), two.serve()
	defer first.Close()
	defer second.Close()
	p := mustAdd(t, a, "One", first.URL)
	q := mustAdd(t, a, "Two", second.URL)
	if err := a.ActivateProfile(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	generation, running := a.generation, bytes.Clone(a.cfgBytes)
	a.mu.Unlock()
	two.set("two-v2")
	if err := a.RefreshProfile(q.ID); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	same := generation == a.generation && bytes.Equal(running, a.cfgBytes)
	a.mu.Unlock()
	if !same || runningNode(t) != "one" {
		t.Fatal("refreshing an inactive profile touched the core")
	}
	_, info, ok := sub.LoadSourceCache(a.Dir, second.URL)
	if !ok || info == nil || info.Nodes != 1 || info.FetchedAt.IsZero() {
		t.Fatalf("inactive profile cache not refreshed: %v", info)
	}
	updated := mustLoad(t, a)
	twoProfile, _, _ := updated.Find(q.ID)
	if twoProfile.Updated.IsZero() {
		t.Fatal("refresh time not saved")
	}
	for _, st := range a.ProfileStates() {
		if st.Profile.ID == q.ID && (st.Current || st.Info == nil || st.Info.FetchedAt.Before(time.Now().Add(-time.Minute))) {
			t.Fatalf("stale listing for the refreshed profile: %+v", st)
		}
	}
	if err := a.RefreshProfile("missing"); err == nil {
		t.Fatal("unknown profile refreshed")
	}
}

func TestFailedBackgroundRefreshIsReportedAndNotHammered(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first := one.serve()
	defer first.Close()
	var hits atomic.Int32
	var down atomic.Bool
	second := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if down.Load() {
			http.Error(w, "offline", 503)
			return
		}
		fmt.Fprintf(w, "proxies:\n- {name: %s, type: http, server: 127.0.0.1, port: 1}\nrules:\n- MATCH,DIRECT\n", two.Load())
	}))
	defer second.Close()
	p := mustAdd(t, a, "One", first.URL)
	q := mustAdd(t, a, "Two", second.URL)
	if err := a.ActivateProfile(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if errs := a.refreshDue(time.Now()); len(errs) != 0 {
		t.Fatalf("profiles refreshed before their interval: %v", errs)
	}
	// Age the inactive profile so its interval has elapsed.
	cfg := a.ConfigSnapshot()
	cfg.Touch(q.ID, time.Now().Add(-25*time.Hour))
	a.setConfig(&cfg)
	down.Store(true)
	before := hits.Load()
	if errs := a.refreshDue(time.Now()); len(errs) != 1 || hits.Load() != before+1 {
		t.Fatalf("due profile not refreshed once: %v hits=%d", errs, hits.Load()-before)
	}
	var reported string
	for _, st := range a.ProfileStates() {
		if st.Profile.ID == q.ID {
			reported = st.Err
		}
	}
	if reported == "" || strings.Contains(reported, second.URL) {
		t.Fatalf("failure not reported safely: %q", reported)
	}
	if runningNode(t) != "one" {
		t.Fatal("background failure changed the running profile")
	}
	// The failed source is left alone until the retry gap has passed.
	if errs := a.refreshDue(time.Now()); len(errs) != 0 || hits.Load() != before+1 {
		t.Fatalf("failed source polled again immediately: %v", errs)
	}
	down.Store(false)
	if errs := a.refreshDue(time.Now().Add(retryGap)); len(errs) != 0 || hits.Load() != before+2 {
		t.Fatalf("source not retried after the gap: %v hits=%d", errs, hits.Load()-before)
	}
	for _, st := range a.ProfileStates() {
		if st.Profile.ID == q.ID && st.Err != "" {
			t.Fatal("error not cleared after a successful refresh")
		}
	}
}

func TestRemoveProfileSwitchesOrStops(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first, second := one.serve(), two.serve()
	defer first.Close()
	defer second.Close()
	p := mustAdd(t, a, "One", first.URL)
	q := mustAdd(t, a, "Two", second.URL)
	// Removing an inactive profile only edits the list.
	if err := a.RemoveProfile(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	if cfg := a.ConfigSnapshot(); len(cfg.Profiles) != 1 || cfg.Current != q.ID || runningNode(t) != "two" {
		t.Fatalf("inactive removal changed the runtime: %+v", cfg)
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, first.URL); ok {
		t.Fatal("removed profile kept its cache")
	}
	if cfg := mustLoad(t, a); len(cfg.Profiles) != 1 {
		t.Fatal("inactive removal not saved")
	}
	// Removing the running profile switches to the one that is left.
	r := mustAdd(t, a, "One again", first.URL)
	if err := a.RemoveProfile(context.Background(), "Two"); err != nil {
		t.Fatal(err)
	}
	if cfg := a.ConfigSnapshot(); len(cfg.Profiles) != 1 || cfg.Current != r.ID || runningNode(t) != "one" {
		t.Fatalf("removing the running profile did not switch: %+v", cfg)
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, second.URL); ok {
		t.Fatal("removed running profile kept its cache")
	}
	// Removing the last profile stops the proxy and leaves a clean file.
	if err := a.RemoveProfile(context.Background(), r.ID); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	empty := len(a.cfgBytes) == 0 && a.Info == nil
	a.mu.Unlock()
	if cfg := a.ConfigSnapshot(); !empty || len(cfg.Profiles) != 0 || cfg.Current != "" || a.HasSubscription() {
		t.Fatalf("last removal left state behind: %+v", cfg)
	}
	if cfg := mustLoad(t, a); len(cfg.Profiles) != 0 || cfg.Current != "" {
		t.Fatal("last removal not saved")
	}
	if len(a.ProfileStates()) != 0 {
		t.Fatal("listing after removing everything")
	}
	// Adding works again from the empty state.
	if s := mustAdd(t, a, "One", first.URL); mustLoad(t, a).Current != s.ID || runningNode(t) != "one" {
		t.Fatal("adding after removing everything failed")
	}
}

func TestUpdateProfileVerifiesNewAddressBeforeSaving(t *testing.T) {
	a := newTestApp(t)
	one, next := nodeSource("one"), nodeSource("next")
	first, second := one.serve(), next.serve()
	defer first.Close()
	defer second.Close()
	p := mustAdd(t, a, "One", first.URL)
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("<html>login</html>")) }))
	defer bad.Close()
	edit := func(url, name string) config.Profile {
		return config.Profile{Name: name, URL: url, RefreshHours: 12}
	}
	if _, err := a.UpdateProfile(context.Background(), p.ID, edit(bad.URL, "One"), nil); err == nil {
		t.Fatal("unverified address accepted")
	}
	if persisted := mustLoad(t, a); persisted.Active().URL != first.URL || a.Active().URL != first.URL || runningNode(t) != "one" {
		t.Fatal("failed edit changed the address")
	}
	// Metadata only: saved, but the running configuration is left alone.
	a.mu.Lock()
	generation := a.generation
	a.mu.Unlock()
	saved, err := a.UpdateProfile(context.Background(), p.ID, edit(first.URL, "Renamed"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Name != "Renamed" || saved.RefreshHours != 12 || a.Generation() != generation || mustLoad(t, a).Active().Name != "Renamed" {
		t.Fatalf("metadata edit = %+v", saved)
	}
	// A new address is downloaded and verified, then replaces the old copy.
	if _, err = a.UpdateProfile(context.Background(), "Renamed", edit(second.URL, "Renamed"), nil); err != nil {
		t.Fatal(err)
	}
	if runningNode(t) != "next" || mustLoad(t, a).Active().URL != second.URL {
		t.Fatal("verified address not activated")
	}
	// The replaced address keeps its own record; nothing of it is read for the new one.
	if _, _, ok := sub.LoadSourceCache(a.Dir, first.URL); !ok {
		t.Fatal("replaced address lost its cache")
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, second.URL); !ok {
		t.Fatal("new address has no cache")
	}
	if _, err := a.UpdateProfile(context.Background(), "missing", edit(second.URL, "x"), nil); err == nil {
		t.Fatal("unknown profile updated")
	}
}

func TestUpdatingInactiveProfileNeverReloadsCore(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first, second := one.serve(), two.serve()
	defer first.Close()
	defer second.Close()
	p := mustAdd(t, a, "One", first.URL)
	q := mustAdd(t, a, "Two", second.URL)
	if err := a.ActivateProfile(context.Background(), p.ID); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	generation, running := a.generation, bytes.Clone(a.cfgBytes)
	a.mu.Unlock()
	third := nodeSource("three")
	moved := third.serve()
	defer moved.Close()
	if _, err := a.UpdateProfile(context.Background(), q.ID, config.Profile{Name: "Two", URL: moved.URL, RefreshHours: 24}, nil); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	same := generation == a.generation && bytes.Equal(running, a.cfgBytes)
	a.mu.Unlock()
	if !same || runningNode(t) != "one" || a.Active().ID != p.ID {
		t.Fatal("editing an inactive profile touched the core")
	}
	updated, _, _ := mustLoad(t, a).Find(q.ID)
	if updated.URL != moved.URL {
		t.Fatal("inactive edit not saved")
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, moved.URL); !ok {
		t.Fatal("inactive edit has no verified copy")
	}
	// The verified copy is what a later switch runs.
	if err := a.ActivateProfile(context.Background(), q.ID); err != nil {
		t.Fatal(err)
	}
	if runningNode(t) != "three" {
		t.Fatal("switch after edit did not run the verified content")
	}
}

func TestReimportReplacesLocalContentAndRemoteProfile(t *testing.T) {
	a := newTestApp(t)
	one := nodeSource("one")
	first := one.serve()
	defer first.Close()
	p := mustAdd(t, a, "One", first.URL)
	body := []byte("proxies:\n- {name: pasted, type: http, server: 127.0.0.1, port: 1}\nrules:\n- MATCH,DIRECT\n")
	if _, err := a.UpdateProfile(context.Background(), p.ID, config.Profile{Name: "One", RefreshHours: 24}, body); err != nil {
		t.Fatal(err)
	}
	active := a.Active()
	if !active.Imported || active.URL != "" || runningNode(t) != "pasted" || !mustLoad(t, a).Active().Imported {
		// The list on disk must agree with the running profile.
		t.Fatalf("re-import state: %+v", active)
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, active.Source()); !ok {
		t.Fatal("pasted content not kept")
	}
	if _, _, ok := sub.LoadSourceCache(a.Dir, first.URL); !ok {
		t.Fatal("replaced address lost its cache")
	}
	if _, err := a.UpdateProfile(context.Background(), p.ID, config.Profile{Name: "One", RefreshHours: 24}, []byte("garbage")); err == nil {
		t.Fatal("invalid pasted content accepted")
	}
	if runningNode(t) != "pasted" {
		t.Fatal("invalid re-import changed the running profile")
	}
}

func TestLegacyReplaceKeepsProfileAndCreatesTheFirst(t *testing.T) {
	a := newTestApp(t)
	one, two := nodeSource("one"), nodeSource("two")
	first, second := one.serve(), two.serve()
	defer first.Close()
	defer second.Close()
	// Without any profile the old call creates one.
	if err := a.ChangeSubscription(context.Background(), first.URL, "http://127.0.0.1:7897", nil); err != nil {
		t.Fatal(err)
	}
	p := mustLoad(t, a).Active()
	if len(mustLoad(t, a).Profiles) != 1 || p.DownloadProxy != "http://127.0.0.1:7897" {
		t.Fatalf("legacy replace did not create a profile: %+v", p)
	}
	// With one it replaces the address in place and keeps the name.
	if err := a.ChangeSubscription(context.Background(), second.URL, "", nil); err != nil {
		t.Fatal(err)
	}
	after := mustLoad(t, a).Active()
	if after.ID != p.ID || after.URL != second.URL || len(mustLoad(t, a).Profiles) != 1 || runningNode(t) != "two" {
		t.Fatalf("legacy replace changed the profile identity: %+v", after)
	}
}

func TestUnnamedProfileTakesTheProvidersTitle(t *testing.T) {
	a := newTestApp(t)
	var title atomic.Value
	title.Store("attachment; filename=\"Provider A.yaml\"")
	named := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Disposition", title.Load().(string))
		w.Header().Set("Profile-Web-Page-Url", "https://provider.example.org/home")
		fmt.Fprint(w, "proxies:\n- {name: node, type: http, server: 127.0.0.1, port: 1}\nrules:\n- MATCH,DIRECT\n")
	}))
	defer named.Close()
	untitled := nodeSource("node")
	plain := untitled.serve()
	defer plain.Close()

	unnamed, err := a.AddProfile(context.Background(), config.Profile{URL: named.URL, RefreshHours: 24}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if unnamed.Name != "Provider A" || mustLoad(t, a).Active().Name != "Provider A" {
		t.Fatalf("provider title not used: %+v", unnamed)
	}
	if _, info, ok := sub.LoadSourceCache(a.Dir, named.URL); !ok || info == nil || info.Home != "https://provider.example.org/home" {
		t.Fatalf("provider home page not recorded: %+v", info)
	}
	// An explicit name always wins.
	explicit, err := a.AddProfile(context.Background(), config.Profile{Name: "Mine", URL: plain.URL, RefreshHours: 24}, nil)
	if err != nil || explicit.Name != "Mine" {
		t.Fatalf("explicit name = %+v %v", explicit, err)
	}
	// Without any title the address is the name.
	title.Store("")
	third, err := a.AddProfile(context.Background(), config.Profile{URL: named.URL + "?again", RefreshHours: 24}, nil)
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(named.URL, "http://"), ":")
	if third.Name != host {
		t.Fatalf("fallback name = %q, want %q", third.Name, host)
	}
	// A title another profile already uses is not taken twice.
	title.Store("attachment; filename=\"Mine.yaml\"")
	fourth, err := a.AddProfile(context.Background(), config.Profile{URL: named.URL + "?fourth", RefreshHours: 24}, nil)
	if err != nil || fourth.Name == "Mine" || fourth.Name != host+" 2" {
		t.Fatalf("duplicate title taken: %+v %v", fourth, err)
	}
}

func TestAutomaticNamesNeverCollide(t *testing.T) {
	a := newTestApp(t)
	one := nodeSource("node")
	first := one.serve()
	defer first.Close()
	for i := 0; i < 3; i++ {
		if _, err := a.AddProfile(context.Background(), config.Profile{URL: fmt.Sprintf("%s?%d", first.URL, i), RefreshHours: 24}, nil); err != nil {
			t.Fatal(err)
		}
	}
	var names []string
	for _, st := range a.ProfileStates() {
		names = append(names, st.Profile.Name)
	}
	host, _, _ := strings.Cut(strings.TrimPrefix(first.URL, "http://"), ":")
	if strings.Join(names, "|") != host+"|"+host+" 2|"+host+" 3" {
		t.Fatalf("automatic names = %v", names)
	}
	// A typed name that is already taken is still refused.
	if _, err := a.AddProfile(context.Background(), config.Profile{Name: host + " 2", URL: first.URL + "?x", RefreshHours: 24}, nil); err == nil {
		t.Fatal("explicit duplicate name accepted")
	}
}
