'use client';

import { useEffect, useState } from 'react';
import {
  Activity, ArrowLeftRight, Check, ChevronRight, CircleAlert, CircleHelp, Copy, Globe,
  Globe2, Layers3, LayoutGrid, Monitor, Network, Plus, RefreshCw, Route, X, Zap,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Alert, AlertDescription } from '@/components/ui/alert';
import { redact } from '@/lib/api';
import { nodeMetric } from '@/lib/node-metrics';
import { AUTO, GROUP, label, type CheckResult, type Snapshot } from '@/lib/types';
import { useChecks } from '@/lib/use-checks';
import { useDashboard } from '@/lib/use-dashboard';
import { useConnections } from '@/lib/use-connections';
import { Connections, TrafficOverview, TrafficSummary } from './connections';
import { Diagnostics } from './diagnostics';
import { Flight } from './flight';
import { Latency, Nodes } from './nodes';
import { Profiles } from './profiles';
import { Routing } from './routing';
import { SetupHelp } from './setup-help';
import { Subscription } from './subscription';

const views = [
  { id: 'overview', name: '概览', title: '概览', icon: LayoutGrid },
  { id: 'nodes', name: '节点', title: '代理节点', icon: Globe2 },
  { id: 'subscriptions', name: '订阅', title: '订阅管理', icon: Layers3 },
  { id: 'rules', name: '规则', title: '分流规则', icon: Route },
  { id: 'connections', name: '连接', title: '连接管理', icon: Network },
  { id: 'diagnostics', name: '诊断', title: '网络诊断', icon: Activity },
] as const;

function useView() {
  const [view, setView] = useState<(typeof views)[number]>(views[0]);
  useEffect(() => {
    const sync = () => {
      const next = views.find(v => v.id === location.hash.slice(1)) ?? views[0];
      setView(next);
      document.documentElement.scrollTop = 0;
      document.title = next.title + ' · fly';
    };
    sync();
    window.addEventListener('hashchange', sync);
    return () => window.removeEventListener('hashchange', sync);
  }, []);
  return view;
}

function Brand() {
  return (
    <a className="brand" href="#overview" aria-label="fly 首页">
      <svg aria-hidden="true" viewBox="0 0 40 40" width="38" height="38">
        <path fill="#6dafff" d="M1 13 38 3 13 21Z"/>
        <path fill="#1738bd" d="m13 21 3 13L38 3Z"/>
        <path fill="#7bb8ff" d="m16 34 7-7-5-3L38 3Z"/>
        <path fill="#315ff4" d="m18 24 20-21-7 30Z"/>
      </svg>
      <span>fly</span>
    </a>
  );
}

function ProxyAddress({ address, help }: { address: string; help: () => void }) {
  const [feedback, setFeedback] = useState<'idle' | 'copied' | 'failed'>('idle');
  useEffect(() => {
    if (feedback === 'idle') return;
    const timer = setTimeout(() => setFeedback('idle'), 2500);
    return () => clearTimeout(timer);
  }, [feedback]);
  async function copy() {
    try {
      await navigator.clipboard.writeText(address);
      setFeedback('copied');
    } catch {
      setFeedback('failed');
    }
  }
  return (
    <section className="panel proxy-panel">
      <div className="panel-head">
        <h2><Monitor/>本机代理</h2>
        <button className="more" onClick={help} aria-label="Proxy Switcher 配置指南">配置指南<ChevronRight/></button>
      </div>
      <div className="address">
        <code>{address || '等待服务器连接'}</code>
        <Button aria-label="复制代理地址" title="复制代理地址" variant="ghost" size="sm"
          disabled={!address} onClick={copy} aria-live="polite">
          {feedback === 'copied' ? <><Check/>已复制</> : <><Copy/>复制</>}
        </Button>
      </div>
      {feedback === 'failed' ? <p role="alert" className="text-destructive">复制失败，请手动复制代理地址。</p>
        : <p>HTTP / SOCKS5 <span>·</span> 仅限本机访问</p>}
    </section>
  );
}

