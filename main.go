package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"fly/internal/app"
	"fly/internal/config"
	"fly/internal/core"
	"fly/internal/daemon"
	"fly/internal/doctor"
	"fly/internal/server"
	"fly/internal/sub"
	"fly/internal/upgrade"
	mihomolog "github.com/metacubex/mihomo/log"
)

const version = "0.1.0"

var localClient = &http.Client{
	Timeout:   8 * time.Second,
	Transport: &http.Transport{Proxy: nil},
}

func main() {
	cmd := "start"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	switch cmd {
	case "", "start":
		cmdStart()
	case "run":
		serve(false)
	case daemon.ChildArg:
		serve(true)
	case "stop":
		cmdStop()
	case "restart":
		cmdRestart()
	case "status":
		cmdStatus()
	case "ui":
		cmdUI()
	case "update":
		cmdUpdate()
	case "sub":
		cmdSub()
	case "connections":
		cmdConnections()
	case "doctor":
		cmdDoctor()
	case "init":
		cmdInit()
	case "upgrade":
		cmdUpgrade()
	case "version", "-v", "--version":
		cmdVersion()
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n\n", cmd)
		usage()
		os.Exit(2)
	}
}

func usage() {
	fmt.Print(`fly — 配合 Proxy Switcher 使用的本地代理服务器

浏览器流量路径: Proxy Switcher → 127.0.0.1:7888 → fly → 订阅节点
管理网页: http://127.0.0.1:7889（默认）

用法:
  fly            后台启动（守护进程）
  fly run        前台运行（调试）
  fly stop       停止
  fly restart    重启
  fly status     运行状态与当前节点
  fly ui         打开控制台页面
  fly update     立即刷新订阅并热重载（--all 刷新全部订阅）
  fly sub        管理多份订阅：list | add <url> | import <file> | use <名称> | update [名称] | rm <名称>
  fly connections  哪些程序正在使用 fly（只查看，不拦截）
  fly doctor       检查系统代理、启动环境、DNS 劫持和端口，只报告不修改
  fly upgrade    把 fly 升级到仓库最新版（--check 只检查；需要源码目录和 Go）
  fly init       查看/修改配置（--url <订阅地址> --port <代理端口> --admin <本机管理地址>）
`)
}

func cmdVersion() {
	stamp := upgrade.Built()
	fmt.Printf("fly %s（%s）\n", version, stamp.String())
}

// cmdUpgrade completes an update with one command: fetch, fast-forward, build, install, restart.
func cmdUpgrade() {
	fs := flag.NewFlagSet("upgrade", flag.ExitOnError)
	checkOnly := fs.Bool("check", false, "只检查是否有新版本，不改动任何文件")
	dir := fs.String("dir", "", "源码目录（默认使用构建本程序时的目录）")
	_ = fs.Parse(os.Args[2:])
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Minute)
	defer cancel()
	options := upgrade.Options{Dir: *dir, Log: func(format string, args ...any) { fmt.Printf(format+"\n", args...) }}
	status, err := options.Check(ctx)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("源码目录 %s（%s ← %s）\n", status.Dir, status.Branch, status.Upstream)
	switch {
	case status.Behind > 0:
		fmt.Printf("落后上游 %d 个提交", status.Behind)
		if status.Ahead > 0 {
			fmt.Printf("，本地另有 %d 个未推送的提交", status.Ahead)
		}
		fmt.Println()
	case status.Current():
		fmt.Printf("已是最新：%s，已安装的程序就是这一版\n", upgrade.Short(status.Head))
		return
	default:
		fmt.Printf("代码已是最新（%s），但已安装的程序不是这一版\n", upgrade.Short(status.Head))
	}
	if status.Dirty {
		fmt.Println("注意：源码目录有未提交的改动")
	}
	if *checkOnly {
		return
	}
	installed, err := options.Run(ctx, status)
	if err != nil {
		fatal(err)
	}
	fmt.Printf("已安装 %s（%s）\n", installed, upgrade.Short(status.Head))
	if _, err := os.Stat(installed + ".bak"); err == nil {
		fmt.Printf("旧版本保留为 %s.bak\n", filepath.Base(installed))
	}
	a := mustApp()
	if daemon.Running(a.Dir) == 0 {
		fmt.Println("fly 当前未运行，下次 fly start 即使用新版本")
		return
	}
	fmt.Println("重启 fly 让新版本生效…")
	cmdRestart()
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, "错误:", err)
	os.Exit(1)
}

