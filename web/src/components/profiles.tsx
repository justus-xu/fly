'use client';

import { useEffect, useState } from 'react';
import { Check, FileText, Globe, Pencil, Plus, RefreshCw, Trash2 } from 'lucide-react';
import { api, jsonBody, message, redact } from '@/lib/api';
import type { Info } from '@/lib/types';
import { Button } from '@/components/ui/button';
import { Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle } from '@/components/ui/dialog';
import { dateText, SubscriptionEditor, usageText } from './subscription';

type Profile = NonNullable<Info['profile']> & {
  url: string;
  download_proxy?: string;
  user_agent?: string;
  insecure_tls?: boolean;
  refresh_hours: number;
  current: boolean;
  updated?: number;
  error?: string;
  info?: NonNullable<Info['subscription']> & {
    nodes: number;
    skipped?: number;
    refresh_hint?: number;
    dns_applied?: boolean;
    groups?: number;
    rules?: number;
    providers?: number;
  };
};
type ProfileList = { profiles: Profile[]; updating: boolean };
type Action = { type: 'edit'; target: Profile | null } | { type: 'delete'; target: Profile };
const pathFor = (profile: Profile) => 'profiles/' + encodeURIComponent(profile.id);

function profileSummary(profile: Profile, info: Info) {
  const data = profile.info;
  const summary: string[] = [];
  if (profile.current && info.download_route) summary.push('最近加载方式 · ' + redact(info.download_route));
  if (typeof data?.dns_applied === 'boolean') summary.push(data.dns_applied ? 'DNS 已采用' : 'DNS 未采用');
  if (typeof data?.groups === 'number') summary.push(data.groups + ' 个分组');
  if (typeof data?.rules === 'number') summary.push(data.rules + ' 条规则');
  if (typeof data?.providers === 'number') summary.push(data.providers + ' 个规则集');
  return summary;
}

