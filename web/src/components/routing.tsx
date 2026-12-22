'use client';

import { useEffect, useMemo, useRef, useState } from 'react';
import {
  ArrowDown, ArrowUp, CircleAlert, CircleCheck, ChevronLeft, ChevronRight, CornerDownRight,
  ListFilter, Plus, Route, Search, ShieldCheck, Trash2,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card';
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle,
} from '@/components/ui/dialog';
import { Input } from '@/components/ui/input';
import { api, jsonBody, message } from '@/lib/api';
import { label, type RuleData, type UserRule } from '@/lib/types';
import './routing.css';

interface Props {
  routing?: RuleData;
  disabled: boolean;
  changed: () => Promise<void>;
  inline?: boolean;
  onDirtyChange?: (dirty: boolean) => void;
}
interface Page { items: string[]; offset: number; total: number; more: boolean }
interface SavedRules { user_rules: UserRule[] }
const actions = { proxy: '代理', direct: '直连', reject: '拒绝' };
const tabs = { effective: '生效规则', custom: '自定义规则', providers: '规则集内容' };
const pageSize = 100;

export function Routing({ inline = false, ...props }: Props) {
  const [open, setOpen] = useState(false);
  const [saving, setSaving] = useState(false);
  const { routing, disabled } = props;
  const providers = routing?.providers ?? [];
  const pending = providers.filter(p => !p.count).length;
  const editor = <RuleEditor {...props} inline={inline} saving={saving} setSaving={setSaving} />;

  if (inline) return <>
    <section className="panel" aria-label="分流规则">{editor}</section>
    <SubscriptionConfig config={routing?.config} />
  </>;

  return <>
    <Card className="sidebar-card">
      <CardHeader>
        <CardTitle className="flex items-center gap-2"><ShieldCheck className="size-4" />分流规则</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        <p className="text-xs leading-5 text-muted-foreground">
          {!routing ? '等待服务器连接' : providers.length
            ? `${providers.length} 个订阅规则集${pending ? `，${pending} 个暂无有效条目` : '已加载'}`
            : routing.rules.length ? '使用订阅或内置分流规则' : '添加订阅后加载分流规则'}
        </p>
        <Button size="sm" variant="outline" className="w-full" onClick={() => setOpen(true)} disabled={disabled}>
          查看 / 修改规则
        </Button>
      </CardContent>
    </Card>
    <Dialog open={open} onOpenChange={value => { if (!saving) setOpen(value); }}>
      <DialogContent className="sm:max-w-3xl" showCloseButton={!saving}>
        <DialogHeader>
          <DialogTitle>分流规则</DialogTitle>
          <DialogDescription>规则仅作用于经过 fly 的流量，按顺序执行第一条匹配的规则。</DialogDescription>
        </DialogHeader>
        {editor}
      </DialogContent>
    </Dialog>
  </>;
}

function SubscriptionConfig({ config }: { config?: RuleData['config'] }) {
  const source = config?.source === 'builtin' ? '内置规则'
    : config?.source === 'subscription' ? '订阅规则' : '';
  const ignored = config?.ignored;
  const reported = source || config?.dns_applied !== undefined || config?.groups !== undefined || !!ignored;
  return <section className="panel routing-config" aria-label="订阅配置">
    <h2><ShieldCheck />订阅配置</h2>
    {reported && <div className="rule-report">
      <strong>本次加载</strong>
      {source && <span>使用{source}</span>}
      {config?.dns_applied !== undefined && <span>{config.dns_applied ? '已采用订阅 DNS' : '未采用订阅 DNS'}</span>}
      {config?.groups !== undefined && <span>{config.groups} 个分组</span>}
      {ignored && <span>{ignored.length ? '已忽略 ' + ignored.join('、') : '没有忽略的设置'}</span>}
    </div>}
    <dl>
      <div>
        <dt>导入内容</dt>
        <dd>导入有效节点，保留支持的分流规则、规则集和子规则。订阅没有规则时使用内置分流。</dd>
      </div>
      <div>
        <dt>节点与解析</dt>
        <dd>{config?.groups === undefined ? '未获得订阅分组采用情况。' : '代理流量走所选节点。'}
          {config?.dns_applied === undefined && '未获得 DNS 采用情况。'}</dd>
      </div>
      <div>
        <dt>忽略的设置</dt>
        <dd>仅限本机访问。fly 不使用订阅指定的端口、局域网访问、TUN 或外部控制器设置。</dd>
      </div>
    </dl>
  </section>;
}