func mustApp() *app.App {
	a, err := app.New()
	if err != nil {
		fatal(err)
	}
	return a
}

func cmdStart() {
	a := mustApp()
	if pid := daemon.Running(a.Dir); pid != 0 {
		fmt.Printf("fly 已在运行（pid %d），控制台 http://%s\n", pid, a.Cfg.AdminAddr)
		return
	}
	if err := daemon.Detach(a.Dir, a.Cfg.AdminAddr); err != nil {
		fatal(err)
	}
	fmt.Printf("fly 已在后台启动\n控制台: http://%s   日志: %s\n", a.Cfg.AdminAddr, filepath.Join(a.Dir, "fly.log"))
	printDoctorWarnings(a)
}

// printDoctorWarnings repeats what the daemon's environment checks warn about. It
// waits a little for the subscription, because the node check needs the nodes,
// then reports whatever is known: a slow source is not waited for.
func printDoctorWarnings(a *app.App) {
	base := "http://" + a.Cfg.AdminAddr
	client := &http.Client{Transport: localClient.Transport, Timeout: 20 * time.Second}
	for i := 0; i < 20; i++ {
		var info struct {
			Starting bool `json:"starting"`
		}
		if getJSON(base+"/api/info", &info) == nil && !info.Starting {
			break
		}
		time.Sleep(500 * time.Millisecond)
	}
	resp, err := client.Get(base + "/api/doctor")
	if err != nil {
		return
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	resp.Body.Close()
	var view struct {
		Findings []doctor.Finding `json:"findings"`
	}
	if resp.StatusCode == 200 && json.Unmarshal(body, &view) == nil {
		printFindings(os.Stdout, view.Findings, true)
	}
}

// serve 是前台/守护共用的服务主体。控制台先就绪（starting 状态），订阅加载完再放代理。
func serve(daemonized bool) {
	a := mustApp()
	if daemonized {
		if err := daemon.WritePID(a.Dir); err != nil {
			fatal(err)
		}
		defer daemon.RemovePID(a.Dir)
	}
	if err := core.Init(a.Dir); err != nil {
		fatal(err)
	}
	a.SetStarting(a.HasSubscription())
	srv := server.New(a, version)
	if err := srv.Start(); err != nil {
		fatal(fmt.Errorf("管理端口启动失败: %w", err))
	}
	if err := a.Initialize(); err != nil {
		fmt.Fprintln(os.Stderr, "订阅未就绪，可在管理网页修改地址:", err)
	}
	go a.AutoRefresh(context.Background(), func(err error) { fmt.Println(err) })
	// See who uses the proxy; nothing is ever stopped because of it.
	go core.WatchConnections(context.Background())
	if !daemonized {
		info, nodes, skipped, lastErr := a.Snapshot()
		fmt.Printf("订阅解析: %d 个节点（跳过 %d）\n", nodes, skipped)
		if lastErr != "" {
			fmt.Printf("[警告] 订阅未就绪或正在使用缓存: %s\n", lastErr)
		}
		fmt.Printf("代理 http://127.0.0.1:%d · 控制台 http://%s （Ctrl+C 退出）\n", a.Cfg.MixedPort, a.Cfg.AdminAddr)
		if info != nil {
			if t := info.ExpireTime(); !t.IsZero() {
				fmt.Printf("订阅到期: %s\n", t.Format("2006-01-02"))
			}
		}
	}
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	<-sigs
}

func cmdStop() {
	a := mustApp()
	if err := daemon.Stop(a.Dir); err != nil {
		fatal(err)
	}
	fmt.Println("fly 已停止")
}

func cmdRestart() {
	a := mustApp()
	if daemon.Running(a.Dir) != 0 {
		if err := daemon.Stop(a.Dir); err != nil {
			fatal(err)
		}
	}
	cmdStart()
}

func cmdUI() {
	a := mustApp()
	address := "http://" + a.Cfg.AdminAddr
	fmt.Println("管理网页:", address)
	opener := "open"
	if runtime.GOOS != "darwin" {
		opener = "xdg-open"
	}
	if err := exec.Command(opener, address).Start(); err != nil {
		fmt.Println("无法自动打开，请把上方地址复制到浏览器。")
	}
}

func getJSON(url string, out any) error {
	resp, err := localClient.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, out)
}

