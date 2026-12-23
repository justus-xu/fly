'use client';

import { useEffect, useState } from 'react';
import {
  ChevronDown, CircleAlert, CircleCheck, CircleDashed, CircleX,
  Gauge, Globe2, LoaderCircle, Monitor, Network, Package, Play, RefreshCw, ScanLine, Square,
} from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle,
} from '@/components/ui/dialog';
import { api, message, redact } from '@/lib/api';
import type { useChecks } from '@/lib/use-checks';
import type { CheckJob, CheckResult, Info } from '@/lib/types';
import './diagnostics.css';

type Controls = ReturnType<typeof useChecks>;
type Mode = Exclude<CheckJob['mode'], 'latency'>;

interface Props {
  info?: Info;
  inline?: boolean;
  open?: boolean;
  setOpen?: (value: boolean) => void;
  disabled: boolean;
  controls: Controls;
}

const modes = [
  { id: 'sites', name: '当前节点', icon: Network },
  { id: 'browser', name: '浏览器分流', icon: Monitor },
] as const;

const statusLabels = {
  pending: '等待测试', running: '正在测试', ok: '响应正常',
  restricted: '访问受限', site_error: '网站返回错误', failed: '连接失败',
  timeout: '连接超时', canceled: '未完成',
};

export function checkTime(at?: string) {
  if (!at || !(Date.parse(at) > 0)) return '未开始';
  return new Date(at).toLocaleString('zh-CN', {
    month: 'numeric', day: 'numeric', hour: '2-digit',
    minute: '2-digit', second: '2-digit', hour12: false,
  });
}

function ResponseStatus({ result }: { result?: CheckResult }) {
  const status = result?.status;
  const Icon = status === 'running' ? LoaderCircle
    : status === 'ok' ? CircleCheck
    : status === 'restricted' || status === 'site_error' ? CircleAlert
    : status === 'failed' || status === 'timeout' ? CircleX : CircleDashed;
  const text = status ? statusLabels[status] : '尚未测试';
  return (
    <span className="check-response" data-status={status}>
      <Icon aria-hidden="true" className={status === 'running' ? 'animate-spin' : ''} />
      <span>{text}{result?.http_status ? ` · HTTP ${result.http_status}` : ''}</span>
    </span>
  );
}

function Results({ job, targets }: { job: CheckJob | null; targets: Controls['targets'] }) {
  // A previous run can have different targets from the currently loaded configuration.
  const rows = job?.results ?? targets;
  if (!rows.length) {
    return <p className="py-10 text-center text-sm text-muted-foreground">等待加载测试网站</p>;
  }

  return (
    <table className="check-results" data-stale={job?.stale} data-idle={!job}>
      <caption className="sr-only">网站可达性测试结果</caption>
      <thead>
        <tr><th>网站</th><th>测试结果</th><th>响应耗时</th><th>测试时间</th></tr>
      </thead>
      <tbody>
        {rows.map((target, index) => {
          const result = job?.results[index];
          const time = checkTime(result?.at);
          const detail = result?.message ? redact(result.message) : '';
          return (
            <tr key={target.name}>
              <th scope="row">
                <span className="check-target">
                  <span aria-hidden="true" data-site={target.name}>{target.name.slice(0, 1)}</span>
                  {target.name}
                </span>
              </th>
              <td title={detail}>
                <ResponseStatus result={result} />
                {detail && result?.status !== 'ok' && (
                  <p className="mt-1 text-xs leading-5 text-muted-foreground">{detail}</p>
                )}
              </td>
              <td>{result?.delay ? `${result.delay} ms` : '—'}</td>
              <td>{time === '未开始' ? '—' : time}</td>
            </tr>
          );
        })}
      </tbody>
    </table>
  );
}

function RunSummary({ job }: { job: CheckJob }) {
  const siteTest = job.mode !== 'latency';
  const count = `${job.completed} / ${job.results.length}`;
  return (
    <div className="check-run" role="status">
      {siteTest ? (
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-1">
          <span>
            {job.route === 'browser' ? '浏览器分流' : '固定测试节点'}
            <strong className="ml-2 font-medium text-foreground">{job.node}</strong>
          </span>
          <span>
            {checkTime(job.started_at)} 开始 · {job.done ? '已结束' : '测试中'} · 已处理 {count}
          </span>
        </div>
      ) : (
        <p>节点测速正在进行，已处理 {count}。请等待测速结束或取消后再测网站。</p>
      )}
      {job.stale && (
        <p className="mt-1 font-medium text-amber-800">订阅或规则已变更，以下结果属于旧配置，请重新测试。</p>
      )}
      {job.cancel_reason && <p className="mt-1">{redact(job.cancel_reason)}</p>}
    </div>
  );
}