interface ConnectionProps {
  snapshot: Snapshot | null;
  latencies: Record<string, CheckResult>;
  disabled: boolean;
  offline: boolean;
  add: () => void;
  help: () => void;
  retry: () => void;
  select: (name: string) => Promise<boolean>;
}

function lastCheck(at: string) {
  const date = new Date(at);
  if (isNaN(date.getTime())) return '';
  return date.toLocaleString('zh-CN', {
    ...(date.toDateString() !== new Date().toDateString() && { month: 'numeric', day: 'numeric' }),
    hour: '2-digit', minute: '2-digit', hour12: false,
  });
}

function Connection({ snapshot, latencies, disabled, offline, add, help, retry, select }: ConnectionProps) {
  const info = snapshot?.info;
  const proxies = snapshot?.proxies ?? {};
  const selection = proxies[GROUP]?.now;
  const auto = selection === AUTO;
  const fallback = !!selection && proxies[selection]?.type?.toLowerCase() === 'fallback';
  const current = selection && (auto || fallback) ? proxies[selection]?.now : selection;
  const metric = current ? nodeMetric(current, proxies, latencies) : null;
  const failed = metric?.status === 'failed' || metric?.status === 'timeout';
  const fresh = info?.needs_subscription && !offline;
  const heading = offline ? '无法连接本机服务'
    : fresh ? '添加你的第一个订阅'
    : !info ? '正在连接…'
    : current ? label(current)
    : auto || fallback ? '正在选择节点…'
    : info.starting ? '正在启动…' : '代理尚未就绪';
  return (
    <section className="hero">
      <Flight/>
      <div className="hero-content">
        <p className="hero-label">{fresh ? '欢迎使用 fly' : offline ? '连接中断' : '当前节点'}</p>
        <div className="hero-heading">
          <h1 title={heading}>{heading}</h1>
          {selection && !fresh && !offline && (
            <span className="selection-type">{auto ? <Zap/> : <ArrowLeftRight/>}{auto ? '自动选择' : fallback ? '故障转移' : '手动选择'}</span>
          )}
        </div>
        <div className="hero-stat">
          {offline ? '请检查 fly 是否正在运行。'
            : fresh ? '粘贴 Clash / Mihomo 订阅链接，或导入本地文件。'
            : metric ? <>
              <Latency metric={metric}/>
              <span className="stat-divider"/>
              <span>{failed ? '请切换节点或测试网站'
                : metric.at ? `最近${metric.source === 'manual' ? '测速' : '检测'} ${lastCheck(metric.at)}`
                : metric.status === 'untested' ? '尚无检测记录' : 'Google 204 延迟'}</span>
            </> : info?.starting || !info ? '正在加载本机配置…' : '请检查订阅和节点状态。'}
        </div>
        <div className="hero-actions">
          {offline ? <Button onClick={retry}><RefreshCw/>重新连接</Button>
            : fresh ? <Button disabled={disabled} onClick={add}><Plus/>添加订阅</Button>
            : failed && !auto ? <Button disabled={disabled} onClick={() => void select(AUTO)}><Zap/>尝试自动选择</Button>
            : <Button asChild><a href="#nodes"><ArrowLeftRight/>切换节点</a></Button>}
          {fresh || offline ? <Button variant="outline" onClick={help}><CircleHelp/>快速上手</Button>
            : <Button variant="outline" asChild><a href="#diagnostics"><Globe/>测网站</a></Button>}
        </div>
      </div>
    </section>
  );
}

