package app

import (
	"context"
	"errors"
	"fmt"
	"path"
	"strings"
	"time"

	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/sub"
)

// ErrNoProfile names a subscription that was never saved.
var ErrNoProfile = errors.New("订阅不存在")

// commitTimeout bounds one profile change: download, validate, activate, persist.
const commitTimeout = 90 * time.Second

// retryGap is how long an inactive profile waits after a failed background refresh,
// so an unreachable source is not polled again every minute.
const retryGap = 5 * time.Minute

// ProfileState is one saved subscription as the console lists it.
type ProfileState struct {
	Profile config.Profile
	Current bool
	Info    *sub.Info // last accepted copy; nil before the first successful load
	Err     string    // last failed background refresh
}

// ChangeSubscription replaces the running subscription with rawURL or pasted
// content. The current profile keeps its name and options; a profile is created
// when none exists.
func (a *App) ChangeSubscription(ctx context.Context, rawURL, downloadProxy string, imported []byte) error {
	next := a.nextConfig()
	p := next.Active()
	explicit := true // an existing profile keeps the name it already has
	if p.ID == "" {
		p = config.Profile{ID: config.NewID(), RefreshHours: config.DefaultRefreshHours}
		explicit = false
	}
	p.Imported, p.URL, p.DownloadProxy = imported != nil, "", downloadProxy
	if !p.Imported {
		p.URL = rawURL
	}
	if err := p.Normalize(); err != nil {
		return err
	}
	if !explicit {
		p.Name = uniqueName(next, p.Name, p.ID)
	}
	next.Upsert(p)
	next.Current = p.ID
	return a.commit(ctx, next, p.ID, imported)
}

// AddProfile validates a new profile and makes it the active one. Nothing is
// saved when its content cannot be fetched or activated.
func (a *App) AddProfile(ctx context.Context, p config.Profile, imported []byte) (config.Profile, error) {
	explicit := strings.TrimSpace(p.Name) != ""
	p.ID, p.Imported = config.NewID(), imported != nil
	if err := p.Normalize(); err != nil {
		return p, err
	}
	next := a.nextConfig()
	if !explicit {
		// Two subscriptions from one provider would otherwise share a name.
		p.Name = uniqueName(next, p.Name, p.ID)
	}
	next.Upsert(p)
	next.Current = p.ID
	if err := a.commit(ctx, next, p.ID, imported); err != nil {
		return p, err
	}
	// The provider's title may have replaced the default name.
	saved, _, _ := a.ConfigSnapshot().Find(p.ID)
	return saved, nil
}

// ActivateProfile switches to a saved profile. The running one stays when the
// target cannot be loaded.
func (a *App) ActivateProfile(ctx context.Context, query string) error {
	next := a.nextConfig()
	p, _, ok := next.Find(query)
	if !ok {
		return ErrNoProfile
	}
	if next.Current == p.ID {
		return nil
	}
	next.Current = p.ID
	return a.commit(ctx, next, "", nil)
}

// UpdateProfile replaces the editable fields of a saved profile. A changed address
// or pasted content is downloaded and validated first, so the previous content
// stays when that fails. Editing a profile that is not running never reloads the core.
func (a *App) UpdateProfile(ctx context.Context, query string, edit config.Profile, imported []byte) (config.Profile, error) {
	next := a.nextConfig()
	p, _, ok := next.Find(query)
	if !ok {
		return p, ErrNoProfile
	}
	address := strings.TrimSpace(edit.URL)
	fresh := ""
	switch {
	case imported != nil:
		p.Imported, p.URL = true, ""
		fresh = p.ID
	case !p.Imported && p.URL != address:
		p.URL = address
		fresh = p.ID
	}
	p.Name, p.DownloadProxy, p.UserAgent = edit.Name, edit.DownloadProxy, edit.UserAgent
	p.InsecureTLS, p.RefreshHours = edit.InsecureTLS, edit.RefreshHours
	if err := p.Normalize(); err != nil {
		return p, err
	}
	next.Upsert(p)
	return p, a.commit(ctx, next, fresh, imported)
}

// RemoveProfile deletes a saved profile and its cached copy. Removing the running
// profile switches to another one, or stops the proxy when it was the last.
func (a *App) RemoveProfile(ctx context.Context, query string) error {
	next := a.nextConfig()
	p, _, ok := next.Find(query)
	if !ok {
		return ErrNoProfile
	}
	next.Remove(p.ID)
	if next.Current == p.ID {
		next.Current = ""
		if len(next.Profiles) > 0 {
			next.Current = next.Profiles[0].ID
		}
	}
	if err := a.commit(ctx, next, "", nil); err != nil {
		return err
	}
	a.mu.Lock()
	delete(a.profileInfo, p.ID)
	delete(a.profileErr, p.ID)
	delete(a.lastAttempt, p.ID)
	a.mu.Unlock()
	if !usesSource(next, p.Source(), "") {
		_ = sub.RemoveSourceCache(a.Dir, p.Source())
	}
	return nil
}