interface Environment {
  checked_at: string;
  checks: { id: string; title: string; detail: string; status: 'ok' | 'info' | 'warning' | 'error'; advice?: string }[];
}
interface Doctor { findings: { check: string; title: string; detail: string; level: 'ok' | 'info' | 'warning'; advice?: string }[] }
interface VersionCheck { up_to_date: boolean; latest: string; message?: string }

const environmentStates = {
  ok: { label: '正常', Icon: CircleCheck },
  info: { label: '提示', Icon: CircleCheck },
  warning: { label: '注意', Icon: CircleAlert },
  error: { label: '异常', Icon: CircleX },
};

function diagnosticText(text: string) {
  return redact(text).replace(/\b(token|api[_-]?key|password|secret)\s*[:=]\s*\S+/gi, '$1=***');
}

// The dashboard polls /info periodically. A new info object must not cause more checks.
function useDiagnostic<T>(path: string, automatic: boolean) {
  const [revision, setRevision] = useState(0);
  const [data, setData] = useState<T>();
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(automatic);

  useEffect(() => {
    if (!automatic && revision === 0) return;
    const request = new AbortController();
    setLoading(true);
    setError('');
    setData(undefined);
    api<T>(path, { method: 'GET', signal: request.signal })
      .then(value => { if (!request.signal.aborted) setData(value); })
      .catch(e => { if (!request.signal.aborted) setError(diagnosticText(message(e))); })
      .finally(() => { if (!request.signal.aborted) setLoading(false); });
    return () => request.abort();
  }, [automatic, path, revision]);
  return { data, error, loading, run: () => setRevision(n => n + 1) };
}

function EnvironmentChecks({ doctor }: { doctor: boolean }) {
  const { data: raw, error, loading, run } = useDiagnostic<Environment | Doctor>(doctor ? 'doctor' : 'environment', true);
  const data = raw && ('findings' in raw ? {
    checked_at: '', checks: raw.findings.map(row => ({ id: row.check, status: row.level, title: row.title, detail: row.detail, advice: row.advice })),
  } : raw);
  return (
    <>
      <div className="panel-head">
        <h2><ScanLine />环境检查</h2>
        <Button variant="ghost" size="sm" disabled={loading} onClick={run}>
          <RefreshCw className={loading ? 'animate-spin' : ''} />重新检查
        </Button>
      </div>
      {loading && <p role="status">正在检查本机环境…</p>}
      {error && <p role="alert">检查失败，{error}</p>}
      {data && <>
        <p>{data.checked_at ? '上次检查 ' + checkTime(data.checked_at) + ' · ' : ''}仅查看，不修改设置</p>
        {data.checks?.length ? (
          <ul className="environment-items">
            {data.checks.map(check => {
              const { Icon, label } = environmentStates[check.status];
              return (
                <li key={check.id}>
                  <div>
                    <strong>{diagnosticText(check.title)}</strong>
                    <span data-state={check.status}><Icon size={15} aria-hidden="true" />{label}</span>
                  </div>
                  {check.detail && <p>{diagnosticText(check.detail)}</p>}
                  {check.advice && <p>{diagnosticText(check.advice)}</p>}
                </li>
              );
            })}
          </ul>
        ) : <p>服务未返回环境检查项。</p>}
      </>}
    </>
  );
}

function VersionCheckAction() {
  const { data, error, loading, run } = useDiagnostic<VersionCheck>('version/check', false);
  return (
    <div className="version-action">
      <div>
        <span>仅检查，不会安装或重启</span>
        <Button size="sm" variant="outline" disabled={loading} onClick={run}>
          {loading && <LoaderCircle className="animate-spin" />}
          {loading ? '正在检查…' : '检查更新'}
        </Button>
      </div>
      {error && <p role="alert">检查失败，{error}</p>}
      {data && <p role="status">
        <strong>{data.up_to_date ? '已是最新版本' : '有可用更新'}</strong>
        {data.latest && ' · ' + diagnosticText(data.latest)}
        {data.message && <span className="block">{diagnosticText(data.message)}</span>}
      </p>}
    </div>
  );
}

