'use client';

import { useEffect, useRef, useState } from 'react';
import { ArrowDownWideNarrow, Check, ChevronDown, ChevronRight, Gauge, Globe, Globe2, LoaderCircle, Search, Server, ShieldCheck, X, Zap } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { AUTO, GROUP, label, type CheckJob, type CheckResult, type Snapshot } from '@/lib/types';
import { nodeMetric, sortNodes, type Metric, type SortOrder } from '@/lib/node-metrics';
import './nodes.css';

interface Props {
  snapshot: Snapshot | null;
  disabled: boolean;
  busy: string | null;
  select: (name: string, group?: string) => Promise<boolean>;
  test: () => Promise<boolean>;
  sites: () => void;
  job: CheckJob | null;
  latencies?: Record<string, CheckResult>;
  cancel: () => Promise<void>;
  compact?: boolean;
}

const orders = {
  subscription: '订阅顺序', name: '按名称', latency: '延迟从低到高', available: '可用在前',
};
const filters = { all: '全部', ok: '检测通过', untested: '未测速', failed: '未通过' };
type Filter = keyof typeof filters;

// Region is inferred from a name for filtering, not a measurement of the egress IP.
const regions: [string, string, RegExp][] = [
  ['香港', '🇭🇰', /香港|Hong[\s-]*Kong|(?:^|[^a-z])HK(?![a-z])/i],
  ['日本', '🇯🇵', /日本|东京|東京|大阪|Japan|Tokyo|Osaka|(?:^|[^a-z])JP(?![a-z])/i],
  ['新加坡', '🇸🇬', /新加坡|狮城|Singapore|(?:^|[^a-z])SG(?![a-z])/i],
  ['美国', '🇺🇸', /美国|美國|洛杉矶|西雅图|United States|Los Angeles|Seattle|(?:^|[^a-z])USA?(?![a-z])/i],
  ['台湾', '🇹🇼', /台湾|台灣|臺灣|台北|Taiwan|Taipei|(?:^|[^a-z])TW(?![a-z])/i],
  ['韩国', '🇰🇷', /韩国|韓國|首尔|Korea|Seoul|(?:^|[^a-z])KR(?![a-z])/i],
  ['德国', '🇩🇪', /德国|法兰克福|Germany|Frankfurt|(?:^|[^a-z])DE(?![a-z])/i],
  ['英国', '🇬🇧', /英国|伦敦|London|United Kingdom|(?:^|[^a-z])(?:GB|UK)(?![a-z])/i],
  ['澳大利亚', '🇦🇺', /澳大利亚|悉尼|Australia|Sydney|(?:^|[^a-z])AU(?![a-z])/i],
  ['加拿大', '🇨🇦', /加拿大|Canada|(?:^|[^a-z])CA(?![a-z])/i],
  ['法国', '🇫🇷', /法国|巴黎|France|Paris|(?:^|[^a-z])FR(?![a-z])/i],
  ['荷兰', '🇳🇱', /荷兰|Netherlands|Amsterdam|(?:^|[^a-z])NL(?![a-z])/i],
];

function nodeRegion(name: string) {
  const flag = name.match(/[\u{1F1E6}-\u{1F1FF}]{2}/u)?.[0];
  const match = flag ? regions.find(([, symbol]) => symbol === flag)
    : regions.find(([, , pattern]) => pattern.test(name));
  return { region: match?.[0] ?? '其他', flag: flag ?? match?.[1] };
}

function checkLabel(metric: Metric) {
  if (metric.status === 'untested') return '暂无检测记录';
  const source = metric.source === 'manual' ? '手动测速' : '自动检测';
  if (!metric.at || !(Date.parse(metric.at) > 0)) return source;
  const date = new Date(metric.at);
  const day = date.toDateString() === new Date().toDateString() ? '' : (date.getMonth() + 1) + '/' + date.getDate() + ' ';
  return source + ' · ' + day + date.toTimeString().slice(0, 5);
}