// RefreshProfile downloads one profile again. The running one is reloaded with the
// usual rollback; any other only gets its cached copy replaced.
func (a *App) RefreshProfile(query string) error {
	if query == "" {
		return a.Refresh()
	}
	a.refreshMu.Lock()
	cfg := a.ConfigSnapshot()
	p, _, ok := cfg.Find(query)
	if !ok {
		a.refreshMu.Unlock()
		return ErrNoProfile
	}
	if p.ID == cfg.Current {
		a.refreshMu.Unlock()
		return a.Refresh()
	}
	defer a.refreshMu.Unlock()
	if p.Imported {
		return fmt.Errorf("本地导入的订阅没有可更新的来源")
	}
	a.mu.Lock()
	if a.lastAttempt == nil {
		a.lastAttempt = map[string]time.Time{}
	}
	a.lastAttempt[p.ID] = time.Now()
	a.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), commitTimeout)
	defer cancel()
	if err := a.store(ctx, &cfg, p); err != nil {
		err = fmt.Errorf("%s", sub.Redact(err.Error()))
		a.setProfileErr(p.ID, err.Error())
		return err
	}
	a.setProfileErr(p.ID, "")
	a.setConfig(&cfg)
	return nil
}

// AutoRefresh refreshes each remote profile once its interval has elapsed and
// returns when ctx ends.
func (a *App) AutoRefresh(ctx context.Context, report func(error)) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			for _, err := range a.refreshDue(now) {
				if report != nil {
					report(err)
				}
			}
		}
	}
}

// refreshDue refreshes the profiles whose interval has elapsed at now.
func (a *App) refreshDue(now time.Time) []error {
	cfg := a.ConfigSnapshot()
	a.mu.Lock()
	var due []config.Profile
	for _, p := range cfg.Due(now) {
		if p.ID != cfg.Current && now.Sub(a.lastAttempt[p.ID]) < retryGap {
			continue
		}
		due = append(due, p)
	}
	a.mu.Unlock()
	var errs []error
	for _, p := range due {
		if err := a.RefreshProfile(p.ID); err != nil {
			errs = append(errs, fmt.Errorf("定时刷新订阅「%s」失败: %w", p.Name, err))
		}
	}
	return errs
}

