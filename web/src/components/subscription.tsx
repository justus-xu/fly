'use client';

import { useEffect, useRef, useState } from 'react';
import { ChevronRight, Eye, EyeOff, FileUp, Layers3, Link2, LoaderCircle, Pencil, RefreshCw } from 'lucide-react';
import { Button } from '@/components/ui/button';
import { Input } from '@/components/ui/input';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { api, jsonBody, message, redact } from '@/lib/api';
import type { Info, SubscriptionOptions } from '@/lib/types';
import './subscription.css';

interface Props {
  info?: Info;
  disabled: boolean;
  busy: string | null;
  open: boolean;
  setOpen: (open: boolean) => void;
  save: (url: string, options?: SubscriptionOptions) => Promise<boolean>;
  update: () => Promise<boolean>;
  changed?: () => Promise<void>;
  compact?: boolean;
  saveError?: string;
}
interface Source { url: string; download_proxy?: string; imported?: boolean }

function sourceName(data: Source) {
  if (data.imported) return '本地文件';
  try { return new URL(data.url).hostname; } catch { return '尚未设置'; }
}
export function usageText(bytes: number) {
  return (bytes / 1073741824).toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + ' GB';
}
export function dateText(timestamp?: number, time = false) {
  if (!timestamp || timestamp <= 0) return '未提供';
  return new Date(timestamp * 1000).toLocaleString('zh-CN', {
    year: time ? undefined : 'numeric', month: '2-digit', day: '2-digit',
    ...(time && { hour: '2-digit', minute: '2-digit', hour12: false }),
  });
}

export function Subscription(props: Props) {
  const { info, disabled, busy, open, setOpen, update, compact } = props;
  const [source, setSource] = useState('');
  const [updated, setUpdated] = useState(false);
  const [creating, setCreating] = useState(false);
  const data = info?.subscription;
  const usage = data && data.total > 0 ? data.used / data.total * 100 : null;
  const fresh = info?.needs_subscription;
  const loading = busy === 'update' || info?.updating;
  const locked = disabled || !info || info.starting || loading;

  useEffect(() => {
    if (!info || info.profile || fresh) return;
    const controller = new AbortController();
    api<Source>('subscription', { signal: controller.signal }).then(result => {
      if (!controller.signal.aborted) setSource(sourceName(result));
    }).catch(() => { if (!controller.signal.aborted) setSource('读取失败'); });
    return () => controller.abort();
  }, [data?.fetched_at, info?.imported, info?.generation, fresh, info?.profile?.id]);

  useEffect(() => {
    if (!updated) return;
    const timer = setTimeout(() => setUpdated(false), 3000);
    return () => clearTimeout(timer);
  }, [updated]);

  async function refresh() {
    if (info?.imported) return setOpen(true);
    setUpdated(false);
    if (await update()) setUpdated(true);
  }

  const actions = (
    <div className="sub-actions">
      <Button variant={compact ? 'outline' : 'default'} disabled={locked} onClick={refresh}>
        <RefreshCw className={loading ? 'animate-spin' : ''}/>
        {loading ? '更新中…' : info?.imported ? '重新导入文件' : updated ? '已请求更新' : '更新订阅'}
      </Button>
      <Button variant="outline" disabled={locked} onClick={() => setOpen(true)}
        aria-label={info?.imported ? '更换订阅来源' : '修改订阅地址'}>
        <Pencil/>{compact ? '编辑' : info?.imported ? '更换订阅来源' : '修改订阅地址'}
      </Button>
    </div>
  );

  return (
    <>
      {fresh ? !compact && (
        <section className="panel empty-state">
          <Layers3/><h2>暂无订阅</h2>
          <p>从服务商获取 Clash / Mihomo 链接，或准备好订阅文件。</p>
          <Button disabled={disabled} onClick={() => setOpen(true)}><Link2/>添加订阅</Button>
        </section>
      ) : (
        <section className="panel subscription-panel" data-compact={!!compact}>
          <div className="panel-head">
            <h2><Layers3/>{compact ? '订阅信息' : source || '正在读取订阅…'}</h2>
            {compact ? <a href="#subscriptions" className="more">管理<ChevronRight/></a> : actions}
          </div>
          <div className="sub-overview">
            <div className="sub-usage">
              <div className="sub-meta">
                <span>{compact ? redact(info?.profile?.name || source || '—') : '已用流量'}</span>
                {usage !== null && <b>{usage.toFixed(1).replace(/\.0$/, '')}%</b>}
              </div>
              {data && usage !== null ? (
                <>
                  <progress className="usage" aria-label="订阅流量使用比例" max={100} value={Math.min(usage, 100)}/>
                  <div className="usage-amount"><strong>{usageText(data.used)}</strong> / {usageText(data.total)}</div>
                </>
              ) : <p className="no-usage">订阅未提供流量信息</p>}
            </div>
            <dl className="sub-record">
              <div><dt>到期时间</dt><dd>{dateText(data?.expire)}</dd></div>
              <div><dt>最近更新</dt><dd>{dateText(data?.fetched_at, true)}</dd></div>
              {info?.download_route && (
                <div><dt>最近加载方式</dt><dd>{redact(info.download_route)}</dd></div>
              )}
              {!compact && <div><dt>节点数量</dt><dd>{info?.nodes ?? '—'}</dd></div>}
            </dl>
          </div>
          {!!info?.skipped && <p className="text-xs text-amber-700">已跳过 {info.skipped} 个占位或无效节点。</p>}
          {compact ? actions : <p className="sub-hint">
            {info?.imported ? '本地文件不会自动更新，重新导入文件即可替换节点。'
              : '仅显示订阅域名。更换来源时会先验证新订阅，验证失败将保留当前配置。'}
          </p>}
        </section>
      )}
      <Dialog open={open} onOpenChange={value => { if (busy !== 'save' && !creating) setOpen(value); }}>
        {open && (fresh && !info?.profile
          ? <FirstSubscription {...props} creating={creating} setCreating={setCreating}/>
          : <SubscriptionEditor {...props} setSource={setSource}/>)}
      </Dialog>
    </>
  );
}