func cmdUpdate() {
	fs := flag.NewFlagSet("update", flag.ExitOnError)
	all := fs.Bool("all", false, "刷新全部订阅")
	_ = fs.Parse(os.Args[2:])
	a := mustApp()
	if daemon.Running(a.Dir) == 0 {
		fatal(fmt.Errorf("fly 未运行；请先 fly start"))
	}
	rows, err := profiles(a)
	if err != nil {
		fatal(err)
	}
	var targets []*profileRow
	switch {
	case *all:
		// Inactive profiles update synchronously, so the running one goes last.
		// A local import has nothing to update; it is left out, not failed.
		for i := range rows {
			if !rows[i].Current && !rows[i].Imported {
				targets = append(targets, &rows[i])
			}
		}
		for i := range rows {
			if rows[i].Current && !rows[i].Imported {
				targets = append(targets, &rows[i])
			}
		}
	case fs.NArg() > 0:
		row, ok := findProfile(rows, fs.Arg(0))
		if !ok {
			fatal(fmt.Errorf("没有名为「%s」的订阅", fs.Arg(0)))
		}
		targets = append(targets, row)
	default:
		for i := range rows {
			if rows[i].Current {
				targets = append(targets, &rows[i])
			}
		}
	}
	if len(targets) == 0 {
		if *all && len(rows) > 0 {
			fmt.Println("没有可更新的在线订阅；本地导入的订阅请用 fly sub import 重新导入")
			return
		}
		fatal(fmt.Errorf("尚无订阅；用 fly sub add <url> 添加"))
	}
	failed := false
	for _, row := range targets {
		if err := refresh(a, row); err != nil {
			fmt.Fprintln(os.Stderr, "错误:", err)
			failed = true
		}
	}
	if skipped := len(rows) - len(targets); *all && skipped > 0 {
		fmt.Printf("已跳过 %d 份本地导入的订阅，它们没有可更新的来源\n", skipped)
	}
	if failed {
		os.Exit(1)
	}
}

// refresh asks the running daemon to update one subscription (nil = the running
// one) and reports the outcome once the daemon is idle again.
func refresh(a *app.App, row *profileRow) error {
	path := "/api/update"
	if row != nil {
		path = "/api/profiles/" + url.PathEscape(row.ID) + "/update"
	}
	if _, err := request(a, http.MethodPost, path, nil, 130*time.Second); err != nil {
		return fmt.Errorf("更新失败: %w", err)
	}
	fmt.Print("正在刷新订阅")
	var info struct {
		LastErr   string `json:"last_err"`
		UpdateErr string `json:"update_err"`
		Updating  bool   `json:"updating"`
		Nodes     int    `json:"nodes"`
		Current   string `json:"current"`
	}
	for i := 0; i < 60; i++ {
		time.Sleep(2 * time.Second)
		fmt.Print(".")
		if err := getJSON("http://"+a.Cfg.AdminAddr+"/api/info", &info); err != nil || info.Updating {
			continue
		}
		fmt.Println()
		if info.UpdateErr != "" {
			return fmt.Errorf("更新失败: %s", info.UpdateErr)
		}
		if row != nil && !row.Current {
			fmt.Printf("订阅「%s」已更新\n", row.Name)
			return nil
		}
		if info.LastErr != "" {
			return fmt.Errorf("刷新失败，继续使用缓存: %s", info.LastErr)
		}
		fmt.Printf("刷新完成：%d 个节点，当前节点 %s\n", info.Nodes, orNA(info.Current))
		return nil
	}
	fmt.Println("\n仍在刷新，稍后可用 fly status 查看")
	return nil
}