// commit makes next the live configuration. freshID names the profile whose content
// must be fetched anew; imported is pasted content for it. Content is downloaded and
// validated first, the active profile is started, and fly.yaml is written last, so a
// failure leaves the previous runtime and file as they were.
func (a *App) commit(ctx context.Context, next *config.Config, freshID string, imported []byte) error {
	a.refreshMu.Lock()
	defer a.refreshMu.Unlock()
	if ctx == nil {
		ctx = context.Background()
	}
	ctx, cancel := context.WithTimeout(ctx, commitTimeout)
	defer cancel()
	old := a.ConfigSnapshot()
	if err := next.Validate(); err != nil {
		return err
	}
	target := next.Active()
	if target.ID == "" {
		// Nothing is active any more. The file goes first so a failure keeps the proxy running.
		if err := config.Save(a.Dir, next); err != nil {
			return err
		}
		_ = a.rollbackCore()
		a.mu.Lock()
		a.Cfg, a.Info, a.cfgBytes, a.cacheBody = next, nil, nil, nil
		a.Nodes, a.Skipped, a.LastErr, a.DownloadRoute = 0, 0, "", ""
		a.resourcesPrepared = false
		a.generation++
		a.mu.Unlock()
		return nil
	}
	if freshID != "" && freshID != target.ID {
		return a.storeInactive(ctx, &old, next, freshID)
	}
	if freshID == "" && imported == nil && target.ID == old.Current {
		// Only metadata changed; the runtime stays exactly as it is.
		if err := config.Save(a.Dir, next); err != nil {
			return err
		}
		a.setConfig(next)
		return nil
	}
	body, info, route, warning, err := content(ctx, a.Dir, target, imported, freshID == "" && imported == nil)
	if err != nil {
		return err
	}
	// A new profile that was left unnamed takes the provider's title; an address
	// is only the fallback. A title another profile already uses is not taken.
	if _, _, existed := old.Find(target.ID); !existed && info != nil && !target.Imported && carriesDefaultName(target) {
		if title := profileName(info.Title); title != "" && !usesName(next, title, target.ID) {
			target.Name = title
			next.Upsert(target)
		}
	}
	candidate := &App{Dir: a.Dir, Cfg: next}
	if err = candidate.prepare(body, info); err != nil {
		return err
	}
	candidate.DownloadRoute = route
	candidate.resourceRefresh = true
	if err = candidate.prepareRuleResources(ctx); err != nil {
		return err
	}
	if ctx.Err() != nil {
		return fmt.Errorf("操作已取消，原配置已保留")
	}
	// Activate first. A parse or port failure never writes the new profile to disk.
	if err = candidate.StartCore(); err != nil {
		_ = a.rollbackCore()
		return err
	}
	rollback := func(problem string) error {
		if err := a.rollbackCore(); err != nil {
			return fmt.Errorf("%s；旧内核配置恢复失败，请重新启动并检查端口", problem)
		}
		return fmt.Errorf("%s", problem)
	}
	if warning != "" {
		candidate.LastErr = "下载失败，已使用此订阅上次的缓存：" + warning
	}
	// Bind a legacy cache to the previously accepted source before creating a different record.
	if !sub.HasSourceCaches(a.Dir) {
		if previous, _, ok := old.Find(old.Current); ok && !previous.Imported && previous.URL != "" {
			if legacy, meta, ok := sub.LoadCache(a.Dir); ok {
				if err = sub.SaveSourceCache(a.Dir, previous.URL, legacy, meta); err != nil {
					return rollback("旧订阅缓存迁移失败，请检查磁盘空间/权限")
				}
			}
		}
	}
	previousBody, previousInfo, previousOK := sub.LoadSourceCache(a.Dir, target.Source())
	if err = sub.SaveSourceCache(a.Dir, target.Source(), body, info); err != nil {
		return rollback("新订阅缓存保存失败，原配置已保留，请检查磁盘空间/权限")
	}
	next.Touch(target.ID, time.Now())
	// Each source has its own atomically written cache. Persisting the list last keeps
	// either configuration recoverable even if the process stops here.
	if err = config.Save(a.Dir, next); err != nil {
		var restoreErr error
		if previousOK {
			restoreErr = sub.SaveSourceCache(a.Dir, target.Source(), previousBody, previousInfo)
		} else {
			restoreErr = sub.RemoveSourceCache(a.Dir, target.Source())
		}
		if restoreErr != nil {
			return rollback("配置写入失败；缓存回滚也失败，请检查磁盘空间/权限后重新启动")
		}
		return rollback("配置保存失败，原配置已保留，请检查数据目录权限/磁盘空间")
	}
	a.adopt(candidate)
	a.setProfileErr(target.ID, "")
	a.dropStaleSource(&old, next, target.ID)
	return nil
}

// storeInactive fetches the content of a profile that is not running, keeps it as
// that profile's cached copy and saves the list. The core is never touched.
func (a *App) storeInactive(ctx context.Context, old, next *config.Config, id string) error {
	p, _, _ := next.Find(id)
	if err := a.store(ctx, next, p); err != nil {
		return err
	}
	if err := config.Save(a.Dir, next); err != nil {
		return fmt.Errorf("配置保存失败，请检查数据目录权限/磁盘空间")
	}
	a.setProfileErr(id, "")
	a.setConfig(next)
	a.dropStaleSource(old, next, id)
	return nil
}

// store validates fresh content for a profile that is not running and replaces its
// cached copy. A failure leaves the profile exactly as it was.
func (a *App) store(ctx context.Context, next *config.Config, p config.Profile) error {
	body, info, _, _, err := content(ctx, a.Dir, p, nil, false)
	if err != nil {
		return err
	}
	candidate := &App{Dir: a.Dir, Cfg: next}
	if err = candidate.prepare(body, info); err != nil {
		return err
	}
	if err = sub.SaveSourceCache(a.Dir, p.Source(), body, info); err != nil {
		return fmt.Errorf("订阅缓存保存失败，请检查磁盘空间/权限")
	}
	next.Touch(p.ID, time.Now())
	a.remember(p.ID, info)
	return nil
}

// content returns the accepted content of p: pasted content, the copy of a local
// import, or a download — falling back to the last accepted copy of exactly this
// source only when allowCache is set. warning describes such a fallback.
func content(ctx context.Context, dir string, p config.Profile, imported []byte, allowCache bool) (body []byte, info *sub.Info, route, warning string, err error) {
	switch {
	case imported != nil:
		if len(imported) == 0 || len(imported) > sub.MaxBody {
			return nil, nil, "", "", fmt.Errorf("文件为空或超过 8 MiB")
		}
		return imported, &sub.Info{FetchedAt: time.Now()}, "本地文件", "", nil
	case p.Imported:
		cached, cachedInfo, ok := sub.LoadSourceCache(dir, p.Source())
		if !ok {
			return nil, nil, "", "", fmt.Errorf("本地导入的内容已丢失，请重新导入文件")
		}
		return cached, cachedInfo, "本地文件", "", nil
	}
	opt := optionsFor(p)
	body, info, route, err = sub.FetchWithOptions(ctx, p.URL, opt)
	if err == nil {
		body, err = sub.ExpandProviders(ctx, body, opt)
	}
	if err == nil {
		return body, info, route, "", nil
	}
	err = fmt.Errorf("%s", sub.Redact(err.Error()))
	if !allowCache {
		return nil, nil, "", "", err
	}
	cached, cachedInfo, ok := sub.LoadSourceCache(dir, p.Source())
	if !ok {
		return nil, nil, "", "", fmt.Errorf("%s（此订阅无可用缓存）", err)
	}
	return cached, cachedInfo, "缓存", err.Error(), nil
}