function RuleEditor({ routing, disabled, changed, inline, saving, setSaving, onDirtyChange }: Props & {
  saving: boolean; setSaving: (value: boolean) => void;
}) {
  const [tab, setTab] = useState<keyof typeof tabs>(inline ? 'effective' : 'custom');
  const [rules, setRules] = useState<UserRule[]>([]);
  const [saved, setSaved] = useState<UserRule[] | null>(null);
  const [retry, setRetry] = useState(0);
  const [error, setError] = useState('');
  const [notice, setNotice] = useState('');
  const [provider, setProvider] = useState('');
  const [query, setQuery] = useState('');
  const [shown, setShown] = useState(200);
  const added = useRef<HTMLInputElement>(null);
  const focusAdded = useRef(false);
  // The Go service iterates a map. Keep the initial selection stable across polls.
  const providers = useMemo(() => [...(routing?.providers ?? [])].sort((a, b) =>
    a.name.localeCompare(b.name, 'zh-CN', { numeric: true })
  ), [routing?.providers]);
  const current = providers.find(p => p.name === provider) ?? providers[0];
  const dirty = saved !== null && (rules.length !== saved.length || rules.some((rule, i) =>
    rule.match !== saved[i].match || rule.value !== saved[i].value || rule.action !== saved[i].action
  ));
  useEffect(() => { onDirtyChange?.(dirty); }, [dirty, onDirtyChange]);
  const empty = providers.filter(p => p.count === 0);
  const counts = {
    effective: routing?.rules.length, custom: saved ? rules.length : undefined,
    providers: routing?.providers.length,
  };
  const search = query.trim().toLowerCase();
  const matching = useMemo(() => {
    if (!search) return routing?.rules.map((_, index) => index) ?? [];
    const indices: number[] = [];
    const terms = search.split(/\s+/);
    routing?.rules.forEach((rule, index) => {
      const text = [rule.type, rule.payload || (rule.type.toLowerCase() === 'match' ? '其余全部流量' : ''),
        rule.target, targetName(rule.target)].join(' ').toLowerCase();
      if (terms.every(term => text.includes(term))) indices.push(index);
    });
    return indices;
  }, [routing?.rules, search]);

  useEffect(() => {
    const controller = new AbortController();
    setError('');
    api<SavedRules>('routing', { signal: controller.signal }).then(data => {
      if (!controller.signal.aborted) {
        setSaved(data.user_rules ?? []);
        setRules(data.user_rules ?? []);
      }
    }).catch(e => { if (!controller.signal.aborted) setError(message(e)); });
    return () => controller.abort();
  }, [retry]);

  useEffect(() => {
    if (focusAdded.current) {
      added.current?.focus();
      focusAdded.current = false;
    }
  }, [rules.length]);

  function edit(next: UserRule[]) {
    setRules(next);
    setNotice('');
    setError('');
  }
  function move(index: number, offset: number) {
    const next = rules.slice();
    [next[index], next[index + offset]] = [next[index + offset], next[index]];
    edit(next);
  }
  async function save() {
    setSaving(true);
    setError('');
    setNotice('');
    try {
      await api('routing', { method: 'PUT', ...jsonBody({ user_rules: rules }) });
      const accepted = await api<SavedRules>('routing');
      setSaved(accepted.user_rules);
      setRules(accepted.user_rules);
      setNotice('规则已保存并生效。');
      await changed();
    } catch (e) {
      setError(message(e));
    } finally {
      setSaving(false);
    }
  }
  const add = <Button size="sm" variant={tab === 'custom' && rules.length ? 'outline' : 'default'}
    disabled={saving || !saved || rules.length >= 200}
    onClick={() => {
      setTab('custom');
      focusAdded.current = true;
      edit([...rules, { match: 'domain_suffix', value: '', action: 'proxy' }]);
    }}>
    <Plus />添加规则
  </Button>;

  return <div className={inline ? 'routing routing-full' : 'routing'}>
    <div className="routing-tabs" role="group" aria-label="规则分类">
      {(Object.keys(tabs) as (keyof typeof tabs)[]).map(key =>
        <button key={key} type="button" disabled={saving} aria-pressed={key === tab} onClick={() => setTab(key)}>
          {tabs[key]}<span>{counts[key] ?? '—'}</span>
          {key === 'custom' && dirty && <i title="存在未保存的修改" />}
        </button>
      )}
    </div>

    {tab === 'effective' && <>
      <div className="routing-tools">
        <div className="routing-search">
          <Search />
          <Input type="search" aria-label="搜索生效规则" placeholder="搜索域名、规则类型或去向" value={query}
            onChange={e => { setQuery(e.target.value); setShown(200); }} />
        </div>
        <div className="rule-list-actions">
          {routing && providers.length > 0 && <button type="button" className="rule-health" data-warn={!!empty.length}
            disabled={saving} onClick={() => {
              setProvider((empty[0] ?? current).name);
              setTab('providers');
            }}>
            {empty.length ? <CircleAlert /> : <CircleCheck />}
            {empty.length ? `共 ${providers.length} 个规则集，${empty.length} 个暂无有效条目`
              : `${providers.length} 个规则集已加载`}
            <ChevronRight />
          </button>}
          {add}
        </div>
      </div>
      {routing && matching.length > 0 ? <div className="routing-scroll">
        <table>
          <thead><tr><th>顺序</th><th>规则类型</th><th>匹配目标</th><th>去向</th></tr></thead>
          <tbody>{matching.slice(0, shown).map(index => {
            const { type, payload, target } = routing.rules[index];
            return <tr key={index}>
              <td>{index + 1}</td>
              <td><code>{type}</code></td>
              <td>{type.toLowerCase() === 'ruleset' && providers.some(p => p.name === payload)
                ? <button className="routing-link" onClick={() => { setProvider(payload); setTab('providers'); }}>
                    {payload}<ChevronRight />
                  </button>
                : payload || (type.toLowerCase() === 'match' ? '其余全部流量' : '—')}</td>
              <td><span className="routing-target" data-target={target}>{targetName(target)}</span></td>
            </tr>;
          })}</tbody>
        </table>
        {matching.length > shown &&
          <Button className="m-3" variant="outline" size="sm" onClick={() => setShown(n => n + 200)}>再显示 200 条</Button>}
      </div> : <div className="routing-blank">
        <ListFilter />
        <strong>{!routing ? '正在读取规则…' : search ? '没有匹配规则' : '暂无生效规则'}</strong>
        {search ? <Button size="sm" variant="outline" onClick={() => setQuery('')}>清空搜索</Button>
          : routing && <p>订阅加载后，你可以在这里查看生效的分流规则。</p>}
      </div>}
      <p className="routing-foot">
        {search && `匹配 ${matching.length} 条。 `}生效规则包含自定义规则和订阅或内置规则。
        {providers.length > 0 && '规则集按引用计数，点击名称查看条目。'}
      </p>
    </>}

    {tab === 'custom' && <>
      {!saved && !error && <p className="routing-foot">正在读取规则…</p>}
      {error && <div className="routing-feedback text-destructive" role="alert">
        {error}{!saved && <Button size="sm" variant="outline" onClick={() => setRetry(n => n + 1)}>重试</Button>}
      </div>}
      {notice && <p className="routing-feedback text-emerald-700" role="status">{notice}</p>}
      {saved && <>
        {rules.length ? <>
          <div className="routing-tools">
            <p>按顺序执行第一条匹配规则。自定义规则优先，更新订阅后保留。</p>
            {add}
          </div>
          <div className="routing-scroll">
            <div className="routing-edit routing-labels" aria-hidden>
              <span>顺序</span><span>匹配方式</span><span>匹配目标</span><span>去向</span><span>操作</span>
            </div>
            {rules.map((rule, index) => {
              const update = (patch: Partial<UserRule>) =>
                edit(rules.map((r, i) => i === index ? { ...r, ...patch } : r));
              const name = `第 ${index + 1} 条规则`;
              return <div className="routing-edit" key={index}>
                <span>{index + 1}</span>
                <select aria-label={name + '类型'} value={rule.match} disabled={saving}
                  onChange={e => update({ match: e.target.value as UserRule['match'] })}>
                  <option value="domain_suffix">域名及子域名</option>
                  <option value="domain">仅此域名</option>
                  <option value="ip_cidr">IP 网段</option>
                </select>
                <Input ref={index === rules.length - 1 ? added : undefined} aria-label={name + '目标'}
                  value={rule.value} placeholder={rule.match === 'ip_cidr' ? '192.168.1.0/24' : 'example.org'}
                  disabled={saving} onChange={e => update({ value: e.target.value })} />
                <select aria-label={name + '动作'} value={rule.action} disabled={saving}
                  onChange={e => update({ action: e.target.value as UserRule['action'] })}>
                  <option value="proxy">代理</option><option value="direct">直连</option><option value="reject">拒绝</option>
                </select>
                <div className="flex">
                  <Button size="icon-sm" variant="ghost" aria-label={'上移' + name}
                    disabled={saving || index === 0} onClick={() => move(index, -1)}><ArrowUp /></Button>
                  <Button size="icon-sm" variant="ghost" aria-label={'下移' + name}
                    disabled={saving || index === rules.length - 1} onClick={() => move(index, 1)}><ArrowDown /></Button>
                  <Button size="icon-sm" variant="ghost" aria-label={'删除' + name} disabled={saving}
                    onClick={() => edit(rules.filter((_, i) => i !== index))}><Trash2 /></Button>
                </div>
              </div>;
            })}
          </div>
        </> : <div className="routing-blank">
          <Route />
          <strong>还没有自定义规则</strong>
          <p>你可以让指定域名或 IP 网段始终直连、走代理或拒绝连接。</p>
          {add}
        </div>}
        {(rules.length > 0 || dirty) && <div className="routing-tools">
          <p>{dirty ? '修改尚未保存' : '最多添加 200 条规则'} · {rules.length} / 200</p>
          <div className="flex items-center gap-2">
            {dirty && <Button size="sm" variant="ghost" disabled={saving} onClick={() => edit(saved)}>撤销修改</Button>}
            <Button size="sm" disabled={saving || disabled || !dirty} onClick={() => void save()}>
              {saving ? '保存中…' : '保存规则'}
            </Button>
          </div>
        </div>}
        <MatchTest disabled={saving || disabled} key={JSON.stringify(saved)} />
      </>}
    </>}

    {tab === 'providers' && (current
      ? <>
        {empty.length > 0 && <div className="rule-warning" role="status">
          <CircleAlert /><p>{empty.map(p => p.name).join('、')} 暂无有效条目。请更新订阅后再查看。</p>
        </div>}
        <ProviderBrowser key={current.name} name={current.name} providers={providers} choose={setProvider} />
      </>
      : <div className="routing-blank"><ListFilter /><strong>{routing ? '此订阅没有规则集' : '正在读取规则集…'}</strong></div>)}
  </div>;
}