function NodeName({ name, flag, details }: { name: string; flag?: string; details?: string }) {
  const text = label(name);
  const displayName = flag ? text.replace(flag, '').trim() : text;
  return <>
    <span className="node-symbol" aria-hidden="true">
      {name === AUTO ? <Zap fill="currentColor"/> : flag || <Globe2/>}
    </span>
    <span className="node-name">{displayName || text}{details && <small>{details}</small>}</span>
  </>;
}

export function Latency({ metric }: { metric: Metric }) {
  const { status, delay } = metric;
  const ok = status === 'ok' && delay != null;
  const tone = !ok ? status : delay < 150 ? 'fast' : delay < 300 ? 'medium' : 'slow';
  return (
    <span className="latency" data-tone={tone}>
      <span className="signal" aria-hidden="true"><i/><i/><i/><i/></span>
      {ok ? `${delay} ms` : status === 'untested' ? '未测速' : status === 'timeout' ? '超时' : '未通过'}
    </span>
  );
}

function CheckProgress({ job, cancel }: Pick<Props, 'job' | 'cancel'>) {
  if (!job || job.mode !== 'latency') return null;
  if (job.stale) return <p role="status" className="test-note">配置已变更，请重新测速。</p>;
  if (job.done) {
    const passed = job.results.filter(r => r.status === 'ok').length;
    const failed = job.results.filter(r => ['failed', 'timeout'].includes(r.status)).length;
    return <p role="status" className="test-note">
      {job.cancel_reason || `测速完成，${passed} 个通过，${failed} 个未通过。网站访问情况请在「诊断」中测试。`}
    </p>;
  }
  return (
    <div role="status" className="progress-row">
      <span>测速中 {job.completed} / {job.results.length}</span>
      <progress aria-label="测速进度" max={job.results.length || 1} value={job.completed}/>
      <Button size="sm" variant="ghost" onClick={() => void cancel()}>取消测速</Button>
    </div>
  );
}

