package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"fly/internal/sub"
)

func TestLegacySingleSubscriptionMigratesToProfile(t *testing.T) {
	dir := t.TempDir()
	legacy := "mixed-port: 7888\nadmin-addr: 127.0.0.1:7889\nsubscription-url: https://example.org/sub\n"
	if err := os.WriteFile(filepath.Join(dir, "fly.yaml"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Profiles) != 1 || c.Current == "" {
		t.Fatalf("legacy file not migrated: %+v", c)
	}
	p := c.Active()
	if p.URL != "https://example.org/sub" || p.Imported || p.Name != "example.org" || p.RefreshHours != DefaultRefreshHours {
		t.Fatalf("migrated profile lost fields: %+v", p)
	}
	written, err := os.ReadFile(filepath.Join(dir, "fly.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(written), "subscription-url") || !strings.Contains(string(written), "profiles:") {
		t.Fatalf("legacy fields written back: %s", written)
	}
	again, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Profiles) != 1 || again.Current != p.ID {
		t.Fatalf("second load changed the profile: %+v", again)
	}
}

func TestLegacyImportKeepsItsContentAndOptions(t *testing.T) {
	dir := t.TempDir()
	body := []byte("proxies:\n- {name: local, type: http, server: 127.0.0.1, port: 1}\n")
	if err := sub.SaveSourceCache(dir, ImportedSource, body, &sub.Info{}); err != nil {
		t.Fatal(err)
	}
	legacy := "mixed-port: 7888\nadmin-addr: 127.0.0.1:7889\nimported: true\ndownload-proxy: http://127.0.0.1:7897\n"
	if err := os.WriteFile(filepath.Join(dir, "fly.yaml"), []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	p := c.Active()
	if !p.Imported || p.URL != "" || p.Name != "本地导入" || p.DownloadProxy != "http://127.0.0.1:7897" {
		t.Fatalf("imported profile migrated wrong: %+v", p)
	}
	if cached, _, ok := sub.LoadSourceCache(dir, p.Source()); !ok || string(cached) != string(body) {
		t.Fatal("imported content was not carried over")
	}
	// The shared legacy record stays untouched for an older binary that may read it.
	if _, _, ok := sub.LoadSourceCache(dir, ImportedSource); !ok {
		t.Fatal("legacy import record removed")
	}
}

func TestDueListsOnlyRemoteProfilesPastTheirInterval(t *testing.T) {
	now := time.Now()
	c := Default("")
	c.Profiles = []Profile{
		{ID: "a", Name: "a", URL: "https://a.example.org/sub", RefreshHours: 24, Updated: now.Add(-25 * time.Hour)},
		{ID: "b", Name: "b", URL: "https://b.example.org/sub", RefreshHours: 24, Updated: now.Add(-time.Hour)},
		{ID: "i", Name: "i", Imported: true, RefreshHours: 24, Updated: now.Add(-48 * time.Hour)},
		{ID: "n", Name: "n", URL: "https://n.example.org/sub", RefreshHours: 0, Updated: now.Add(-48 * time.Hour)},
		{ID: "z", Name: "z", URL: "https://z.example.org/sub", RefreshHours: 24},
	}
	var due []string
	for _, p := range c.Due(now) {
		due = append(due, p.ID)
	}
	if strings.Join(due, ",") != "a,z" {
		t.Fatalf("due profiles = %v, want a,z", due)
	}
	c.Touch("z", now)
	if due = nil; len(c.Due(now)) != 1 {
		t.Fatalf("a touched profile is still due: %v", c.Due(now))
	}
}

func TestProfileListRejectsDuplicatesAndDanglingCurrent(t *testing.T) {
	c := Single("https://example.org/sub")
	second := Profile{ID: "p2", Name: c.Active().Name, URL: "https://other.example.org/sub", RefreshHours: 24}
	c.Upsert(second)
	if err := c.Validate(); err == nil || !strings.Contains(err.Error(), "已有名为") {
		t.Fatalf("duplicate name accepted: %v", err)
	}
	second.Name = "other"
	c.Upsert(second)
	if err := c.Validate(); err != nil {
		t.Fatal(err)
	}
	c.Current = "missing"
	if err := c.Validate(); err == nil {
		t.Fatal("unknown current profile accepted")
	}
	c.Current = ""
	// Find accepts an id first, then a name in any case.
	if p, _, ok := c.Find("OTHER"); !ok || p.ID != "p2" {
		t.Fatalf("lookup by name failed: %+v %v", p, ok)
	}
	if p, _, ok := c.Find("p2"); !ok || p.ID != "p2" {
		t.Fatalf("lookup by id failed: %+v %v", p, ok)
	}
	if _, _, ok := c.Find("nope"); ok {
		t.Fatal("unknown profile found")
	}
	// A snapshot never shares the list with the configuration it came from.
	snapshot := c.Clone()
	snapshot.Remove("p2")
	if len(c.Profiles) != 2 {
		t.Fatal("clone shares the profile list")
	}
}

func TestNormalizeRejectsUnusableProfiles(t *testing.T) {
	base := Profile{ID: "p", Name: "p", URL: "https://p.example.org/sub", RefreshHours: 24}
	for name, change := range map[string]func(*Profile){
		"bad url":         func(p *Profile) { p.URL = "ftp://p.example.org/sub" },
		"missing url":     func(p *Profile) { p.URL = " " },
		"bad proxy":       func(p *Profile) { p.DownloadProxy = "127.0.0.1:7897" },
		"header break":    func(p *Profile) { p.UserAgent = "fly\r\nx: y" },
		"negative hours":  func(p *Profile) { p.RefreshHours = -1 },
		"excessive hours": func(p *Profile) { p.RefreshHours = 8761 },
		"long name":       func(p *Profile) { p.Name = strings.Repeat("长", 65) },
	} {
		p := base
		change(&p)
		if err := p.Normalize(); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	// Spaces around fields are trimmed and an imported profile ignores its address.
	p := base
	p.Name, p.URL, p.UserAgent = "  spaced  ", "  https://p.example.org/sub  ", "  clash.verge  "
	if err := p.Normalize(); err != nil {
		t.Fatal(err)
	}
	if p.Name != "spaced" || p.URL != "https://p.example.org/sub" || p.UserAgent != "clash.verge" {
		t.Fatalf("fields not trimmed: %+v", p)
	}
	p.Imported = true
	if err := p.Normalize(); err != nil || p.URL != "" || p.Source() != ImportedSource+"/p" {
		t.Fatalf("imported profile keeps an address: %+v %v", p, err)
	}
}