function targetName(target: string) {
  return target === 'REJECT' ? '拒绝' : label(target);
}

function MatchTest({ disabled }: { disabled: boolean }) {
  const [host, setHost] = useState('');
  const [explanation, setExplanation] = useState('');
  const [checking, setChecking] = useState(false);
  async function check() {
    setChecking(true);
    try {
      const data = await api<SavedRules & { matched_index: number }>(`routing?host=${encodeURIComponent(host.trim())}`);
      const rule = data.user_rules[data.matched_index];
      setExplanation(rule
        ? `命中已保存的第 ${data.matched_index + 1} 条用户规则 → ${actions[rule.action]}`
        : '未命中用户规则，将继续匹配订阅或内置规则。域名是否匹配 IP 网段取决于 DNS，请用浏览器分流测试确认。');
    } catch (e) {
      setExplanation(message(e));
    } finally {
      setChecking(false);
    }
  }
  return <form className="routing-check" onSubmit={event => { event.preventDefault(); void check(); }}>
    <div className="routing-tools">
      <label htmlFor="rule-host"><CornerDownRight />检查已保存的用户规则</label>
      <div className="flex gap-2">
        <Input id="rule-host" placeholder="输入域名、IP 或网址" disabled={checking} value={host}
          onChange={e => { setHost(e.target.value); setExplanation(''); }} />
        <Button variant="outline" disabled={checking || disabled || !host.trim()} type="submit">检查</Button>
      </div>
    </div>
    {explanation && <p className="routing-foot" role="status">{explanation}</p>}
  </form>;
}