func cmdStatus() {
	a := mustApp()
	pid := daemon.Running(a.Dir)
	fmt.Printf("fly %s  ", version)
	if pid == 0 {
		fmt.Println("状态: 未运行")
		fmt.Printf("代理端口(未监听): 127.0.0.1:%d\n", a.Cfg.MixedPort)
		return
	}
	fmt.Printf("状态: 运行中（pid %d）\n", pid)
	var info struct {
		ProxyPort    int      `json:"proxy_port"`
		Nodes        int      `json:"nodes"`
		Current      string   `json:"current"`
		AutoNow      string   `json:"auto_now"`
		LastErr      string   `json:"last_err"`
		UpdateErr    string   `json:"update_err"`
		Updating     bool     `json:"updating"`
		Starting     bool     `json:"starting"`
		AdminAddr    string   `json:"admin_addr"`
		Ready        bool     `json:"ready"`
		OtherClients []string `json:"other_clients"`
		Profile      *struct {
			Name string `json:"name"`
			Host string `json:"host"`
		} `json:"profile"`
		Subscription *struct {
			Used   int64 `json:"used"`
			Total  int64 `json:"total"`
			Expire int64 `json:"expire"`
		} `json:"subscription"`
	}
	if err := getJSON("http://"+a.Cfg.AdminAddr+"/api/info", &info); err != nil {
		fmt.Println("控制台无响应:", err)
		return
	}
	fmt.Printf("Proxy Switcher 代理: 127.0.0.1:%d（HTTP / SOCKS5）\n管理网页: http://%s\n", info.ProxyPort, info.AdminAddr)
	if info.Profile != nil && info.Profile.Name != "" {
		fmt.Printf("订阅: %s（%s）\n", info.Profile.Name, info.Profile.Host)
	}
	if info.Starting {
		fmt.Println("订阅: 正在启动加载（订阅源慢时可能需要 1-2 分钟），稍后再查")
		return
	}
	if !info.Ready {
		fmt.Println("代理尚未就绪，请在管理网页设置或检查订阅")
		if info.LastErr != "" {
			fmt.Println("原因:", info.LastErr)
		}
		return
	}
	fmt.Printf("节点: %d   当前: %s\n", info.Nodes, orNA(info.Current))
	if len(info.OtherClients) > 0 {
		fmt.Printf("注意: %s 正在使用 fly（最近 10 分钟内）。fly 只提示、不拦截；若非本意，检查它的启动环境里有没有 HTTPS_PROXY / HTTP_PROXY、系统代理或别的代理设置。\n", strings.Join(info.OtherClients, "、"))
	}
	if info.AutoNow != "" {
		fmt.Printf("自动选择最快: %s\n", info.AutoNow)
	}
	if info.Updating {
		fmt.Println("订阅: 正在刷新…")
	} else if info.UpdateErr != "" {
		fmt.Println("订阅: 上次刷新失败 -", info.UpdateErr)
	}
	if info.LastErr != "" {
		fmt.Println("缓存模式（最近一次拉取失败）:", info.LastErr)
	}
	if s := info.Subscription; s != nil {
		if s.Total > 0 {
			fmt.Printf("流量: %.1f / %.1f GB\n", float64(s.Used)/1073741824, float64(s.Total)/1073741824)
		}
		if s.Expire > 0 {
			fmt.Printf("到期: %s\n", time.Unix(s.Expire, 0).Format("2006-01-02"))
		}
	}
}

