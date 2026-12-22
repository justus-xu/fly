'use client';

import { useState } from 'react';
import {
  ArrowDown, ArrowUp, ArrowUpDown, ChevronRight, Clock3, Globe2, Info as InfoIcon, Layers,
  Monitor, Network, Pause, Play, Route, Search, Send, SquareTerminal, Unplug, X,
} from 'lucide-react';
import { api, message, redact } from '@/lib/api';
import type { Info, RuleData } from '@/lib/types';
import { useConnections, type Client, type Flow, type Traffic } from '@/lib/use-connections';
import { Button } from './ui/button';
import { Input } from './ui/input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from './ui/dialog';
import './connections.css';

function bytes(n: number) {
  if (!Number.isFinite(n) || n < 0) return '—';
  const units = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return Number(n.toFixed(i > 2 ? 2 : 1)) + ' ' + units[i];
}
function duration(seconds: number, long = false) {
  const hours = Math.floor(seconds / 3600);
  const minutes = Math.floor(seconds / 60) % 60;
  if (long) return hours ? hours + ' 小时 ' + minutes + ' 分' : minutes ? minutes + ' 分钟' : '不足 1 分钟';
  return [hours || null, minutes, Math.floor(seconds % 60)].filter(n => n !== null)
    .map(n => String(n).padStart(2, '0')).join(':');
}

type Program = Client & { count: number; bytes: number; targets: Set<string> };
function programs(flows: Flow[], recent?: Traffic['recent_processes']) {
  const result = new Map<string, Program>();
  function ensure({ process, kind, pid }: Client) {
    const key = process + '/' + (pid ?? '');
    const app = result.get(key) ?? { process, kind, pid, count: 0, bytes: 0, targets: new Set<string>() };
    result.set(key, app);
    return app;
  }
  for (const flow of flows) {
    const app = ensure(flow);
    app.count++;
    app.bytes += flow.upload + flow.download;
    app.targets.add(redact(flow.target));
  }
  recent?.forEach(client => {
    const app = ensure(client);
    client.targets.forEach(target => app.targets.add(redact(target)));
    if (client.count != null) app.count = client.count;
    if (client.bytes != null) app.bytes = client.bytes;
  });
  return Array.from(result.values()).sort((a, b) => b.count - a.count || b.bytes - a.bytes);
}

function ClientIcon({ kind }: Pick<Client, 'kind'>) {
  const Icon = kind === 'browser' ? Globe2 : kind === 'other' ? SquareTerminal : kind === 'service' ? Send : Monitor;
  return <span className="client-icon" aria-hidden="true" data-kind={kind}><Icon/></span>;
}

function ClientTip({ apps }: { apps: Program[] }) {
  const other = apps.filter(a => a.kind === 'other' && a.count);
  if (!other.length) return null;
  const names = Array.from(new Set(other.map(a => redact(a.process))));
  return (
    <div className="client-tip">
      <InfoIcon aria-hidden="true"/>
      <span>{names.slice(0, 2).join('、')}{names.length > 2 && ' 等'} 正在使用 fly。
        如果只想让浏览器走代理，请检查这些程序的代理设置和 HTTP_PROXY、HTTPS_PROXY 环境变量。</span>
    </div>
  );
}

type SummaryProps = { data?: Traffic; info: Info; routing: RuleData };
export function TrafficSummary({ data, info, routing }: SummaryProps) {
  const badges = [
    { name: '活跃连接', icon: Network, value: data?.active ?? data?.connections.length ?? '—', link: '#connections' },
    { name: '累计流量', icon: ArrowUpDown, value: data ? bytes(data.upload + data.download) : '—', link: '#connections' },
    { name: '生效规则', icon: Route, value: routing.rules.length.toLocaleString('zh-CN'), link: '#rules' },
    { name: '运行时长', icon: Clock3, value: info.uptime_seconds != null ? duration(info.uptime_seconds, true) : '—' },
  ];
  return <div className="panel traffic-strip" aria-label="运行概况">
    {badges.map(({ name, icon: Icon, value, link }) => {
      const body = <><span><Icon/>{name}</span><strong>{value}</strong></>;
      return link ? <a key={name} href={link}>{body}</a> : <div key={name}>{body}</div>;
    })}
  </div>;
}

function RuleSummary({ routing, data }: { routing: RuleData; data?: Traffic }) {
  const pending = routing.providers.filter(p => !p.count).length;
  const matches = data?.matches;
  const routes = matches && [['代理', matches.proxy], ['直连', matches.direct], ['拒绝', matches.reject]] as const;
  return (
    <section className="panel route-overview">
      <div className="panel-head">
        <h2><Route/>分流规则</h2><a href="#rules" className="more">查看规则<ChevronRight/></a>
      </div>
      <p>已生效 {routing.rules.length} 条规则 · {routing.providers.length} 个订阅规则集</p>
      {!!pending && <a className="provider-note" href="#rules">{pending} 个规则集暂无有效条目<ChevronRight/></a>}
      {routes && <>
        <div className="hits-bar" aria-hidden="true">{routes.map(([name,n]) => <i key={name} style={{ flex: n }}/>)}</div>
        <div className="hit-counts">{routes.map(([name,n]) =>
          <span key={name}><i/>{name}<strong>{n.toLocaleString('zh-CN')}</strong></span>
        )}</div>
      </>}
      {data && <div className="traffic-split">
        <span><ArrowUp/>上传 {bytes(data.upload)}</span><span><ArrowDown/>下载 {bytes(data.download)}</span>
      </div>}
    </section>
  );
}

