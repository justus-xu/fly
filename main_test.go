package main

import (
	"bytes"
	"flag"
	"reflect"
	"strings"
	"testing"
	"time"

	"fly/internal/doctor"
)

func TestParseFlagsAcceptsFlagsOnEitherSide(t *testing.T) {
	run := func(args ...string) (positional []string, name string, interval int) {
		fs := flag.NewFlagSet("fly sub add", flag.ContinueOnError)
		nameFlag := fs.String("name", "", "")
		intervalFlag := fs.Int("interval", 24, "")
		if err := fs.Parse(nil); err != nil {
			t.Fatal(err)
		}
		return parseFlags(fs, args), *nameFlag, *intervalFlag
	}
	for _, args := range [][]string{
		{"https://example.org/sub", "--name", "Work", "--interval", "6"},
		{"--name", "Work", "--interval", "6", "https://example.org/sub"},
		{"--name=Work", "https://example.org/sub", "--interval=6"},
	} {
		positional, name, interval := run(args...)
		if !reflect.DeepEqual(positional, []string{"https://example.org/sub"}) || name != "Work" || interval != 6 {
			t.Fatalf("%v parsed as %v name=%q interval=%d", args, positional, name, interval)
		}
	}
	if positional, name, interval := run("https://example.org/sub"); len(positional) != 1 || name != "" || interval != 24 {
		t.Fatalf("defaults lost: %v %q %d", positional, name, interval)
	}
	if positional, _, _ := run("a", "b"); !reflect.DeepEqual(positional, []string{"a", "b"}) {
		t.Fatalf("several positional arguments: %v", positional)
	}
}

func TestConnectionsPrintWhoUsesFly(t *testing.T) {
	var out bytes.Buffer
	printConnections(&out, connectionsView{})
	if got := out.String(); got != "最近 10 分钟内有 0 个程序经过 fly，当前 0 条连接；本次运行累计上行 0 B、下行 0 B\n  还没有程序经过 fly\n" {
		t.Fatalf("empty view printed %q", got)
	}

	out.Reset()
	now := time.Now()
	printConnections(&out, connectionsView{
		Active: 23, Upload: 1536, Download: 5 << 30,
		Clients: []clientLine{
			{Process: "opencode", Connections: 23, Peak: 31, Traffic: 2048, LastSeen: now.Add(-30 * time.Second), Hosts: []string{"api.example.com", "cdn.example.com"}},
			{Process: "Google Chrome", Browser: true, Connections: 2, Peak: 9, Traffic: 1 << 20, LastSeen: now, Hosts: []string{"www.google.com"}},
		},
		Connections: []connectionLine{{Process: "opencode", Host: "api.example.com", Chain: []string{"香港 1", "♻️ 自动选择", "🚀 Proxy"}}},
	})
	want := `最近 10 分钟内有 2 个程序经过 fly，当前 23 条连接；本次运行累计上行 1.5 KB、下行 5.00 GB
  opencode · 其它程序 · 23 个连接（最多 31） · 2.0 KB · 最近 30 秒前
      访问：api.example.com，cdn.example.com
  Google Chrome · 浏览器 · 2 个连接（最多 9） · 1.0 MB · 最近 刚刚
      访问：www.google.com

当前连接（最多显示 20 条）：
  opencode · api.example.com · 香港 1 › ♻️ 自动选择 › 🚀 Proxy
`
	if got := out.String(); got != want {
		t.Fatalf("printed:\n%s\nwant:\n%s", got, want)
	}

	// A browser that opened hundreds of connections does not flood the terminal.
	out.Reset()
	var many []connectionLine
	for i := 0; i < 150; i++ {
		many = append(many, connectionLine{Process: "Safari", Host: "example.com"})
	}
	printConnections(&out, connectionsView{Active: 150, Connections: many, Clients: []clientLine{{Process: "Safari", Browser: true, Connections: 150, Peak: 150, LastSeen: now}}})
	// the program's line, a blank line and the heading, then twenty rows
	if lines := strings.Count(out.String(), "\n"); lines != 24 {
		t.Fatalf("%d lines printed for 150 connections", lines)
	}
}

func TestFindingsPrintEachCheckOnceAndOnlyWarningsOnStart(t *testing.T) {
	findings := []doctor.Finding{
		{Check: "system-proxy", Level: doctor.OK, Title: "系统代理未开启"},
		{Check: "system-proxy", Level: doctor.Info, Title: "系统代理指向其它程序", Detail: "HTTP / HTTPS / SOCKS 代理：127.0.0.1:7897，不是 fly。"},
		{Check: "fake-ip", Level: doctor.Warning, Title: "节点域名被解析成了 fake-ip", Detail: "系统 DNS 把 a.example → 198.18.0.29。", Advice: "先确认这是不是你想要的。"},
	}
	var out bytes.Buffer
	printFindings(&out, findings, false)
	want := `  系统代理：系统代理未开启
  系统代理：系统代理指向其它程序
      HTTP / HTTPS / SOCKS 代理：127.0.0.1:7897，不是 fly。
  节点 DNS：节点域名被解析成了 fake-ip  ⚠ 注意
      系统 DNS 把 a.example → 198.18.0.29。
      → 先确认这是不是你想要的。
`
	if got := out.String(); got != want {
		t.Fatalf("printed:\n%s\nwant:\n%s", got, want)
	}

	// After a start only what needs attention is shown, with where to read more.
	out.Reset()
	printFindings(&out, findings, true)
	if got := out.String(); got != "  节点 DNS：节点域名被解析成了 fake-ip  ⚠ 注意\n      系统 DNS 把 a.example → 198.18.0.29。\n      → 先确认这是不是你想要的。\n详情：fly doctor\n" {
		t.Fatalf("warnings only printed %q", got)
	}
	out.Reset()
	printFindings(&out, findings[:2], true)
	if got := out.String(); got != "" {
		t.Fatalf("nothing to warn about, yet printed %q", got)
	}
}

func TestAgoAndSizeSayItBriefly(t *testing.T) {
	now := time.Now()
	for when, want := range map[time.Time]string{
		{}: "未知", now: "刚刚", now.Add(-4 * time.Second): "刚刚", now.Add(-10 * time.Second): "10 秒前",
		now.Add(-59 * time.Second): "59 秒前", now.Add(-61 * time.Second): "1 分钟前", now.Add(-90 * time.Second): "1 分钟前",
		now.Add(-3 * time.Hour): "3 小时前", now.Add(time.Minute): "刚刚",
	} {
		if got := ago(when); got != want {
			t.Errorf("ago(%v) = %q, want %q", when, got, want)
		}
	}
	for n, want := range map[int64]string{
		0: "0 B", 1023: "1023 B", 1024: "1.0 KB", 1536: "1.5 KB", 1 << 20: "1.0 MB", 90 << 20: "90.0 MB", 1 << 30: "1.00 GB", 5 << 30: "5.00 GB",
	} {
		if got := sizeOf(n); got != want {
			t.Errorf("sizeOf(%d) = %q, want %q", n, got, want)
		}
	}
	for address, want := range map[string]int{"127.0.0.1:7889": 7889, "localhost:0": 0, "7889": 0, "": 0} {
		if got := adminPort(address); got != want {
			t.Errorf("adminPort(%q) = %d, want %d", address, got, want)
		}
	}
}