func orNA(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func cmdInit() {
	fs := flag.NewFlagSet("init", flag.ExitOnError)
	source := fs.String("url", "", "验证并更换当前订阅的地址（添加更多订阅请用 fly sub add）")
	port := fs.Int("port", 0, "本地代理端口")
	admin := fs.String("admin", "", "本机管理地址，例如 127.0.0.1:7889")
	_ = fs.Parse(os.Args[2:])
	a := mustApp()
	active := daemon.Running(a.Dir) != 0
	if active && (*port != 0 && *port != a.Cfg.MixedPort || *admin != "" && *admin != a.Cfg.AdminAddr) {
		fatal(fmt.Errorf("请先运行 fly stop，再修改代理或管理端口；修改后运行 fly start"))
	}
	if *port != 0 {
		a.Cfg.MixedPort = *port
	}
	if *admin != "" {
		a.Cfg.AdminAddr = *admin
	}
	if err := a.Cfg.Validate(); err != nil {
		fatal(err)
	}
	if *source != "" {
		*source = strings.TrimSpace(*source)
		if err := sub.ValidateURL(*source); err != nil {
			fatal(err)
		}
		if active {
			data, _ := json.Marshal(map[string]string{"url": *source, "download_proxy": a.Cfg.Active().DownloadProxy})
			client := &http.Client{Transport: localClient.Transport, Timeout: 120 * time.Second}
			resp, err := client.Post("http://"+a.Cfg.AdminAddr+"/api/subscription", "application/json", bytes.NewReader(data))
			if err != nil {
				fatal(fmt.Errorf("无法完成订阅验证，请在管理网页重试"))
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
			resp.Body.Close()
			if resp.StatusCode >= 300 {
				fatal(fmt.Errorf("%s", sub.Redact(string(body))))
			}
			loaded, err := config.Load(a.Dir)
			if err != nil {
				fatal(err)
			}
			a.Cfg = loaded
		} else {
			if err := core.Init(a.Dir); err != nil {
				fatal(err)
			}
			defer core.StopMixed()
			if err := a.ChangeSubscription(context.Background(), *source, a.Cfg.Active().DownloadProxy, nil); err != nil {
				fatal(err)
			}
		}
		fmt.Println("订阅已验证并保存；节点可达性请到管理网页测试。")
	} else if *port != 0 || *admin != "" {
		if err := config.Save(a.Dir, a.Cfg); err != nil {
			fatal(err)
		}
		fmt.Println("配置已保存")
	}
	fmt.Printf("配置文件: %s\n", filepath.Join(a.Dir, "fly.yaml"))
	description := "尚未设置"
	if p := a.Cfg.Active(); p.ID != "" {
		if p.Imported {
			description = "本地导入：" + p.Name
		} else {
			description = p.Name + "（" + p.Host() + "）"
		}
	}
	fmt.Printf("订阅来源: %s\n代理端口: %d\n管理网页: http://%s\n", description, a.Cfg.MixedPort, a.Cfg.AdminAddr)
}

// profileRow is one saved subscription as the console API describes it.
type profileRow struct {
	ID           string     `json:"id"`
	Name         string     `json:"name"`
	Host         string     `json:"host"`
	Imported     bool       `json:"imported"`
	Current      bool       `json:"current"`
	RefreshHours int        `json:"refresh_hours"`
	Error        string     `json:"error"`
	Info         *usageInfo `json:"info"`
}

// usageInfo is what fly recorded about a subscription's last accepted content.
type usageInfo struct {
	Used      int64 `json:"used"`
	Total     int64 `json:"total"`
	Expire    int64 `json:"expire"`
	FetchedAt int64 `json:"fetched_at"`
	Nodes     int   `json:"nodes"`
}

func findProfile(rows []profileRow, query string) (*profileRow, bool) {
	for i := range rows {
		if rows[i].ID == query || strings.EqualFold(rows[i].Name, query) {
			return &rows[i], true
		}
	}
	return nil, false
}

// profiles lists the saved subscriptions, asking the daemon when it runs and
// reading ~/.fly otherwise.
func profiles(a *app.App) ([]profileRow, error) {
	if daemon.Running(a.Dir) == 0 {
		var rows []profileRow
		for _, st := range a.ProfileStates() {
			row := profileRow{ID: st.Profile.ID, Name: st.Profile.Name, Host: st.Profile.Host(), Imported: st.Profile.Imported, Current: st.Current, RefreshHours: st.Profile.RefreshHours, Error: st.Err}
			if st.Info != nil {
				row.Info = &usageInfo{st.Info.Used(), st.Info.Total, st.Info.Expire, st.Info.FetchedAt.Unix(), st.Info.Nodes}
			}
			rows = append(rows, row)
		}
		return rows, nil
	}
	data, err := request(a, http.MethodGet, "/api/profiles", nil, 8*time.Second)
	if err != nil {
		return nil, err
	}
	var list struct {
		Profiles []profileRow `json:"profiles"`
	}
	if err = json.Unmarshal(data, &list); err != nil {
		return nil, err
	}
	return list.Profiles, nil
}

func printProfiles(rows []profileRow) {
	if len(rows) == 0 {
		fmt.Println("尚无订阅。添加：fly sub add <url>   导入文件：fly sub import <file>")
		return
	}
	fmt.Printf("已保存 %d 个订阅（* 为当前使用）\n", len(rows))
	for _, row := range rows {
		mark := " "
		if row.Current {
			mark = "*"
		}
		kind := row.Host
		if row.Imported {
			kind = "本地文件"
		}
		fmt.Printf("%s %-20s %s", mark, row.Name, kind)
		if row.Info != nil && row.Info.Nodes > 0 {
			fmt.Printf("   %d 个节点", row.Info.Nodes)
		}
		switch {
		case row.Imported:
		case row.RefreshHours > 0:
			fmt.Printf("   每 %d 小时更新", row.RefreshHours)
		default:
			fmt.Print("   不自动更新")
		}
		fmt.Println()
		if row.Error != "" {
			fmt.Printf("    ! 上次更新失败: %s\n", row.Error)
		}
	}
}

// parseFlags accepts flags on either side of the positional arguments, so both
// "fly sub add --name X <url>" and "fly sub add <url> --name X" work.
func parseFlags(fs *flag.FlagSet, args []string) []string {
	var positional []string
	for len(args) > 0 {
		_ = fs.Parse(args) // flag.ExitOnError reports a bad flag and exits itself
		rest := fs.Args()
		if len(rest) == 0 {
			break
		}
		positional = append(positional, rest[0])
		args = rest[1:]
	}
	return positional
}

// request sends one JSON request to the running daemon. A refused change comes
// back as the daemon's own message, which never contains a subscription address.
func request(a *app.App, method, path string, payload any, timeout time.Duration) ([]byte, error) {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, "http://"+a.Cfg.AdminAddr+path, body)
	if err != nil {
		return nil, err
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Transport: localClient.Transport, Timeout: timeout}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接 fly（是否在运行？）: %w", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		if len(data) == 0 {
			return nil, fmt.Errorf("fly 返回 %d", resp.StatusCode)
		}
		return nil, fmt.Errorf("%s", sub.Redact(string(data)))
	}
	return data, nil
}

