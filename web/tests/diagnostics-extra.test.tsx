import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { Diagnostics } from '@/components/diagnostics';
import type { Info } from '@/lib/types';

const info: Info = {
  version: '0.3.1', commit: 'abc1234', source_dir: '~/git/fly', built_at: '2026-12-22 08:30',
  proxy_port: 7888, admin_addr: '127.0.0.1:7889', nodes: 2,
  needs_subscription: false, ready: true, starting: false, updating: false,
};
const controls = {
  targets: [], latencies: {}, working: false, error: '', job: null,
  start: async () => true, cancel: async () => {},
};
const page = (...capabilities: string[]) => (
  <Diagnostics inline info={{ ...info, capabilities }} disabled={false} controls={controls} />
);

afterEach(() => vi.unstubAllGlobals());

it('keeps website tests and node navigation available without optional endpoints', () => {
  const request = vi.fn();
  vi.stubGlobal('fetch', request);
  render(<Diagnostics inline info={info} disabled={false} controls={controls} />);
  expect(screen.getByRole('button', { name: '测试当前节点网站' })).toBeEnabled();
  expect(screen.getByRole('link', { name: '节点测速' })).toHaveAttribute('href', '#nodes');
  expect(screen.getByText('fly upgrade --check')).toBeVisible();
  expect(screen.queryByRole('button', { name: '检查更新' })).not.toBeInTheDocument();
  expect(request).not.toHaveBeenCalled();
});

it('checks the environment once on entry and again on request, never on a routine refresh', async () => {
  const user = userEvent.setup();
  const request = vi.fn(async () => Response.json({
    checked_at: '2026-12-22T08:30:00Z',
    checks: [
      { id: 'system', title: '系统代理', status: 'ok', detail: '未启用' },
      { id: 'dns', title: 'fake-IP DNS', status: 'warning', detail: '请检查 DNS 配置' },
      { id: 'vars', title: '环境变量', status: 'ok', detail: '未设置' },
      { id: 'ports', title: '端口监听', status: 'error', detail: '代理端口冲突' },
      { id: 'programs', title: '非浏览器程序', status: 'ok', detail: '未发现连接' },
    ],
  }));
  vi.stubGlobal('fetch', request);
  const { rerender } = render(page('environment', 'version_check'));
  expect(await screen.findByText('请检查 DNS 配置')).toBeVisible();
  const env = within(screen.getByRole('region', { name: '环境检查' }));
  expect(env.getAllByRole('listitem')).toHaveLength(5);
  expect(env.getByText('异常')).toBeVisible();
  expect(env.getByText('注意')).toBeVisible();
  rerender(page('environment', 'version_check'));
  expect(request).toHaveBeenCalledOnce();
  await user.click(env.getByRole('button', { name: '重新检查' }));
  expect(request).toHaveBeenCalledTimes(2);
  expect(request).toHaveBeenLastCalledWith('/api/environment', expect.objectContaining({ method: 'GET' }));
});

it('shows build metadata and checks for updates only when requested', async () => {
  const user = userEvent.setup();
  const request = vi.fn(async () => Response.json({ up_to_date: false, latest: '0.4.0' }));
  vi.stubGlobal('fetch', request);
  render(page('version_check'));
  for (const text of ['0.3.1', 'abc1234', '~/git/fly', '2026-12-22 08:30']) {
    expect(screen.getByText(text)).toBeVisible();
  }
  expect(request).not.toHaveBeenCalled();
  await user.click(screen.getByRole('button', { name: '检查更新' }));
  expect(await screen.findByRole('status')).toHaveTextContent('有可用更新 · 0.4.0');
  expect(request).toHaveBeenCalledOnce();
  expect(request).toHaveBeenCalledWith('/api/version/check', expect.objectContaining({ method: 'GET' }));
});

it('redacts failures and allows retrying a version check', async () => {
  const user = userEvent.setup();
  const request = vi.fn()
    .mockResolvedValueOnce(new Response('无法访问 https://example.org/sub/private-key token=demo-secret', { status: 500 }))
    .mockResolvedValueOnce(Response.json({ up_to_date: true, latest: info.version }));
  vi.stubGlobal('fetch', request);
  render(page('version_check'));
  const button = screen.getByRole('button', { name: '检查更新' });
  await user.click(button);
  expect(await screen.findByRole('alert')).toHaveTextContent('检查失败');
  expect(document.body.textContent).not.toMatch(/private-key|demo-secret/);
  await user.click(button);
  expect(await screen.findByRole('status')).toHaveTextContent('已是最新版本');
  expect(screen.queryByRole('alert')).not.toBeInTheDocument();
});

it('renders the real doctor endpoint, including informational findings and advice', async () => {
  const request = vi.fn(async () => Response.json({ findings: [
    { check: 'system-proxy', level: 'info', title: '系统代理指向其他程序', detail: '另一个代理', advice: '检查系统设置' },
  ] }));
  vi.stubGlobal('fetch', request);
  render(page('doctor'));
  expect(await screen.findByText('系统代理指向其他程序')).toBeVisible();
  expect(screen.getByText('检查系统设置')).toBeVisible();
  expect(request).toHaveBeenCalledWith('/api/doctor', expect.objectContaining({ method: 'GET' }));
});

it('links to Mac releases without attempting a Git update when there is no source checkout', () => {
  const request = vi.fn();
  vi.stubGlobal('fetch', request);
  const packaged = { ...info, source_dir: undefined, capabilities: ['version_check'] };
  render(<Diagnostics inline info={packaged} disabled={false} controls={controls} />);
  expect(screen.getByRole('link', { name: '查看最新安装包' })).toHaveAttribute(
    'href', 'https://github.com/justus-xu/fly/releases/latest'
  );
  expect(screen.queryByRole('button', { name: '检查更新' })).not.toBeInTheDocument();
  expect(screen.queryByText('源码目录')).not.toBeInTheDocument();
  expect(request).not.toHaveBeenCalled();
});
