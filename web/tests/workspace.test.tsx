import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, beforeEach, expect, it, vi } from 'vitest';
import Page from '@/app/page';
import { AUTO, GROUP } from '@/lib/types';

const names = Array.from({ length: 12 }, (_, i) => '香港 ' + String(i + 1).padStart(2, '0'));
const originalTitle = document.title;

beforeEach(() => {
  let current = AUTO;
  vi.stubGlobal('fetch', vi.fn(async (path: string, options?: RequestInit) => {
    switch (path) {
      case '/api/info':
        return Response.json({
          version: 'test', proxy_port: 7888, admin_addr: '127.0.0.1:7889',
          ready: true, starting: false, updating: false, needs_subscription: false,
          current, nodes: names.length, generation: 1,
        });
      case '/api/proxies':
        return Response.json({ proxies: {
          [GROUP]: { now: current, all: [AUTO, 'DIRECT', ...names] },
          [AUTO]: { now: '香港 12' },
          '香港 12': { history: [{ delay: 42 }] },
          '香港 10': { history: [{ delay: 0 }] },
        } });
      case '/api/rules':
        return Response.json({ rules: [], providers: [] });
      case '/api/checks':
        return Response.json({ generation: 1, job: null, targets: [], latencies: {} });
      case '/api/subscription':
        return Response.json({ url: 'https://example.org/demo' });
      case '/api/select':
        if (options?.method !== 'PUT') return new Response(null, { status: 405 });
        current = JSON.parse(String(options.body)).name;
        return Response.json({ ok: true });
      default:
        throw new Error('Unexpected request ' + path);
    }
  }));
});

afterEach(() => {
  history.replaceState(null, '', location.pathname + location.search);
  document.title = originalTitle;
  vi.unstubAllGlobals();
});

it('shows the actual automatic target on the default overview and keeps it in the short list', async () => {
  render(<Page />);
  expect(await screen.findByRole('heading', { level: 1, name: '香港 12' })).toBeVisible();
  expect(screen.getByRole('link', { name: '概览', current: 'page' })).toBeVisible();
  expect(screen.getByRole('button', { name: '选择节点：自动选择', pressed: true })).toBeVisible();
  expect(screen.getByRole('button', { name: '选择节点：香港 12', pressed: false })).toBeVisible();
  expect(screen.getAllByRole('button', { name: /^选择节点：香港/ })).toHaveLength(8);
});

it('opens a nodes deep link, follows the diagnostics hash, and falls back for an unknown hash', async () => {
  const user = userEvent.setup();
  history.replaceState(null, '', '#nodes');
  render(<Page />);
  const navigation = within(screen.getByRole('navigation', { name: '主导航' }));
  expect(await screen.findByRole('heading', { level: 1, name: '代理节点' })).toBeVisible();
  expect(navigation.getByRole('link', { current: 'page' })).toHaveAccessibleName('节点');

  await user.click(navigation.getByRole('link', { name: '诊断' }));
  expect(await screen.findByRole('heading', { level: 1, name: '网络诊断' })).toBeVisible();
  expect(location.hash).toBe('#diagnostics');
  expect(navigation.getByRole('link', { current: 'page' })).toHaveAccessibleName('诊断');

  location.hash = '#unknown';
  expect(await screen.findByRole('heading', { level: 1, name: '香港 12' })).toBeVisible();
  expect(navigation.getByRole('link', { current: 'page' })).toHaveAccessibleName('概览');
});

it('searches beyond the first eight nodes and keeps the manual selection after clearing search', async () => {
  const user = userEvent.setup();
  render(<Page />);
  await screen.findByRole('heading', { level: 1, name: '香港 12' });
  const name = '选择节点：香港 11';
  expect(screen.queryByRole('button', { name })).not.toBeInTheDocument();
  await user.type(screen.getByLabelText('搜索节点'), '11');
  await user.click(screen.getByRole('button', { name }));
  expect(await screen.findByRole('heading', { level: 1, name: '香港 11' })).toBeVisible();
  await user.click(screen.getByRole('button', { name: '清空搜索' }));
  expect(screen.getByRole('button', { name, pressed: true })).toBeVisible();
  expect(screen.getByRole('button', { name: '选择节点：自动选择', pressed: false })).toBeVisible();
});

it('filters the full list by test outcome without mixing failures and untested nodes', async () => {
  const user = userEvent.setup();
  render(<Page />);
  await user.click(await screen.findByRole('link', { name: /查看全部 12 个节点/ }));
  await screen.findByRole('heading', { level: 1, name: '代理节点' });
  const choices = () => screen.getAllByRole('button', { name: /^选择节点：香港/ });
  expect(choices()).toHaveLength(12);
  await user.click(screen.getByRole('button', { name: '未通过' }));
  expect(choices()).toHaveLength(1);
  expect(choices()[0]).toHaveAccessibleName('选择节点：香港 10');
  await user.click(screen.getByRole('button', { name: '未测速' }));
  expect(choices()).toHaveLength(10);
  expect(screen.queryByRole('button', { name: '选择节点：香港 10' })).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: '检测通过' }));
  expect(choices()).toHaveLength(1);
  expect(choices()[0]).toHaveAccessibleName('选择节点：香港 12');
});

it('routes to connections without a live-data request when the server lacks support', async () => {
  history.replaceState(null, '', '#connections');
  render(<Page />);
  expect(await screen.findByText('当前版本尚未提供连接信息')).toBeVisible();
  expect(screen.getByRole('link', { name: '连接', current: 'page' })).toBeVisible();
  expect(within(screen.getByRole('navigation')).getAllByRole('link')).toHaveLength(6);
  expect(vi.mocked(fetch).mock.calls.map(([url]) => url)).not.toContain('/api/connections');
});
