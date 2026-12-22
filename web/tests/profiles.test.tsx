import { render, screen, within, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { Profiles } from '@/components/profiles';
import { Subscription } from '@/components/subscription';

const primary = { id: 'p01', name: '常用', host: 'example.org', imported: false };
const settings = {
  url: 'https://example.org/sub?key=secret-token', download_proxy: 'socks5://user:secret-pass@localhost:7890',
  refresh_hours: 6, user_agent: 'CustomClient', insecure_tls: true,
};
const profiles = [
  { ...primary, ...settings, current: true, info: {
    nodes: 24, skipped: 2, total: 0, used: 0, expire: 0, fetched_at: 0,
    rules: 10, groups: 0, dns_applied: false, refresh_hint: 8,
  } },
  { id: 'p02', name: '备用', imported: true, host: '', url: '', refresh_hours: 0, current: false },
];

async function setup(fail = false) {
  const user = userEvent.setup();
  const changed = vi.fn(async () => {});
  const write = vi.fn();
  vi.stubGlobal('fetch', async (path: string, options: RequestInit = {}) => {
    if (path === '/api/profiles' && !options.method) return Response.json({ profiles, updating: false });
    write(options.method, path, options.body && JSON.parse(String(options.body)));
    return fail ? new Response('验证失败 ' + settings.url, { status: 400 }) : Response.json({ ok: true });
  });
  render(<Profiles disabled={false} changed={changed} info={{
    profile: primary, version: 'test', proxy_port: 7888, admin_addr: '127.0.0.1:7889',
    nodes: 2, download_route: '直连', needs_subscription: false, ready: true, starting: false, updating: false,
  }} />);
  await screen.findByText('使用中');
  return { user, write, changed };
}

afterEach(() => vi.unstubAllGlobals());

it('switches with only the selected profile ID', async () => {
  const { user, write, changed } = await setup();
  await user.click(screen.getByRole('button', { name: '使用此订阅' }));
  expect(write).toHaveBeenCalledWith('PUT', '/api/profiles/current', { id: 'p02' });
  expect(changed).toHaveBeenCalledOnce();
});

it('masks credentials and preserves transport settings when renaming', async () => {
  const { user, write } = await setup();
  expect(document.body.textContent).not.toMatch(/secret-token|secret-pass/);
  await user.click(screen.getByRole('button', { name: '编辑 常用' }));
  for (const label of ['订阅地址', '备用下载代理']) {
    expect(screen.getByLabelText(label)).toHaveAttribute('type', 'password');
  }
  await user.type(screen.getByLabelText('订阅名称'), '线路');
  await user.click(screen.getByRole('button', { name: '保存修改' }));
  expect(write).toHaveBeenCalledWith('PATCH', '/api/profiles/p01', { ...settings, name: '常用线路' });
  expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
});

it('deletes only after explicit confirmation', async () => {
  const { user, write } = await setup();
  await user.click(screen.getByRole('button', { name: '删除 备用' }));
  expect(write).not.toHaveBeenCalled();
  await user.click(within(screen.getByRole('dialog')).getByRole('button', { name: '确认删除' }));
  expect(write).toHaveBeenCalledWith('DELETE', '/api/profiles/p02', undefined);
});

it('retains edits after a failed save and redacts URLs in the error', async () => {
  const { user, changed } = await setup(true);
  await user.click(screen.getByRole('button', { name: '编辑 常用' }));
  await user.type(screen.getByLabelText('订阅名称'), '线路');
  await user.click(screen.getByRole('button', { name: '保存修改' }));
  const dialog = within(screen.getByRole('dialog'));
  expect(await dialog.findByRole('alert')).toHaveTextContent('验证失败');
  expect(document.body.textContent).not.toContain('secret-token');
  expect(dialog.getByLabelText('订阅名称')).toHaveValue('常用线路');
  expect(dialog.getByRole('button', { name: '保存修改' })).toBeEnabled();
  expect(changed).not.toHaveBeenCalled();
});

it('shows only available subscription details and keeps zero counts distinct from missing data', async () => {
  await setup();
  for (const line of ['自动更新 每 6 小时', '最近加载方式 · 直连', '已跳过 2 个占位或无效节点',
    'DNS 未采用', '0 个分组', '10 条规则', '下载时未验证证书']) {
    expect(screen.getByText(line)).toBeVisible();
  }
  expect(screen.queryByText(/个规则集/)).not.toBeInTheDocument();
  expect(screen.getAllByText(/最近加载方式/)).toHaveLength(1);
});

it('edits transport settings and disables an existing certificate exception', async () => {
  const { user, write } = await setup();
  await user.click(screen.getByRole('button', { name: '编辑 常用' }));
  await user.click(screen.getByText('高级选项'));
  expect(screen.getByLabelText('接受无效证书')).toBeChecked();
  expect(screen.getByText(/服务商建议每 8 小时更新/)).toBeVisible();
  await user.click(screen.getByLabelText('接受无效证书'));
  await user.clear(screen.getByLabelText('User-Agent'));
  await user.type(screen.getByLabelText('User-Agent'), 'fly/1.0');
  await user.click(screen.getByRole('button', { name: '保存修改' }));
  expect(write).toHaveBeenCalledWith('PATCH', '/api/profiles/p01', {
    ...settings, name: primary.name, user_agent: 'fly/1.0', insecure_tls: false,
  });
});

function firstSubscription(mode: 'advertised' | 'detected' | 'legacy' | 'offline') {
  const user = userEvent.setup();
  const changed = vi.fn(async () => {});
  const setOpen = vi.fn();
  const save = vi.fn(async () => true);
  const write = vi.fn();
  const fetchMock = vi.fn(async (path: string, options: RequestInit = {}) => {
    if (path === '/api/subscription') return Response.json({ url: '' });
    if (options.method === 'POST') {
      write(path, JSON.parse(String(options.body)));
      return Response.json({ ok: true });
    }
    if (mode === 'legacy') return new Response('not found', { status: 404 });
    if (mode === 'offline') return new Response('unavailable', { status: 503 });
    return Response.json({ profiles: [], updating: false });
  });
  vi.stubGlobal('fetch', fetchMock);
  const props = {
    info: {
      version: 'test', proxy_port: 7888, admin_addr: '127.0.0.1:7889', nodes: 0,
      needs_subscription: true, ready: false, starting: false, updating: false,
      capabilities: mode === 'advertised' ? ['profiles'] : undefined,
    },
    disabled: false, busy: null, changed, setOpen, save, update: async () => true,
  };
  const view = render(<Subscription {...props} open={false}/>);
  expect(fetchMock).not.toHaveBeenCalled();
  view.rerender(<Subscription {...props} open/>);
  return { user, setOpen, save, write, changed, fetchMock };
}

it.each(['advertised', 'detected'] as const)('adds the first profile when support is %s', async mode => {
  const { user, save, write, fetchMock, changed, setOpen } = firstSubscription(mode);
  const name = await screen.findByLabelText('订阅名称');
  await waitFor(() => expect(name).toBeEnabled());
  expect(fetchMock).toHaveBeenCalledTimes(mode === 'advertised' ? 0 : 1);
  await user.type(name, '日常');
  await user.type(screen.getByLabelText('订阅地址'), 'https://example.org/feed');
  await user.clear(screen.getByLabelText('自动更新间隔（小时）'));
  await user.type(screen.getByLabelText('自动更新间隔（小时）'), '0');
  await user.click(screen.getByText('高级选项'));
  expect(screen.getByLabelText('接受无效证书')).not.toBeChecked();
  expect(screen.getByText(/订阅凭据可能泄露/)).toBeVisible();
  await user.click(screen.getByRole('button', { name: '验证并启用' }));
  expect(write).toHaveBeenCalledWith('/api/profiles', {
    name: '日常', url: 'https://example.org/feed', download_proxy: '',
    refresh_hours: 0, user_agent: '', insecure_tls: false,
  });
  expect(save).not.toHaveBeenCalled();
  expect(changed).toHaveBeenCalledOnce();
  expect(setOpen).toHaveBeenCalledWith(false);
});

it('uses the legacy save action after a 404 on initial setup', async () => {
  const { user, save, write } = firstSubscription('legacy');
  const url = await screen.findByLabelText('订阅地址');
  await waitFor(() => expect(url).toBeEnabled());
  expect(screen.queryByLabelText('订阅名称')).not.toBeInTheDocument();
  await user.type(url, 'https://example.org/sub');
  await user.click(screen.getByRole('button', { name: '保存并更新' }));
  expect(save).toHaveBeenCalledWith('https://example.org/sub', { download_proxy: '' });
  expect(write).not.toHaveBeenCalled();
});

it('retries unavailable setup instead of overwriting a subscription via the legacy action', async () => {
  const { user, fetchMock, save } = firstSubscription('offline');
  await user.click(await screen.findByRole('button', { name: '重试' }));
  expect(fetchMock).toHaveBeenCalledTimes(2);
  expect(save).not.toHaveBeenCalled();
});

it('imports the first local profile with its file content and no remote URL', async () => {
  const { user, write, changed } = firstSubscription('detected');
  const name = await screen.findByLabelText('订阅名称');
  await waitFor(() => expect(name).toBeEnabled());
  await user.type(name, '本地');
  await user.click(screen.getByRole('button', { name: '本地文件' }));
  expect(screen.queryByLabelText('User-Agent')).not.toBeInTheDocument();
  const content = 'proxies:\n- {name: test, type: http, server: example.org, port: 80}';
  await user.upload(screen.getByLabelText('订阅文件'), new File([content], 'test.yaml'));
  await screen.findByText(/已读取 test.yaml/);
  await user.click(screen.getByRole('button', { name: '验证并启用' }));
  expect(write).toHaveBeenCalledWith('/api/profiles', expect.objectContaining({ name: '本地', url: '', content }));
  expect(changed).toHaveBeenCalledOnce();
});

it('keeps the profile list between unchanged status polls and reloads on explicit refresh', async () => {
  const request = vi.fn(async () => Response.json({ profiles, updating: false }));
  vi.stubGlobal('fetch', request);
  const info = {
    profile: primary, version: 'test', proxy_port: 7888, admin_addr: '127.0.0.1:7889',
    nodes: 2, needs_subscription: false, ready: true, starting: false, updating: false, generation: 1,
  };
  const view = (key: number) => <Profiles disabled={false} info={{ ...info }} changed={async () => {}} refreshKey={key}/>;
  const { rerender } = render(view(0));
  await screen.findByText('使用中');
  rerender(view(0));
  expect(request).toHaveBeenCalledTimes(1);
  rerender(view(1));
  await waitFor(() => expect(request).toHaveBeenCalledTimes(2));
});
