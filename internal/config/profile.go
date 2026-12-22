package config

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"net/url"
	"strings"
	"time"

	"fly/internal/sub"
	"golang.org/x/net/http/httpguts"
)

// DefaultRefreshHours is the auto-refresh interval of a profile that did not ask for one.
const DefaultRefreshHours = 24

// ImportedSource prefixes the cache key of a locally imported profile. The profile
// ID keeps two imports apart; older installs kept a single shared "local-import" record.
const ImportedSource = "local-import"

// Profile is one saved subscription. Exactly one profile is active at a time.
type Profile struct {
	ID            string    `yaml:"id" json:"id"`
	Name          string    `yaml:"name" json:"name"`
	URL           string    `yaml:"url,omitempty" json:"url,omitempty"`
	Imported      bool      `yaml:"imported,omitempty" json:"imported"`
	DownloadProxy string    `yaml:"download-proxy,omitempty" json:"download_proxy"`
	UserAgent     string    `yaml:"user-agent,omitempty" json:"user_agent"`
	InsecureTLS   bool      `yaml:"insecure-tls,omitempty" json:"insecure_tls"`
	RefreshHours  int       `yaml:"refresh-hours" json:"refresh_hours"` // 0 = never refresh automatically
	Updated       time.Time `yaml:"updated,omitempty" json:"updated"`
}

// NewID returns the short stable identifier of a profile.
func NewID() string {
	b := make([]byte, 5)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

// Source is the cache key of the profile's content.
func (p Profile) Source() string {
	if p.Imported {
		return ImportedSource + "/" + p.ID
	}
	return p.URL
}

// Host names the source for display without exposing credentials.
func (p Profile) Host() string {
	if p.Imported {
		return "本地文件"
	}
	if u, err := url.Parse(p.URL); err == nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return "未设置"
}

// Normalize trims and validates a profile, filling in a default name when needed.
func (p *Profile) Normalize() error {
	p.ID = strings.TrimSpace(p.ID)
	p.Name = strings.TrimSpace(p.Name)
	p.URL = strings.TrimSpace(p.URL)
	p.DownloadProxy = strings.TrimSpace(p.DownloadProxy)
	p.UserAgent = strings.TrimSpace(p.UserAgent)
	if p.Imported {
		p.URL = ""
	} else if err := sub.ValidateURL(p.URL); err != nil {
		return err
	}
	if err := sub.ValidateProxy(p.DownloadProxy); err != nil {
		return err
	}
	if p.UserAgent != "" && (len(p.UserAgent) > 256 || !httpguts.ValidHeaderFieldValue(p.UserAgent)) {
		return fmt.Errorf("User-Agent 无效或过长")
	}
	if p.RefreshHours < 0 || p.RefreshHours > 8760 {
		return fmt.Errorf("订阅更新间隔须在 0–8760 小时之间（0 表示不自动更新）")
	}
	if p.Name == "" {
		if p.Imported {
			p.Name = "本地导入"
		} else {
			p.Name = p.Host()
		}
	}
	if len([]rune(p.Name)) > 64 {
		return fmt.Errorf("订阅名称最多 64 个字符")
	}
	return nil
}

// SameSource reports whether both profiles read the same content.
func (p Profile) SameSource(other Profile) bool {
	return p.Imported == other.Imported && p.URL == other.URL
}

// Clone copies the profile list so a caller can edit its own view of the configuration.
func (c Config) Clone() Config {
	out := c
	out.Profiles = append([]Profile(nil), c.Profiles...)
	return out
}

// Touch records the last successful refresh of a profile.
func (c *Config) Touch(id string, at time.Time) {
	for i := range c.Profiles {
		if c.Profiles[i].ID == id {
			c.Profiles[i].Updated = at
			return
		}
	}
}

// Active returns the active profile, or a zero Profile when none is configured.
func (c Config) Active() Profile {
	for _, p := range c.Profiles {
		if p.ID == c.Current {
			return p
		}
	}
	return Profile{}
}

// Find locates a profile by ID first, then by exact name (case-insensitive).
func (c Config) Find(query string) (Profile, int, bool) {
	query = strings.TrimSpace(query)
	for i, p := range c.Profiles {
		if p.ID == query {
			return p, i, true
		}
	}
	for i, p := range c.Profiles {
		if strings.EqualFold(p.Name, query) {
			return p, i, true
		}
	}
	return Profile{}, 0, false
}

// Upsert replaces the profile with the same ID or appends it.
func (c *Config) Upsert(p Profile) {
	for i := range c.Profiles {
		if c.Profiles[i].ID == p.ID {
			c.Profiles[i] = p
			return
		}
	}
	c.Profiles = append(c.Profiles, p)
}

// Remove deletes a profile and returns its position. Current is left to the caller.
func (c *Config) Remove(id string) bool {
	for i, p := range c.Profiles {
		if p.ID == id {
			c.Profiles = append(c.Profiles[:i], c.Profiles[i+1:]...)
			return true
		}
	}
	return false
}

func (c *Config) validateProfiles() error {
	ids, names := map[string]bool{}, map[string]bool{}
	for i, p := range c.Profiles {
		if p.ID == "" {
			return fmt.Errorf("第 %d 个订阅缺少 id", i+1)
		}
		if err := p.Normalize(); err != nil {
			return fmt.Errorf("订阅 %s：%w", p.Name, err)
		}
		c.Profiles[i] = p
		if ids[p.ID] {
			return fmt.Errorf("订阅 id 重复：%s", p.ID)
		}
		if names[strings.ToLower(p.Name)] {
			return fmt.Errorf("已有名为「%s」的订阅，请换一个名称", p.Name)
		}
		ids[p.ID], names[strings.ToLower(p.Name)] = true, true
	}
	if c.Current != "" && !ids[c.Current] {
		return fmt.Errorf("当前订阅 %s 不存在", c.Current)
	}
	return nil
}

// Single returns a configuration with one active remote (url) or imported profile.
// It is the shape tests and the CLI use to talk about "the" subscription.
func Single(url string) *Config {
	c := Default("")
	c.AddSingle(url, false)
	return c
}

// AddSingle appends a profile for url (or a local import when url is empty) and activates it.
func (c *Config) AddSingle(url string, imported bool) Profile {
	p := Profile{ID: NewID(), URL: url, Imported: imported, RefreshHours: DefaultRefreshHours}
	_ = p.Normalize()
	c.Upsert(p)
	c.Current = p.ID
	return p
}