// online reports whether changes must go through the daemon. An offline fly is
// started for a moment so a new profile is really validated before it is saved.
func online(a *app.App) bool { return daemon.Running(a.Dir) != 0 }

func withCore(a *app.App, change func() error) {
	// The core's startup chatter belongs in the daemon log, not on a terminal.
	mihomolog.SetLevel(mihomolog.WARNING)
	if err := core.Init(a.Dir); err != nil {
		fatal(err)
	}
	defer core.StopMixed()
	if err := change(); err != nil {
		fatal(err)
	}
}

// cmdSub manages the saved subscriptions: fly sub list | add | import | use | update | rm.
func cmdSub() {
	if len(os.Args) < 3 {
		a := mustApp()
		rows, err := profiles(a)
		if err != nil {
			fatal(err)
		}
		printProfiles(rows)
		return
	}
	action := os.Args[2]
	if action == "list" || action == "ls" {
		a := mustApp()
		rows, err := profiles(a)
		if err != nil {
			fatal(err)
		}
		printProfiles(rows)
		return
	}
	fs := flag.NewFlagSet("fly sub "+action, flag.ExitOnError)
	name := fs.String("name", "", "显示名称（留空则使用服务商给的名称或域名）")
	proxy := fs.String("proxy", "", "备用下载代理，例如 http://127.0.0.1:7897")
	ua := fs.String("ua", "", "下载时使用的 User-Agent（留空为 clash.meta/fly）")
	interval := fs.Int("interval", config.DefaultRefreshHours, "自动更新间隔（小时，0 表示不自动更新）")
	insecure := fs.Bool("insecure", false, "接受无效或自签名证书")
	args := parseFlags(fs, os.Args[3:])
	a := mustApp()
	switch action {
	case "add", "import":
		if len(args) != 1 {
			fatal(fmt.Errorf("用法：fly sub %s <%s> [--name 名称]", action, map[string]string{"add": "url", "import": "file"}[action]))
		}
		p := config.Profile{Name: *name, DownloadProxy: *proxy, UserAgent: *ua, InsecureTLS: *insecure, RefreshHours: *interval}
		var content []byte
		if action == "add" {
			p.URL = args[0]
		} else {
			data, err := os.ReadFile(args[0])
			if err != nil {
				fatal(err)
			}
			content = data
		}
		subSave(a, p, content)
	case "use":
		if len(args) != 1 {
			fatal(fmt.Errorf("用法：fly sub use <名称>"))
		}
		subUse(a, args[0])
	case "rm", "remove":
		if len(args) != 1 {
			fatal(fmt.Errorf("用法：fly sub rm <名称>"))
		}
		subRemove(a, args[0])
	case "update":
		if len(args) > 1 {
			fatal(fmt.Errorf("用法：fly sub update [名称]"))
		}
		if !online(a) {
			fatal(fmt.Errorf("fly 未运行；请先 fly start"))
		}
		rows, err := profiles(a)
		if err != nil {
			fatal(err)
		}
		var targets []*profileRow
		if len(args) == 1 {
			row, ok := findProfile(rows, args[0])
			if !ok {
				fatal(fmt.Errorf("没有名为「%s」的订阅", args[0]))
			}
			targets = append(targets, row)
		} else {
			for i := range rows {
				if rows[i].Current {
					targets = append(targets, &rows[i])
				}
			}
		}
		if len(targets) == 0 {
			fatal(fmt.Errorf("尚无订阅；用 fly sub add <url> 添加"))
		}
		for _, row := range targets {
			if err := refresh(a, row); err != nil {
				fatal(err)
			}
		}
	default:
		fmt.Fprintf(os.Stderr, "未知子命令 %q\n\n", action)
		usage()
		os.Exit(2)
	}
}