export default function Dashboard() {
  const { snapshot, connectionError, operation, busy, dismiss, select, update, save, refresh } = useDashboard();
  const view = useView();
  const overview = view.id === 'overview';
  const [rulesDirty, setRulesDirty] = useState(false);
  const [subscriptionOpen, setSubscriptionOpen] = useState(false);
  const [helpOpen, setHelpOpen] = useState(false);
  const [refreshKey, setRefreshKey] = useState(0);
  const [refreshing, setRefreshing] = useState(false);
  const info = snapshot?.info;
  const checks = useChecks(info?.generation);
  const offline = !!connectionError;
  const disabled = !!busy || offline || !info || info.starting || info.updating;
  const ready = !!info?.ready && !offline;
  const monitored = !!(overview && ready && info?.capabilities?.includes('connections'));
  const traffic = useConnections(monitored, 10000);
  const activeJob = checks.job && !checks.job.done && !checks.job.stale;
  const status = offline ? '连接中断' : !info ? '正在连接' : info.starting ? '正在启动'
    : info.updating ? '更新订阅中' : info.needs_subscription ? '等待添加订阅' : ready ? '本机代理已启动' : '代理未就绪';
  const backendMessage = info?.update_err ? '未启用新订阅：' + redact(info.update_err)
    : info?.last_err ? (info.ready ? '继续使用已保留的配置：' : '订阅加载失败：') + redact(info.last_err)
    : info?.updating ? '正在拉取订阅，节点较多时请稍候…' : '';
  const showHelp = () => setHelpOpen(true);
  const editSubscription = () => { dismiss(); setSubscriptionOpen(true); };

  async function reload() {
    if (refreshing) return;
    setRefreshing(true);
    if (monitored) traffic.refresh();
    if (view.id === 'subscriptions') setRefreshKey(n => n + 1);
    try { await refresh(); } finally { setRefreshing(false); }
  }

  const alerts = [
    { text: connectionError, error: true },
    { text: offline ? '' : backendMessage, error: !!(info?.last_err || info?.update_err) },
    { text: subscriptionOpen ? '' : operation?.text, error: operation?.error, close: dismiss },
    { text: offline || view.id === 'diagnostics' ? '' : checks.error, error: true },
  ];

  const nodes = (
    <Nodes snapshot={snapshot} disabled={disabled || !ready || checks.working}
      busy={busy} select={select} test={() => checks.start('latency')}
      sites={() => { location.hash = 'diagnostics'; }} job={checks.job}
      latencies={checks.latencies} cancel={checks.cancel} compact={overview}/>
  );
  const subscription = (
    <Subscription info={info} disabled={disabled} busy={busy} open={subscriptionOpen}
      setOpen={open => { if (open) editSubscription(); else { setSubscriptionOpen(false); dismiss(); } }}
      changed={refresh} save={save} update={update} compact={overview} saveError={operation?.error ? operation.text : ''}/>
  );

  return (
    <div className="app-shell">
      <a className="skip-link" href="#main-content" onClick={event => {
        event.preventDefault();
        document.getElementById('main-content')?.focus();
      }}>跳到内容</a>
      <header className="site-header">
        <div className="wrap topbar">
          <Brand/>
          {info?.demo && <span className="demo-tag" title="所有操作仅影响演示数据">演示</span>}
          <nav aria-label="主导航">
            {views.map(({ id, name, icon: Icon }) => (
              <a key={id} href={'#' + id} aria-current={view.id === id ? 'page' : undefined}>
                <Icon/><span>{name}</span>
                {rulesDirty && id === 'rules' && <i className="test-dot rule-dirty" aria-label="有未保存的规则"/>}
                {activeJob && id === (checks.job?.mode === 'latency' ? 'nodes' : 'diagnostics') &&
                  <i className="test-dot" aria-label="测试中"/>}
              </a>
            ))}
          </nav>
          <div className="utilities">
            <span aria-live="polite" className="service" data-state={offline ? 'offline' : ready ? 'ready' : 'pending'}>
              <i/>{status}
            </span>
            <Button variant="ghost" size="icon-sm" title="刷新状态" aria-label="刷新状态" disabled={refreshing || !!busy} onClick={reload}>
              <RefreshCw className={refreshing ? 'animate-spin' : ''}/>
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="使用帮助" title="使用帮助" onClick={showHelp}>
              <CircleHelp/>
            </Button>
          </div>
        </div>
      </header>

      <main className="wrap workspace" tabIndex={-1} id="main-content">
        <div className="notices" aria-live="polite">
          {alerts.map(({ text, error, close }, index) => text && (
            <Alert key={index} variant={error ? 'destructive' : 'default'} className={close ? 'pr-12' : undefined}>
              <CircleAlert/><AlertDescription>{text}</AlertDescription>
              {close && <Button variant="ghost" size="icon-sm" className="absolute right-2 top-1.5"
                aria-label="关闭操作提示" onClick={close}><X/></Button>}
            </Alert>
          ))}
        </div>
        {!overview && <div className="view-title">
          <h1>{view.title}</h1>
          {view.id === 'diagnostics' && ready && <span>检查当前节点或浏览器分流能否访问常用网站</span>}
          {view.id === 'connections' && info?.capabilities?.includes('connections') &&
            <span>查看通过本机代理的请求与分流路径</span>}
          {view.id === 'rules' && <span>自定义规则优先，按顺序匹配</span>}
          {view.id === 'nodes' && <span>共 {info?.nodes ?? 0} 个节点</span>}
        </div>}
        {overview && <Connection snapshot={snapshot} latencies={checks.latencies} disabled={disabled}
          offline={offline} add={editSubscription} help={showHelp} retry={reload} select={select}/>}
        {monitored && snapshot && <TrafficSummary data={traffic.data} info={snapshot.info} routing={snapshot.routing}/>}
        {overview ? (
          <div className="overview-grid">
            {info?.needs_subscription ? (
              <section className="panel onboarding">
                <h2>开始使用</h2>
                <ol>
                  <li><strong>导入订阅</strong><p>用 Safari 就能添加订阅。链接打不开时，可导入含完整节点的本地文件。</p></li>
                  <li><strong>选择并测试节点</strong><p>选好节点，在「诊断」里测试网站。此时还不需要浏览器插件。</p></li>
                  <li><strong>连接浏览器</strong><p>还没装 Chrome，或打不开应用商店？点「快速上手」查看下载和临时启动方法。</p></li>
                </ol>
              </section>
            ) : nodes}
            <aside>
              <ProxyAddress address={info ? '127.0.0.1:' + info.proxy_port : ''} help={showHelp}/>
              {subscription}
            </aside>
          </div>
        ) : view.id === 'subscriptions' ? (info?.profile
          ? <Profiles refreshKey={refreshKey} info={info} disabled={disabled} changed={refresh}/> : subscription)
          : view.id === 'nodes' ? nodes
          : view.id === 'connections' ? <Connections info={info} offline={offline}/>
          : view.id === 'diagnostics' ? <Diagnostics inline info={offline ? undefined : info} controls={checks} disabled={disabled || !ready}/>
          : null}
        {overview && snapshot && ready &&
          <TrafficOverview data={traffic.data} routing={snapshot.routing} error={traffic.error} enabled={monitored}/>}
        {(view.id === 'rules' || rulesDirty) && <div hidden={view.id !== 'rules'}>
          <Routing inline onDirtyChange={setRulesDirty} routing={snapshot?.routing} disabled={disabled} changed={refresh}/>
        </div>}
      </main>
      <footer className="wrap app-footer">
        <span>fly {info?.version && 'v' + info.version.replace(/^v/, '')}{info?.commit && ' · ' + info.commit}{info?.demo && ' · 演示数据'}</span>
        <span>{info && '管理地址 ' + info.admin_addr}</span>
      </footer>
      <SetupHelp open={helpOpen} setOpen={setHelpOpen} ready={ready} port={info?.proxy_port || 7888}/>
    </div>
  );
}