// Some versions support profiles but omit info.profile until the first successful import.
// Only probe when the user opens the first-subscription dialog.
function FirstSubscription(props: Props & { creating: boolean; setCreating: (saving: boolean) => void }) {
  const { info, changed, creating, setCreating } = props;
  const [support, setSupport] = useState<'checking' | 'legacy' | 'profiles' | 'failed'>(
    info?.capabilities?.includes('profiles') ? 'profiles' : 'checking',
  );
  const [error, setError] = useState('');

  useEffect(() => {
    if (support !== 'checking') return;
    const controller = new AbortController();
    async function probe() {
      try {
        const response = await fetch('/api/profiles', { cache: 'no-store', signal: controller.signal });
        if (response.status !== 404 && !response.ok) throw new Error();
        const list = response.ok ? await response.json() : null;
        if (!controller.signal.aborted) setSupport(Array.isArray(list?.profiles) ? 'profiles' : 'legacy');
      } catch {
        if (!controller.signal.aborted) setSupport('failed');
      }
    }
    void probe();
    return () => controller.abort();
  }, [support]);

  if (support === 'legacy') return <SubscriptionEditor {...props}/>;
  if (support !== 'profiles') return (
    <DialogContent>
      <DialogHeader>
        <DialogTitle>添加订阅</DialogTitle>
        <DialogDescription>{support === 'checking' ? '正在读取订阅设置…' : '读取订阅设置失败，请重试。'}</DialogDescription>
      </DialogHeader>
      {support === 'failed' && <Button onClick={() => setSupport('checking')}>重试</Button>}
    </DialogContent>
  );
  return (
    <SubscriptionEditor profile={null} busy={creating ? 'save' : null} setOpen={props.setOpen} saveError={error}
      save={async (url, options, fields) => {
        setCreating(true);
        setError('');
        try {
          await api('profiles', { method: 'POST', ...jsonBody({ url, ...options, ...fields }) });
          await changed?.();
          return true;
        } catch (e) {
          setError(message(e));
          return false;
        } finally {
          setCreating(false);
        }
      }}/>
  );
}

interface ProfileFields {
  name: string;
  refresh_hours: number;
  user_agent?: string;
  insecure_tls?: boolean;
}

interface EditorProps extends Pick<Props, 'info' | 'busy' | 'setOpen' | 'saveError'> {
  setSource?: (source: string) => void;
  // undefined uses the legacy current-subscription endpoint; null is a new profile.
  profile?: (Source & ProfileFields & { info?: { refresh_hint?: number } }) | null;
  save: (url: string, options: SubscriptionOptions, fields?: ProfileFields) => Promise<boolean>;
}