export function Nodes({ snapshot, disabled, busy, select, test, sites, job, latencies = {}, cancel, compact }: Props) {
  const [query, setQuery] = useState('');
  const [order, setOrder] = useState<SortOrder>('subscription');
  const [filter, setFilter] = useState<Filter>('all');
  const [region, setRegion] = useState('');
  const [pending, setPending] = useState('');
  const search = useRef<HTMLInputElement>(null);
  useEffect(() => {
    try {
      const saved = localStorage.getItem('fly.node-sort');
      if (saved && Object.hasOwn(orders, saved)) setOrder(saved as SortOrder);
    } catch { /* Storage is optional. */ }
  }, []);

  function changeOrder(value: SortOrder) {
    setOrder(value);
    try { localStorage.setItem('fly.node-sort', value); } catch { /* Keep the in-memory choice. */ }
  }

  const proxies = snapshot?.proxies ?? {};
  const group = proxies[GROUP];
  const autoNow = proxies[AUTO]?.now;
  const measuring = job?.mode === 'latency' && !job.done && !job.stale;
  const progress = new Map(measuring ? job.results.map(result => [result.name, result.status]) : []);
  const term = query.trim().toLowerCase();
  const matches = (name: string) => label(name).toLowerCase().includes(term);
  const members = [...new Set(group?.all ?? [])].filter(name => name !== 'DIRECT');
  const subscriptionGroups = Object.entries(proxies).filter(([name,p]) => name !== GROUP && name !== AUTO && (p.all?.length ?? 0) > 0 && ['selector', 'urltest', 'fallback'].includes(p.type?.toLowerCase() ?? ''));
  const fallbacks = members.filter(name => name !== AUTO && proxies[name]?.type?.toLowerCase() === 'fallback');
  const strategies = [AUTO, ...fallbacks].filter(name => members.includes(name));
  const nodes = members.filter(name => !strategies.includes(name) && !proxies[name]?.all);
  const showAuto = compact && strategies.includes(AUTO) && matches(AUTO);
  const activeFallback = compact && group?.now && fallbacks.includes(group.now) && matches(group.now) ? group.now : undefined;
  const locations = new Map(nodes.map(name => [name, nodeRegion(name)]));
  const counts = new Map<string, number>();
  for (const { region } of locations.values()) {
    counts.set(region, (counts.get(region) ?? 0) + 1);
  }
  const selectedRegion = counts.has(region) ? region : '';
  const names = sortNodes(nodes.filter(name => {
    if (selectedRegion && locations.get(name)?.region !== selectedRegion) return false;
    if (!matches(name)) return false;
    if (filter === 'all') return true;
    const status = nodeMetric(name, proxies, latencies).status;
    return filter === status || (filter === 'failed' && status === 'timeout');
  }), order, proxies, latencies);
  const shown = compact && !term ? names.slice(0, 8) : names;
  const selectedNode = group?.now && strategies.includes(group.now) ? proxies[group.now]?.now : group?.now;
  // Keep the active node reachable when the overview shortens a large list.
  if (shown.length < names.length && selectedNode && names.includes(selectedNode) && !shown.includes(selectedNode)) {
    shown[shown.length - 1] = selectedNode;
  }

  function selection(name: string) {
    return {
      'aria-label': '选择节点：' + label(name),
      'aria-pressed': group?.now === name,
      disabled,
      onClick: async () => {
        setPending(name);
        try { await select(name); } finally { setPending(''); }
      },
    };
  }

  function indicator(name: string) {
    if (busy === 'select' && pending === name) return <LoaderCircle className="size-4 shrink-0 animate-spin text-primary"/>;
    return group?.now === name && <span className="node-tick"><Check strokeWidth={3}/></span>;
  }

  function strategy(name: string) {
    const auto = name === AUTO;
    const current = proxies[name]?.now;
    const metric = current && nodeMetric(current, proxies, latencies);
    return (
      <button className="node-choice strategy-choice" type="button" key={name} {...selection(name)}>
        <span className="node-symbol" aria-hidden="true">{auto ? <Zap fill="currentColor"/> : <ShieldCheck/>}</span>
        <span className="node-name" title={label(name)}>
          {label(name)}
          <small>{auto ? '每 5 分钟检测延迟' : name.includes('故障转移') ? '按顺序选择可用节点' : '故障转移 · 按顺序切换'}</small>
        </span>
        {current && <span className="strategy-target" title={current}>
          <span>{label(current)}</span>
          {metric && metric.status !== 'untested' && <Latency metric={metric}/>}
        </span>}
        {indicator(name)}
      </button>
    );
  }

  function choice(name: string) {
    const auto = name === AUTO;
    const metric = nodeMetric(name, proxies, latencies);
    const state = progress.get(name);
    const details = auto ? '' : checkLabel(metric);
    return (
      <button key={name} type="button" className={auto ? 'node-choice auto-choice' : 'node-choice'}
        {...selection(name)} title={label(name) + (details ? ' · ' + details : '')}
        aria-description={details || undefined}>
        <NodeName name={name} flag={locations.get(name)?.flag} details={compact ? undefined : details}/>
        {auto && <span className="auto-note">{group?.now === AUTO && autoNow ? '当前 · ' + autoNow : '根据延迟自动切换'}</span>}
        {!auto && (state === 'running' || state === 'pending'
          ? <span className="text-xs text-muted-foreground">{state === 'pending' ? '等待' : '测量中'}</span>
          : <Latency metric={metric}/>)}
        {indicator(name)}
      </button>
    );
  }

  return (
    <section className="panel nodes-panel" data-compact={!!compact} aria-label="节点列表">
      {!compact && group && <div className="node-strategies" role="group" aria-label="节点选择策略">
        {strategies.map(strategy)}
        {!fallbacks.length && <div className="node-choice strategy-choice strategy-unavailable">
          <span className="node-symbol"><ShieldCheck/></span>
          <span className="node-name">故障转移<small>当前配置未提供故障转移组</small></span>
          <span className="strategy-status">暂不可用</span>
        </div>}
      </div>}
      {!compact && subscriptionGroups.length > 0 && <div className="node-strategies" aria-label="订阅分组">
        {subscriptionGroups.map(([name, proxy]) => (
          <div className="node-choice strategy-choice" key={name}>
            <span className="node-symbol"><Server/></span>
            <span className="node-name">{name}<small>{proxy.type} · 当前 {proxy.now || '未选择'}</small></span>
            <select aria-label={'分组：' + name} value={proxy.now || ''} disabled={disabled}
              onChange={e => void select(e.target.value, name)}>
              {!proxy.all?.includes(proxy.now || '') && <option value="" disabled>选择成员</option>}
              {proxy.all?.map(member => <option key={member} value={member}>{label(member)}</option>)}
            </select>
          </div>
        ))}
      </div>}
      <div className="nodes-toolbar">
        {compact && <h2>节点列表<span className="total">{nodes.length}</span></h2>}
        <div className="node-search">
          <Search aria-hidden="true"/>
          <Input ref={search} aria-label="搜索节点" value={query} placeholder="搜索节点"
            onKeyDown={e => { if (e.key === 'Escape') setQuery(''); }}
            onChange={e => setQuery(e.target.value)}/>
          {query && <button aria-label="清空搜索" onClick={() => { setQuery(''); search.current?.focus(); }}><X/></button>}
        </div>
        <div className="node-order">
          <ArrowDownWideNarrow aria-hidden="true"/>
          <select aria-label="节点排序" value={order} onChange={e => changeOrder(e.target.value as SortOrder)}>
            {Object.entries(orders).map(([key, text]) => <option key={key} value={key}>{text}</option>)}
          </select>
          <ChevronDown aria-hidden="true"/>
        </div>
        {!compact && <Button variant="outline" onClick={sites} disabled={!group}><Globe/>测网站</Button>}
        <Button className="measure" variant={compact ? 'secondary' : 'default'}
          onClick={() => void test()} disabled={disabled || !group || (!!job && !job.done)}
          title="测试所有节点的 Google 204 响应延迟">
          {measuring ? <LoaderCircle className="animate-spin"/> : <Gauge/>}
          {measuring ? '测速中' : '测速'}
        </Button>
      </div>

      {!compact && group && (
        <div className="node-filter-rows">
          {counts.size > 1 && <div className="node-filters" role="group" aria-label="按地区筛选">
            <button aria-pressed={!selectedRegion} onClick={() => setRegion('')}>全部地区 <span>{nodes.length}</span></button>
            {[...counts].map(([area, count]) =>
              <button key={area} aria-pressed={selectedRegion === area}
                onClick={() => setRegion(area)}>{area} <span>{count}</span></button>)}
          </div>}
          <div className="node-filters" role="group" aria-label="按测速状态筛选">
            {Object.entries(filters).map(([key, text]) => (
              <button key={key} aria-pressed={filter === key} onClick={() => setFilter(key as Filter)}>{text}</button>
            ))}
            <span className="node-matches" aria-live="polite">显示 {shown.length} / {nodes.length}</span>
          </div>
        </div>
      )}
      <CheckProgress job={job} cancel={cancel}/>
      {!group ? (
        <div className="empty-state">
          <Server/><h3>{snapshot?.info.needs_subscription ? '先添加订阅' : snapshot ? '等待节点就绪' : '等待本机服务'}</h3>
          {snapshot?.info.needs_subscription && <a href="#subscriptions" className="more">前往订阅管理<ChevronRight/></a>}
        </div>
      ) : (
        <>
          <div className="node-grid">
            {showAuto && choice(AUTO)}
            {activeFallback && strategy(activeFallback)}
            {shown.map(choice)}
          </div>
          {!shown.length && !showAuto && !activeFallback && <div className="empty-state">
            <Search/><h3>没有匹配的节点</h3>
            <Button variant="ghost" size="sm" onClick={() => { setQuery(''); setFilter('all'); setRegion(''); }}>清除筛选</Button>
          </div>}
          {compact && names.length > shown.length && <a href="#nodes" className="more all-nodes">查看全部 {names.length} 个节点<ChevronRight/></a>}
          {!compact && <p className="node-caption">测速检查 Google 204 响应延迟。要确认常用网站能否访问，请点击「测网站」。</p>}
        </>
      )}
    </section>
  );
}