export function TrafficOverview({ data, routing, error, enabled }: {
  data?: Traffic; routing: RuleData; error: string; enabled: boolean;
}) {
  const apps = data ? programs(data.connections, data.recent_processes) : [];
  const rules = <RuleSummary routing={routing} data={data}/>;
  if (!enabled) return <div className="traffic-bottom">{rules}</div>;
  return <div className="traffic-bottom overview-grid">
    <section className="panel recent-programs">
      <div className="panel-head">
        <h2><Layers/>{data?.recent_processes ? '最近 10 分钟使用 fly 的程序' : '正在使用 fly 的程序'}</h2>
        <a href="#connections" className="more">全部连接<ChevronRight/></a>
      </div>
      {error ? <p className="traffic-notice" role="alert">无法刷新连接信息，{error}</p> :
        !data ? <p className="traffic-notice">正在读取程序…</p> :
        !apps.length && <p className="traffic-notice">暂无程序使用本机代理</p>}
      <ClientTip apps={apps}/>
      {apps.slice(0, 5).map(app => (
        <div className="program-line" key={app.process + '/' + app.pid}>
          <ClientIcon kind={app.kind}/>
          <div>
            <strong>{redact(app.process) || '未知程序'}</strong>
            <p>{app.pid != null && 'PID ' + app.pid + ' · '}{Array.from(app.targets).slice(0, 2).join('、')}</p>
          </div>
          <span>{app.count ? app.count + ' 个连接' : '已结束'}</span>
          <strong>{app.bytes > 0 ? bytes(app.bytes) : '—'}</strong>
        </div>
      ))}
    </section>
    {rules}
  </div>;
}

function FlowTable({ rows, close }: { rows: Flow[]; close?: (flow: Flow) => void }) {
  return (
    <table className="flow-table">
      <thead><tr>
        <th>程序</th><th>目标地址</th><th>命中规则</th><th>节点链</th><th>上传</th><th>下载</th><th>时长</th>
        {close && <th><span className="sr-only">操作</span></th>}
      </tr></thead>
      <tbody>{rows.map(flow => (
        <tr key={flow.id}>
          <th scope="row"><div className="flow-app">
            <ClientIcon kind={flow.kind}/>
            <div><strong>{redact(flow.process) || '未知程序'}</strong>
              {flow.pid != null && <p>PID {flow.pid}</p>}</div>
          </div></th>
          <td data-label="目标">{redact(flow.target)}</td>
          <td data-label="规则">{redact(flow.rule || '—')}</td>
          <td data-label="节点链"><span data-direct={flow.chain.includes('DIRECT')}>
            {flow.chain.map(step => step === 'DIRECT' ? '直连' : redact(step)).join(' › ') || '—'}
          </span></td>
          <td data-label="上传">{bytes(flow.upload)}</td>
          <td data-label="下载">{bytes(flow.download)}</td>
          <td data-label="时长">{duration(flow.duration_seconds)}</td>
          {close && <td><Button size="icon-sm" variant="ghost" aria-label={'断开 ' + redact(flow.target)} title="断开连接"
            onClick={() => close(flow)}><X/></Button></td>}
        </tr>
      ))}</tbody>
    </table>
  );
}