// subSave validates a new subscription and makes it the active one.
func subSave(a *app.App, p config.Profile, content []byte) {
	if online(a) {
		body := map[string]any{"name": p.Name, "download_proxy": p.DownloadProxy, "user_agent": p.UserAgent, "insecure_tls": p.InsecureTLS, "refresh_hours": p.RefreshHours}
		if content != nil {
			body["content"] = string(content)
		} else {
			body["url"] = p.URL
		}
		data, err := request(a, http.MethodPost, "/api/profiles", body, 130*time.Second)
		if err != nil {
			fatal(err)
		}
		var done struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(data, &done)
		rows, _ := profiles(a)
		if row, ok := findProfile(rows, done.ID); ok {
			p.Name = row.Name
		}
	} else {
		withCore(a, func() error {
			saved, err := a.AddProfile(context.Background(), p, content)
			p = saved
			return err
		})
	}
	fmt.Printf("订阅已验证并启用：%s\n", p.Name)
}

// subUse switches to a saved subscription by name or id.
func subUse(a *app.App, query string) {
	if online(a) {
		if _, err := request(a, http.MethodPut, "/api/profiles/current", map[string]string{"id": query}, 130*time.Second); err != nil {
			fatal(err)
		}
	} else {
		withCore(a, func() error { return a.ActivateProfile(context.Background(), query) })
	}
	fmt.Printf("已切换到订阅 %s\n", query)
}

// subRemove deletes a saved subscription by name or id.
func subRemove(a *app.App, query string) {
	if online(a) {
		if _, err := request(a, http.MethodDelete, "/api/profiles/"+url.PathEscape(query), nil, 130*time.Second); err != nil {
			fatal(err)
		}
	} else {
		// Removing the running profile activates another one or stops the proxy.
		withCore(a, func() error { return a.RemoveProfile(context.Background(), query) })
	}
	fmt.Printf("已删除订阅 %s\n", query)
}

// connectionLine and clientLine are the rows the console reports about who uses fly.
type connectionLine struct {
	Process string   `json:"process"`
	Host    string   `json:"host"`
	Rule    string   `json:"rule"`
	Chain   []string `json:"chain"`
}

type clientLine struct {
	Process     string    `json:"process"`
	Browser     bool      `json:"browser"`
	Connections int       `json:"connections"`
	Peak        int       `json:"peak"`
	Traffic     int64     `json:"traffic"`
	LastSeen    time.Time `json:"last_seen"`
	Hosts       []string  `json:"hosts"`
}

type connectionsView struct {
	Connections []connectionLine `json:"connections"`
	Clients     []clientLine     `json:"clients"`
	Active      int              `json:"active"`
	Upload      int64            `json:"upload_total"`
	Download    int64            `json:"download_total"`
}