export function SubscriptionEditor({ info, busy, save, setOpen, setSource, saveError, profile }: EditorProps) {
  const [name, setName] = useState(profile?.name ?? '');
  const [hours, setHours] = useState(String(profile?.refresh_hours ?? 24));
  const [userAgent, setUserAgent] = useState(profile?.user_agent ?? '');
  const [insecureTLS, setInsecureTLS] = useState(profile?.insecure_tls ?? false);
  const [url, setURL] = useState('');
  const [mode, setMode] = useState<'url' | 'file'>('url');
  const advanced = profile !== undefined && mode === 'url';
  const [downloadProxy, setDownloadProxy] = useState('');
  const [file, setFile] = useState<{ name: string; content: string } | null>(null);
  const [loading, setLoading] = useState(true);
  const [loadError, setLoadError] = useState('');
  const [validation, setValidation] = useState('');
  const [visible, setVisible] = useState(false);
  const readRevision = useRef(0);
  const saving = busy === 'save';
  const locked = loading || !!loadError || saving;

  useEffect(() => {
    if (profile !== undefined) {
      setURL(profile?.url || '');
      setDownloadProxy(profile?.download_proxy || '');
      setMode(profile?.imported ? 'file' : 'url');
      setLoading(false);
      return;
    }
    const controller = new AbortController();
    api<Source>('subscription', { signal: controller.signal }).then(data => {
      if (controller.signal.aborted) return;
      setURL(data.url || '');
      setDownloadProxy(data.download_proxy || '');
      setMode(data.imported ? 'file' : 'url');
    }).catch(() => {
      if (!controller.signal.aborted) setLoadError('读取订阅失败，请关闭后重试。');
    }).finally(() => { if (!controller.signal.aborted) setLoading(false); });
    return () => controller.abort();
  }, [profile]);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    if (locked) return;
    if (mode === 'url') {
      try {
        const parsed = new URL(url.trim());
        if (!['http:', 'https:'].includes(parsed.protocol) || !parsed.hostname) throw new Error();
      } catch {
        setValidation('请输入有效的 http 或 https 订阅地址。');
        return;
      }
    } else if (!file && !profile?.imported) {
      setValidation('请先选择订阅文件。');
      return;
    }
    if (downloadProxy.trim()) {
      try {
        const parsed = new URL(downloadProxy.trim());
        if (!['http:', 'https:', 'socks5:', 'socks5h:'].includes(parsed.protocol) || !parsed.hostname || !parsed.port) {
          throw new Error();
        }
      } catch {
        setValidation('备用代理须是含端口的 http(s):// 或 socks5:// 地址。');
        return;
      }
    }
    if (advanced && new TextEncoder().encode(userAgent.trim()).length > 256) {
      setValidation('User-Agent 最多 256 字节，请在高级选项中修改。');
      return;
    }
    setValidation('');
    const nextURL = mode === 'url' ? url.trim() : '';
    const options = {
      download_proxy: downloadProxy.trim(),
      ...(mode === 'file' && file ? { content: file.content } : {}),
    };
    const accepted = profile === undefined ? await save(nextURL, options)
      : await save(nextURL, options, {
        name: name.trim(), refresh_hours: Number(hours),
        user_agent: userAgent.trim(), insecure_tls: insecureTLS,
      });
    if (accepted) {
      setSource?.(sourceName({ url: nextURL, imported: mode === 'file' }));
      setOpen(false);
    }
  }

  function readFile(selected?: File) {
    const revision = ++readRevision.current;
    setFile(null);
    setValidation('');
    if (!selected) return;
    if (selected.size > 8 * 1024 * 1024) {
      setValidation('文件超过 8 MiB，请选择精简后的订阅。');
      return;
    }
    const reader = new FileReader();
    reader.onload = () => {
      if (revision === readRevision.current) setFile({ name: selected.name, content: String(reader.result || '') });
    };
    reader.onerror = () => {
      if (revision === readRevision.current) setValidation('文件读取失败，请重新选择。');
    };
    reader.readAsText(selected);
  }

  return (
    <DialogContent showCloseButton={!saving} className="sub-dialog">
      <DialogHeader>
        <DialogTitle>{profile ? '编辑订阅' : profile === null || info?.needs_subscription ? '添加订阅' : info?.imported ? '更换订阅' : '修改订阅地址'}</DialogTitle>
        <DialogDescription>{profile
          ? '修改订阅来源时会重新验证，失败时保留原配置。'
          : '支持 Clash / Mihomo 订阅。验证通过后才启用，失败时保留原配置。'}</DialogDescription>
      </DialogHeader>
      <form onSubmit={submit} className="space-y-5">
        {profile !== undefined && <div>
          <label htmlFor="profile-name">订阅名称</label>
          <Input id="profile-name" value={name} maxLength={64} disabled={locked}
            onChange={e => setName(e.target.value)} placeholder="留空时使用来源名称"/>
        </div>}
        <div className="sub-modes">
          <button type="button" aria-pressed={mode === 'url'} disabled={locked || !!profile?.imported}
            onClick={() => { setMode('url'); setValidation(''); }}><Link2/>在线链接</button>
          <button type="button" aria-pressed={mode === 'file'} disabled={locked}
            onClick={() => { setMode('file'); setValidation(''); setVisible(false); }}><FileUp/>本地文件</button>
        </div>
        {mode === 'url' ? (
          <div>
            <label htmlFor="subscription-url">订阅地址</label>
            <div className="relative">
              <Input id="subscription-url" type={visible ? 'text' : 'password'} autoComplete="off" spellCheck={false}
                value={url} onChange={e => setURL(e.target.value)} placeholder="https://…" disabled={locked} className="pr-10"/>
              <Button type="button" size="icon-sm" variant="ghost" aria-label={visible ? '隐藏订阅地址' : '显示订阅地址'}
                className="absolute right-1 top-0.5" onClick={() => setVisible(v => !v)}>{visible ? <EyeOff/> : <Eye/>}</Button>
            </div>
            <p>订阅链接含有账户凭据，请勿公开分享或截图。</p>
          </div>
        ) : (
          <div>
            <label htmlFor="subscription-file">订阅文件</label>
            <Input id="subscription-file" type="file" accept=".yaml,.yml,.txt,.conf"
              disabled={locked} onChange={e => readFile(e.target.files?.[0])}/>
            <p>{file ? '已读取 ' + file.name : profile?.imported ? '未选择新文件时保留已有文件。' : '支持 YAML 或文本文件，最多 8 MiB。'} 更新节点需要重新导入文件。</p>
          </div>
        )}
        {advanced && <div>
          <label htmlFor="refresh-hours">自动更新间隔（小时）</label>
          <Input id="refresh-hours" type="number" min={0} max={8760} step={1} required value={hours}
            disabled={locked} onChange={e => setHours(e.target.value)}/>
          <p>填 0 关闭自动更新，最长 8760 小时。{profile?.info?.refresh_hint
            ? '服务商建议每 ' + profile.info.refresh_hint + ' 小时更新。' : ''}</p>
        </div>}
        <details>
          <summary>{advanced
            ? <>高级选项<span className="sub-advanced-note">{insecureTLS ? '已接受无效证书' : '备用代理 · User-Agent · 证书'}</span></>
            : '下载打不开？设置备用下载代理'}</summary>
          <label htmlFor="download-proxy">备用下载代理</label>
          <Input id="download-proxy" type="password" autoComplete="off" placeholder="http://127.0.0.1:7890（可留空）"
            value={downloadProxy} onChange={e => setDownloadProxy(e.target.value)} disabled={locked}/>
          <p>直连失败后会尝试此代理，再尝试 fly 当前节点。也可以先下载订阅文件再导入。</p>
          {advanced && <>
            <label htmlFor="profile-user-agent">User-Agent</label>
            <Input id="profile-user-agent" autoComplete="off" spellCheck={false} maxLength={256}
              placeholder="留空使用 fly 默认值" value={userAgent} onChange={e => setUserAgent(e.target.value)}
              disabled={locked}/>
            <label className="sub-tls" htmlFor="profile-insecure">
              <input id="profile-insecure" type="checkbox" checked={insecureTLS} disabled={locked}
                onChange={e => setInsecureTLS(e.target.checked)} aria-describedby="profile-tls-risk"/>
              接受无效证书
            </label>
            <p id="profile-tls-risk">仅影响这个订阅的下载。开启后无法核实服务器身份，订阅凭据可能泄露，内容也可能被篡改。</p>
          </>}
        </details>
        {loading && <p>正在读取…</p>}
        {saving && <p role="status">正在验证订阅，最长可能需要约 90 秒。</p>}
        {(loadError || validation || saveError) && <p role="alert">{loadError || validation || saveError}</p>}
        <div className="flex justify-end gap-2">
          <Button variant="outline" type="button" disabled={saving} onClick={() => setOpen(false)}>取消</Button>
          <Button type="submit" disabled={locked}>
            {saving && <LoaderCircle className="animate-spin"/>}
            {saving ? '验证中，请稍候…' : profile ? '保存修改' : profile === null ? '验证并启用' : mode === 'file' ? '验证并导入' : '保存并更新'}
          </Button>
        </div>
      </form>
    </DialogContent>
  );
}