export function Connections({ info, offline }: { info?: Info; offline: boolean }) {
  const enabled = !!info?.capabilities?.includes('connections') && !offline;
  const [paused, setPaused] = useState(false);
  const { data, error, refresh } = useConnections(enabled, 2000, paused);
  const [selected, setSelected] = useState('');
  const [query, setQuery] = useState('');
  const [confirm, setConfirm] = useState<Flow | 'all'>();
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState('');
  const [notice, setNotice] = useState('');
  const [limit, setLimit] = useState(100);
  const canClose = enabled && info?.capabilities?.includes('disconnect') && !error;
  const all = data?.connections ?? [];
  const apps = programs(all);
  const term = query.trim().toLowerCase();
  const filtered = all.filter(flow => (!selected || selected === flow.process + '/' + flow.pid) &&
    (!term || [flow.process, flow.pid, flow.target, flow.rule, ...flow.chain].join(' ').toLowerCase().includes(term)));

  async function disconnect() {
    if (!confirm || !canClose || busy) return;
    setBusy(true);
    setProblem('');
    try {
      const path = confirm === 'all' ? 'connections' : 'connections/' + encodeURIComponent(confirm.id);
      await api(path, { method: 'DELETE' });
      setNotice(confirm === 'all' ? '已断开全部连接，程序可能会自动重连。' : '已断开所选连接。');
      setConfirm(undefined);
      setSelected('');
      setPaused(false);
      refresh();
    } catch (e) { setProblem(message(e)); }
    finally { setBusy(false); }
  }
  function ask(target: Flow | 'all') {
    setNotice('');
    setProblem('');
    setConfirm(target);
  }
  if (!enabled) return <section className="panel empty-state">
    <Network/><h2>{offline ? '连接信息暂不可用' : info ? '当前版本尚未提供连接信息' : '正在连接本机服务…'}</h2>
    {info && !offline && <p>服务支持后，这里会显示使用代理的程序、目标地址、分流规则与流量。</p>}
    <a className="more" href="#diagnostics">检查网站连通性<ChevronRight/></a>
  </section>;
  return (
    <>
      <section className="panel flows">
        <div className="flow-toolbar">
          <h2>活跃连接 <span className="total">{data ? data.active ?? all.length : '—'}</span></h2>
          <div className="flow-search">
            <Search/><Input type="search" aria-label="搜索连接" placeholder="搜索程序、域名、规则或节点" value={query}
              onChange={e => { setQuery(e.target.value); setLimit(100); }}/>
          </div>
          <Button variant="outline" disabled={!data || busy} onClick={() => setPaused(v => !v)}>
            {paused ? <><Play/>恢复刷新</> : <><Pause/>暂停刷新</>}
          </Button>
          {info?.capabilities?.includes('disconnect') &&
            <Button variant="outline" className="disconnect-all" disabled={!(data?.active ?? all.length) || !canClose || busy}
              onClick={() => ask('all')}><Unplug/>全部断开</Button>}
        </div>
        {error && <div className="traffic-notice" role="alert">连接刷新失败，{error}
          <Button variant="ghost" onClick={() => { setPaused(false); refresh(); }}>重试</Button>
        </div>}
        {notice && <p role="status" className="traffic-notice">{notice}</p>}
        {!!data && <>
          <div className="app-filter" role="group" aria-label="按程序筛选">
            <button aria-pressed={!selected} onClick={() => setSelected('')}>全部程序</button>
            {apps.map(app => {
              const key = app.process + '/' + app.pid;
              return <button key={key} aria-pressed={key === selected} title={'PID ' + (app.pid ?? '未知')}
                onClick={() => { setSelected(key === selected ? '' : key); setLimit(100); }}>
                <ClientIcon kind={app.kind}/>{redact(app.process) || '未知程序'}<span>{app.count} · {bytes(app.bytes)}</span>
              </button>;
            })}
          </div>
          <div className="flow-state">
            <span data-paused={paused || !!error}><i/>{paused ? '已暂停刷新' : error ? '等待重新连接' : '每 2 秒刷新'}</span>
            <span>{apps.length} 个程序 · {bytes(data.upload + data.download)} 累计流量{data.active != null && data.active > all.length && ` · 显示最新 ${all.length} 条`}</span>
          </div>
        </>}
        {!!filtered.length && <FlowTable rows={filtered.slice(0, limit)} close={canClose ? ask : undefined}/>}
        {filtered.length > limit && <Button className="flow-more" variant="ghost"
          onClick={() => setLimit(n => n + 100)}>显示更多连接（剩余 {filtered.length - limit} 条）</Button>}
        {!filtered.length && !error && <div className="empty-state">
          <Network/>{!data ? '正在读取连接…' : !all.length ? '当前没有活跃连接' : '没有匹配的连接'}
          {(selected || term) && <Button variant="ghost" onClick={() => { setSelected(''); setQuery(''); }}>显示全部</Button>}
        </div>}
      </section>
      <ClientTip apps={apps}/>
      <Dialog open={!!confirm} onOpenChange={open => { if (!open && !busy) setConfirm(undefined); }}>
        {confirm && <DialogContent showCloseButton={!busy}>
          <DialogHeader>
            <DialogTitle>{confirm === 'all' ? '断开全部连接？' : '断开此连接？'}</DialogTitle>
            <DialogDescription>
              {confirm === 'all' ? '这会断开所有程序的当前连接，包括筛选范围外的连接。'
                : '即将断开 ' + redact(confirm.process) + ' 到 ' + redact(confirm.target) + ' 的连接。'}
              正在进行的下载或请求可能中断。
            </DialogDescription>
          </DialogHeader>
          {(problem || error) && <p className="text-destructive" role="alert">{problem || error}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="outline" disabled={busy} onClick={() => setConfirm(undefined)}>取消</Button>
            <Button variant="destructive" disabled={busy || !canClose}
              onClick={() => void disconnect()}>{busy ? '断开中…' : '确认断开'}</Button>
          </div>
        </DialogContent>}
      </Dialog>
    </>
  );
}