function DiagnosticDetails({ info }: { info?: Info }) {
  const fields = [
    ['当前版本', info?.version], ['提交号', info?.commit],
    ['构建时间', info?.built_at],
    ...(info?.source_dir ? [['源码目录', info.source_dir]] : []),
  ];
  return (
    <aside>
      <section className="panel diagnostic-panel" aria-label="环境检查">
        {info?.capabilities?.some(c => c === 'environment' || c === 'doctor') ? <EnvironmentChecks doctor={!!info.capabilities.includes('doctor')} /> : <>
          <div className="panel-head"><h2><ScanLine />环境检查</h2></div>
          <p>{info ? '当前服务未提供环境检查。' : '等待本机服务连接…'}</p>
        </>}
      </section>
      <section className="panel diagnostic-panel" aria-label="程序版本">
        <div className="panel-head"><h2><Package />程序版本</h2></div>
        <dl className="version-fields">
          {fields.map(([name, value]) => (
            <div key={name}>
              <dt>{name}</dt>
              <dd>{value ? <code>{diagnosticText(value)}</code> : '未提供'}</dd>
            </div>
          ))}
        </dl>
        {info && !info.source_dir ? (
          <p className="version-action">
            <a className="font-medium text-primary hover:underline" target="_blank" rel="noreferrer"
              href="https://github.com/justus-xu/fly/releases/latest">查看最新安装包</a>
            <span>下载新版，停止 fly 后重新安装。订阅和设置会保留。</span>
          </p>
        ) : info?.capabilities?.includes('version_check') ? <VersionCheckAction /> : (
          <p className="version-action">当前服务未提供在线检查。可在终端运行 <code>fly upgrade --check</code>。</p>
        )}
      </section>
    </aside>
  );
}

export function Diagnostics({ inline, open, setOpen, disabled, controls, info }: Props) {
  const { job, targets, working, error, start, cancel } = controls;
  const siteJob = job && job.mode !== 'latency' ? job : null;
  const running = !!job && !job.done;
  const [choice, setChoice] = useState<Mode>();
  const mode = choice ?? (siteJob?.mode === 'browser' ? 'browser' : 'sites');
  const explanation = mode === 'sites'
    ? '直接通过所选节点访问网站。自动选择会在测试开始时固定一个节点，不会切换你的选择。'
    : '通过本机代理端口测试浏览器的分流路径。根据当前规则，请求可能直连或使用代理节点。';

  const body = (
    <>
      <div className="check-controls">
        <div className="check-toolbar">
          <div className="check-modes" role="group" aria-label="测试方式">
            {modes.map(({ id, name, icon: Icon }) => (
              <button key={id} type="button" aria-pressed={mode === id}
                disabled={running || working} onClick={() => setChoice(id)}>
                <Icon aria-hidden="true" size={16} />{name}
              </button>
            ))}
          </div>
          {running ? (
            <Button variant="outline" disabled={working} onClick={() => void cancel()}>
              {working ? <LoaderCircle className="animate-spin" /> : <Square />}取消测试
            </Button>
          ) : (
            <Button disabled={disabled || working} onClick={() => void start(mode)}>
              {working ? <LoaderCircle className="animate-spin" /> : <Play />}
              {mode === 'sites' ? '测试当前节点网站' : '测试浏览器分流'}
            </Button>
          )}
        </div>
        <p className="mt-3">{explanation}</p>
        {error && <p role="alert" className="mt-2 text-destructive">{diagnosticText(error)}</p>}
        {job && (siteJob || running) && <RunSummary job={job} />}
      </div>
      <Results job={siteJob} targets={targets} />
      <details className="check-help">
        <summary>如何判断测试结果？<ChevronDown size={16} aria-hidden="true" /></summary>
        <p>fly 检查公开测试地址的 GET 响应头，每站最多等待 8 秒，最多同时测 8 个网站。响应正常时，登录、视频播放和地区限制仍需在浏览器中确认。</p>
        <p>HTTP 403 或 429 表示网站收到了请求，但限制了访问。连接失败或超时时，可更换节点重试。</p>
        <p>如果只有浏览器分流测试异常，请检查分流规则。如果两项测试都正常，但浏览器打不开网站，请确认 Proxy Switcher 已选中 fly，并核对代理地址和端口。</p>
      </details>
    </>
  );

  if (inline) {
    return (
      <div className="diagnostic-layout">
        <section className="panel website-checks" aria-label="网站可达性">
          <div className="panel-head check-heading">
            <h2><Globe2 />网站可达性</h2>
            <a href="#nodes" className="more"><Gauge />节点测速</a>
          </div>
          {body}
        </section>
        <DiagnosticDetails info={info} />
      </div>
    );
  }
  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="sm:max-w-3xl">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2"><Globe2 size={20} />网站可达性</DialogTitle>
          <DialogDescription>分别测试节点和浏览器分流，定位网站访问问题。</DialogDescription>
        </DialogHeader>
        <div className="website-checks check-dialog">{body}</div>
      </DialogContent>
    </Dialog>
  );
}
