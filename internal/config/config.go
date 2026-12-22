package config

import (
	"bytes"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"fly/internal/storage"
	"fly/internal/sub"
	"gopkg.in/yaml.v3"
)

// Config is fly.yaml. Profiles is the list of saved subscriptions and Current
// names the active one; the legacy single-subscription fields only exist on
// disk in files written by older versions and migrate on load.
type Config struct {
	MixedPort int       `yaml:"mixed-port"`
	AdminAddr string    `yaml:"admin-addr"`
	Current   string    `yaml:"current,omitempty"`
	Profiles  []Profile `yaml:"profiles"`
}

// legacy mirrors the fields earlier versions wrote. They are read once and
// folded into a profile; fly never writes them again.
type legacy struct {
	SubscriptionURL string `yaml:"subscription-url"`
	DownloadProxy   string `yaml:"download-proxy"`
	Imported        bool   `yaml:"imported"`
	RefreshHours    int    `yaml:"refresh-hours"`
}

func Default(dataDir string) *Config {
	return &Config{
		MixedPort: 7888,
		AdminAddr: "127.0.0.1:7889",
	}
}

// Load reads dataDir/fly.yaml; a missing file gets the defaults, an old
// single-subscription file is migrated to one profile.
func Load(dataDir string) (*Config, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	path := filepath.Join(dataDir, "fly.yaml")
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		c := Default(dataDir)
		if err := Save(dataDir, c); err != nil {
			return nil, err
		}
		return c, nil
	}
	if err != nil {
		return nil, err
	}
	var file struct {
		legacy `yaml:",inline"`
		Config `yaml:",inline"`
	}
	if err := yaml.Unmarshal(b, &file); err != nil {
		return nil, err
	}
	c := Default(dataDir)
	*c = file.Config
	// Fields an older or hand-written file leaves out keep their defaults.
	if c.MixedPort == 0 {
		c.MixedPort = Default(dataDir).MixedPort
	}
	if c.AdminAddr == "" {
		c.AdminAddr = Default(dataDir).AdminAddr
	}
	migrated := false
	if len(c.Profiles) == 0 && (file.SubscriptionURL != "" || file.Imported) {
		p := Profile{
			ID:            NewID(),
			URL:           file.SubscriptionURL,
			Imported:      file.Imported,
			DownloadProxy: file.DownloadProxy,
			RefreshHours:  file.RefreshHours,
		}
		if p.RefreshHours == 0 && !p.Imported {
			// Older files relied on the global default when the field was absent.
			p.RefreshHours = DefaultRefreshHours
		}
		if err := p.Normalize(); err != nil {
			return nil, fmt.Errorf("旧配置迁移失败: %w", err)
		}
		if p.Imported {
			// The shared legacy record becomes this profile's own.
			_ = sub.CopySourceCache(dataDir, ImportedSource, p.Source())
		}
		c.Upsert(p)
		c.Current = p.ID
		migrated = true
	}
	if err := c.Validate(); err != nil {
		return nil, err
	}
	if migrated {
		// Best effort: the next change saves it anyway.
		_ = Save(dataDir, c)
	}
	return c, nil
}

func Save(dataDir string, c *Config) error {
	if err := c.Validate(); err != nil {
		return err
	}
	var out bytes.Buffer
	encoder := yaml.NewEncoder(&out)
	encoder.SetIndent(2)
	// An empty list is written as [] so the file keeps its shape after the last removal.
	profiles := c.Profiles
	if profiles == nil {
		profiles = []Profile{}
	}
	if err := encoder.Encode(struct {
		MixedPort int       `yaml:"mixed-port"`
		AdminAddr string    `yaml:"admin-addr"`
		Current   string    `yaml:"current,omitempty"`
		Profiles  []Profile `yaml:"profiles"`
	}{c.MixedPort, c.AdminAddr, c.Current, profiles}); err != nil {
		return err
	}
	_ = encoder.Close()
	return storage.WriteFile(filepath.Join(dataDir, "fly.yaml"), out.Bytes())
}

func (c *Config) Validate() error {
	if c.MixedPort < 1 || c.MixedPort > 65535 {
		return fmt.Errorf("代理端口须在 1–65535 之间")
	}
	host, port, err := net.SplitHostPort(c.AdminAddr)
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsLoopback() {
		return fmt.Errorf("管理地址须使用本机回环 IP 和端口，例如 127.0.0.1:7889")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || n == c.MixedPort {
		return fmt.Errorf("管理端口无效或与代理端口重复")
	}
	return c.validateProfiles()
}

// Due lists the remote profiles whose refresh interval has elapsed at now.
func (c *Config) Due(now time.Time) []Profile {
	var due []Profile
	for _, p := range c.Profiles {
		if p.Imported || p.URL == "" || p.RefreshHours <= 0 {
			continue
		}
		if p.Updated.IsZero() || now.Sub(p.Updated) >= time.Duration(p.RefreshHours)*time.Hour {
			due = append(due, p)
		}
	}
	return due
}