function ProviderBrowser({ name, providers, choose }: {
  name: string; providers: RuleData['providers']; choose: (name: string) => void;
}) {
  const [query, setQuery] = useState('');
  const [search, setSearch] = useState({ term: '', offset: 0 });
  const [page, setPage] = useState<Page | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    const controller = new AbortController();
    setPage(null);
    setError('');
    const params = new URLSearchParams({ q: search.term, offset: String(search.offset), limit: String(pageSize) });
    api<Page>(`rule-providers/${encodeURIComponent(name)}?${params}`, { signal: controller.signal })
      .then(data => { if (!controller.signal.aborted) setPage(data); })
      .catch(e => { if (!controller.signal.aborted) setError(message(e)); });
    return () => controller.abort();
  }, [name, search]);
  return <>
    <div className="routing-tools">
      <select aria-label="选择规则集" value={name} onChange={e => choose(e.target.value)}>
        {providers.map(p => <option key={p.name} value={p.name}>{p.name} · {p.count} 条</option>)}
      </select>
      <form className="flex gap-2" onSubmit={event => {
        event.preventDefault();
        setSearch({ term: query.trim(), offset: 0 });
      }}>
        <Input type="search" aria-label="搜索规则集内容" placeholder="搜索域名或 IP" value={query}
          onChange={e => setQuery(e.target.value)} />
        <Button variant="outline" type="submit"><Search />搜索</Button>
      </form>
    </div>
    {error && <p role="alert" className="routing-feedback text-destructive">{error}</p>}
    {!page && !error && <p className="routing-foot">正在读取规则资源…</p>}
    {page && <>
      {page.items.length ? <ol className="routing-scroll" start={page.offset + 1}>
        {page.items.map((item, index) => <li key={index}><code>{item}</code></li>)}
      </ol> : <div className="routing-blank"><ListFilter /><strong>没有匹配条目</strong></div>}
      <div className="routing-tools">
        <p>{page.total > 0 && `${page.offset + 1}–${page.offset + page.items.length} / `}共 {page.total} 条</p>
        <div className="flex gap-2">
          <Button size="sm" variant="outline" disabled={!page.offset}
            onClick={() => setSearch({ ...search, offset: Math.max(0, page.offset - pageSize) })}>
            <ChevronLeft />上一页
          </Button>
          <Button size="sm" variant="outline" disabled={!page.more}
            onClick={() => setSearch({ ...search, offset: page.offset + pageSize })}>
            下一页<ChevronRight />
          </Button>
        </div>
      </div>
    </>}
  </>;
}