// optionsFor builds the download options of one profile. The fallback dials through
// the node that is selected right now, whichever profile it came from.
func optionsFor(p config.Profile) sub.FetchOptions {
	opt := sub.FetchOptions{ProxyURL: p.DownloadProxy, UserAgent: p.UserAgent, InsecureTLS: p.InsecureTLS}
	if selected, err := core.SelectedProxy(); err == nil {
		opt.FallbackDial = core.ProxyDial(selected)
	}
	return opt
}

// profileName turns a provider's file name or title into a display name.
func profileName(title string) string {
	name := strings.TrimSpace(title)
	switch strings.ToLower(path.Ext(name)) {
	case ".yaml", ".yml":
		name = strings.TrimSpace(strings.TrimSuffix(name, path.Ext(name)))
	}
	if name == "" || len([]rune(name)) > 64 {
		return ""
	}
	return name
}

// carriesDefaultName reports whether a new remote profile still has the name fly
// made for it instead of one the user typed.
func carriesDefaultName(p config.Profile) bool {
	host := p.Host()
	return p.Name == host || strings.HasPrefix(p.Name, host+" ")
}

// uniqueName makes an automatic name distinct from every other profile.
func uniqueName(c *config.Config, name, exceptID string) string {
	base := []rune(name)
	if len(base) > 60 {
		base = base[:60]
	}
	for n := 2; usesName(c, name, exceptID); n++ {
		name = fmt.Sprintf("%s %d", string(base), n)
	}
	return name
}

func usesName(c *config.Config, name, exceptID string) bool {
	for _, p := range c.Profiles {
		if p.ID != exceptID && strings.EqualFold(p.Name, name) {
			return true
		}
	}
	return false
}

func usesSource(c *config.Config, source, exceptID string) bool {
	for _, p := range c.Profiles {
		if p.ID != exceptID && p.Source() == source {
			return true
		}
	}
	return false
}

// dropStaleSource removes the cached copy of an address the profile no longer uses.
func (a *App) dropStaleSource(old, next *config.Config, id string) {
	previous, _, ok := old.Find(id)
	current, _, exists := next.Find(id)
	if !ok || !exists || previous.SameSource(current) || usesSource(next, previous.Source(), id) {
		return
	}
	_ = sub.RemoveSourceCache(a.Dir, previous.Source())
}

func (a *App) setConfig(cfg *config.Config) {
	a.mu.Lock()
	a.Cfg = cfg
	a.mu.Unlock()
}

// rememberLocked keeps the last accepted record of a profile for listings. The
// caller holds a.mu.
func (a *App) rememberLocked(id string, info *sub.Info) {
	if id == "" || info == nil {
		return
	}
	if a.profileInfo == nil {
		a.profileInfo = map[string]*sub.Info{}
	}
	a.profileInfo[id] = info
}

func (a *App) remember(id string, info *sub.Info) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.rememberLocked(id, info)
}

// ProfileStates lists every saved subscription with the facts the console shows.
func (a *App) ProfileStates() []ProfileState {
	cfg := a.ConfigSnapshot()
	live, _, _, _ := a.Snapshot()
	a.mu.Lock()
	known := map[string]*sub.Info{}
	var missing []config.Profile
	for _, p := range cfg.Profiles {
		if cached, ok := a.profileInfo[p.ID]; ok {
			known[p.ID] = cached
		} else {
			missing = append(missing, p)
		}
	}
	failed := map[string]string{}
	for id, err := range a.profileErr {
		failed[id] = err
	}
	a.mu.Unlock()
	// The first listing reads each profile's own record once; later ones reuse it.
	for _, p := range missing {
		if _, info, ok := sub.LoadSourceCache(a.Dir, p.Source()); ok {
			known[p.ID] = info
			a.remember(p.ID, info)
		}
	}
	out := []ProfileState{}
	for _, p := range cfg.Profiles {
		st := ProfileState{Profile: p, Current: p.ID == cfg.Current, Info: known[p.ID], Err: failed[p.ID]}
		if st.Current && live != nil {
			// The running copy is newer than the record until the next save.
			st.Info = live
		}
		out = append(out, st)
	}
	return out
}