export function Profiles({ info, disabled, changed, refreshKey }: {
  info: Info; disabled: boolean; changed: () => Promise<void>; refreshKey?: number;
}) {
  const [data, setData] = useState<ProfileList>();
  const [action, setAction] = useState<Action>();
  const [revision, setRevision] = useState(0);
  const [working, setWorking] = useState('');
  const [error, setError] = useState('');
  const [readError, setReadError] = useState('');
  const [notice, setNotice] = useState('');

  // Fetch the sensitive profile list only while its management view is mounted.
  useEffect(() => {
    const controller = new AbortController();
    setReadError('');
    api<ProfileList>('profiles', { signal: controller.signal }).then(result => {
      if (!controller.signal.aborted) setData(result);
    }).catch(e => { if (!controller.signal.aborted) setReadError(message(e)); });
    return () => controller.abort();
  }, [info.profile?.id, info.generation, info.updating, revision, refreshKey]);

  // The list can observe an update started by another client before the next info poll.
  useEffect(() => {
    if (!data?.updating || info.updating || readError) return;
    const timer = setTimeout(() => setRevision(n => n + 1), 2000);
    return () => clearTimeout(timer);
  }, [data, info.updating, readError]);

  const locked = disabled || info.starting || info.updating || !!working || !!data?.updating || !data || !!readError;
  function show(next?: Action) {
    setAction(next);
    setError('');
    setNotice('');
  }
  async function commit(method: string, path: string, body?: object) {
    if (locked) return false;
    setWorking(path);
    setError('');
    setNotice('');
    try {
      const result = await api<{ message?: string }>(path, { method, ...(body && jsonBody(body)) });
      setNotice(redact(result.message || '操作已完成'));
      setAction(undefined);
      await changed();
      return true;
    } catch (e) {
      setError(message(e));
      return false;
    } finally {
      setRevision(n => n + 1);
      setWorking('');
    }
  }

  return (
    <section className="panel profile-panel">
      <div className="panel-head">
        <h2>我的订阅 {data && <span className="total">{data.profiles.length}</span>}</h2>
        <Button onClick={() => show({ type: 'edit', target: null })} disabled={locked}><Plus/>添加订阅</Button>
      </div>
      {readError && <div className="profile-feedback" role="alert">
        {readError} <Button variant="outline" size="sm" onClick={() => setRevision(n => n + 1)}>重试</Button>
      </div>}
      {!data && !readError && <p className="empty-state">正在读取订阅…</p>}
      {working && !action && <p className="profile-feedback" role="status">
        {working === 'profiles/current' ? '正在切换订阅并验证配置…' : '正在更新订阅…'} 最长可能需要约 90 秒。
      </p>}
      {!working && data?.updating && !info.updating && <p className="profile-feedback" role="status">订阅更新中，请稍候…</p>}
      {notice && <p className="profile-feedback" role="status">{notice}</p>}
      {error && !action && <p className="profile-feedback" role="alert">{error}</p>}
      {data?.profiles.map(profile => {
        const source = profile.imported ? '本地文件' : profile.host;
        const title = redact(profile.name || source);
        const usage = profile.info;
        const path = pathFor(profile);
        const summary = profileSummary(profile, info);
        const skipped = usage?.skipped ?? (profile.current ? info.skipped : undefined);
        return (
          <article className="profile-row" key={profile.id}>
            <div className="profile-source">
              <div className="profile-glyph">{profile.imported ? <FileText/> : <Globe/>}</div>
              <div>
                <h3>{title}{profile.current && <span><Check/>使用中</span>}</h3>
                <p>{title === source && !profile.imported ? '在线订阅' : source}
                  {usage && ' · ' + usage.nodes + ' 个节点'}</p>
              </div>
            </div>
            <div className="profile-usage">
              {usage && usage.total > 0 ? <>
                <strong>{usageText(usage.used)}</strong> / {usageText(usage.total)}
                <progress className="usage" aria-label={title + ' 流量使用比例'} max={usage.total} value={usage.used}/>
              </> : '未提供流量信息'}
            </div>
            <div>
              <p>到期时间　{dateText(usage?.expire)}</p>
              <p>最近更新　{dateText(profile.updated || usage?.fetched_at, true)}</p>
              {!profile.imported && typeof profile.refresh_hours === 'number' && (
                <p>自动更新　{profile.refresh_hours ? '每 ' + profile.refresh_hours + ' 小时' : '已关闭'}</p>
              )}
            </div>
            <div className="profile-actions">
              {!profile.current && <Button size="sm" variant="secondary" disabled={locked}
                onClick={() => void commit('PUT', 'profiles/current', { id: profile.id })}>使用此订阅</Button>}
              {!profile.imported && <Button size="icon-sm" variant="ghost" disabled={locked}
                aria-label={'更新 ' + title} title="更新订阅"
                onClick={() => void commit('POST', path + '/update')}>
                <RefreshCw className={working === path + '/update' ? 'animate-spin' : ''}/>
              </Button>}
              <Button size="icon-sm" variant="ghost" disabled={locked} aria-label={'编辑 ' + title} title="编辑订阅"
                onClick={() => show({ type: 'edit', target: profile })}><Pencil/></Button>
              <Button size="icon-sm" variant="ghost" disabled={locked} aria-label={'删除 ' + title} title="删除订阅"
                onClick={() => show({ type: 'delete', target: profile })}><Trash2/></Button>
            </div>
            {(summary.length > 0 || !!skipped || (!profile.imported && profile.insecure_tls)) && (
              <div className="profile-details">
                {summary.map(text => <span key={text}>{text}</span>)}
                {!!skipped && <span className="profile-caution">已跳过 {skipped} 个占位或无效节点</span>}
                {!profile.imported && profile.insecure_tls && <span className="profile-caution">下载时未验证证书</span>}
              </div>
            )}
            {profile.error && <p className="profile-feedback" role="alert">{redact(profile.error)}</p>}
          </article>
        );
      })}
      <Dialog open={!!action} onOpenChange={open => { if (!open && !working) show(); }}>
        {action?.type === 'edit' && <SubscriptionEditor busy={working ? 'save' : null} profile={action.target}
          setOpen={open => { if (!open && !working) setAction(undefined); }} saveError={error}
          save={(url, options, fields) => {
            const target = action.target;
            return commit(target ? 'PATCH' : 'POST', target ? pathFor(target) : 'profiles', {
              url, ...options, ...fields,
            });
          }}/>}
        {action?.type === 'delete' && <DialogContent showCloseButton={!working}>
          <DialogHeader>
            <DialogTitle>删除「{redact(action.target.name)}」？</DialogTitle>
            <DialogDescription>订阅和本地缓存将一起删除。{action.target.current &&
              (data?.profiles.length === 1 ? '这是最后一个订阅，删除后代理将停止。' : '删除后会切换到其他订阅。')}</DialogDescription>
          </DialogHeader>
          {error && <p role="alert" className="text-destructive">{error}</p>}
          <div className="flex justify-end gap-2">
            <Button variant="outline" disabled={!!working} onClick={() => show()}>取消</Button>
            <Button variant="destructive" disabled={locked}
              onClick={() => void commit('DELETE', pathFor(action.target))}>{working ? '正在删除…' : '确认删除'}</Button>
          </div>
        </DialogContent>}
      </Dialog>
    </section>
  );
}