// cmdConnections shows which programs used the proxy in the last ten minutes and
// what is live right now. It reads; it never stops anything.
func cmdConnections() {
	a := mustApp()
	data, err := request(a, http.MethodGet, "/api/connections", nil, 8*time.Second)
	if err != nil {
		fatal(err)
	}
	var view connectionsView
	if err = json.Unmarshal(data, &view); err != nil {
		fatal(err)
	}
	printConnections(os.Stdout, view)
}

func printConnections(w io.Writer, view connectionsView) {
	fmt.Fprintf(w, "最近 10 分钟内有 %d 个程序经过 fly，当前 %d 条连接；本次运行累计上行 %s、下行 %s\n", len(view.Clients), view.Active, sizeOf(view.Upload), sizeOf(view.Download))
	if len(view.Clients) == 0 {
		fmt.Fprintln(w, "  还没有程序经过 fly")
	}
	for _, c := range view.Clients {
		kind := "其它程序"
		if c.Browser {
			kind = "浏览器"
		}
		fmt.Fprintf(w, "  %s · %s · %d 个连接（最多 %d） · %s · 最近 %s\n", c.Process, kind, c.Connections, c.Peak, sizeOf(c.Traffic), ago(c.LastSeen))
		if len(c.Hosts) > 0 {
			fmt.Fprintf(w, "      访问：%s\n", strings.Join(c.Hosts, "，"))
		}
	}
	if len(view.Connections) > 0 {
		fmt.Fprintln(w, "\n当前连接（最多显示 20 条）：")
		for i, c := range view.Connections {
			if i >= 20 {
				break
			}
			fmt.Fprintf(w, "  %s · %s · %s\n", c.Process, c.Host, strings.Join(c.Chain, " › "))
		}
	}
}

// cmdDoctor reports the environment checks. It asks the daemon when fly runs,
// because the daemon's own start-up environment is what matters, and checks the
// configured ports only when nothing holds them.
func cmdDoctor() {
	a := mustApp()
	var findings []doctor.Finding
	if online(a) {
		data, err := request(a, http.MethodGet, "/api/doctor", nil, 20*time.Second)
		if err != nil {
			fatal(err)
		}
		var view struct {
			Findings []doctor.Finding `json:"findings"`
		}
		if err = json.Unmarshal(data, &view); err != nil {
			fatal(err)
		}
		findings = view.Findings
	} else {
		// Nothing of fly's is running, so its ports should be free.
		cfg := a.ConfigSnapshot()
		var ports []int
		for _, port := range []int{cfg.MixedPort, adminPort(cfg.AdminAddr)} {
			if port > 0 {
				ports = append(ports, port)
			}
		}
		findings = doctor.Run(context.Background(), a.DoctorSystem(ports...))
	}
	fmt.Println("环境检查（只报告，不修改）：")
	printFindings(os.Stdout, findings, false)
}

func adminPort(address string) int {
	_, port, err := net.SplitHostPort(address)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(port)
	return n
}

// checkNames are how the checks are labelled on the terminal.
var checkNames = map[string]string{"system-proxy": "系统代理", "ports": "端口", "env-proxy": "启动环境", "fake-ip": "节点 DNS"}

func printFindings(w io.Writer, findings []doctor.Finding, warningsOnly bool) {
	shown := 0
	for _, f := range findings {
		if warningsOnly && f.Level != doctor.Warning {
			continue
		}
		mark := ""
		if f.Level == doctor.Warning {
			mark = "  ⚠ 注意"
		}
		fmt.Fprintf(w, "  %s：%s%s\n", checkNames[f.Check], f.Title, mark)
		if f.Detail != "" {
			fmt.Fprintf(w, "      %s\n", f.Detail)
		}
		if f.Advice != "" {
			fmt.Fprintf(w, "      → %s\n", f.Advice)
		}
		shown++
	}
	if warningsOnly && shown > 0 {
		fmt.Fprintln(w, "详情：fly doctor")
	}
}

func ago(t time.Time) string {
	if t.IsZero() {
		return "未知"
	}
	switch d := time.Since(t); {
	case d < 5*time.Second:
		return "刚刚"
	case d < time.Minute:
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	default:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	}
}

func sizeOf(n int64) string {
	switch value := float64(n); {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", value/1024)
	case n < 1024*1024*1024:
		return fmt.Sprintf("%.1f MB", value/1024/1024)
	default:
		return fmt.Sprintf("%.2f GB", value/1024/1024/1024)
	}
}
