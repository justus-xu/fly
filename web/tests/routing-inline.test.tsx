import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { Routing } from '@/components/routing';
import { GROUP, type RuleData, type UserRule } from '@/lib/types';

afterEach(() => vi.unstubAllGlobals());

function setup(initial: UserRule[] = [], overrides: Partial<RuleData> = {}) {
  const dirty = vi.fn<(value: boolean) => void>();
  let saved = initial;
  const writes: UserRule[][] = [];
  const changed = vi.fn(async () => {});
  const provider = '海外 / 媒体';
  vi.stubGlobal('fetch', async (url: string, options?: RequestInit) => {
    if (url.startsWith('/api/rule-providers/' + encodeURIComponent(provider) + '?')) {
      return Response.json({ items: ['+.example.org'], offset: 0, total: 1, more: false });
    }
    if (url !== '/api/routing') return new Response('Unexpected request', { status: 404 });
    if (options?.method === 'PUT') {
      saved = JSON.parse(String(options.body)).user_rules;
      writes.push(saved);
      return Response.json({ ok: true });
    }
    return Response.json({ user_rules: saved });
  });
  render(<Routing inline onDirtyChange={dirty} disabled={false} changed={changed} routing={{
    providers: [{ name: '国内', count: 1 }, { name: provider, count: 1 }],
    rules: [
      { type: 'RuleSet', payload: '国内', target: 'DIRECT' },
      { type: 'RuleSet', payload: provider, target: GROUP },
    ],
    ...overrides,
  }} />);
  return { user: userEvent.setup(), writes, changed, provider, dirty };
}

it('opens the matching provider directly from a filtered effective rule list', async () => {
  const { user, provider } = setup();
  await user.type(screen.getByLabelText('搜索生效规则'), '媒体');
  expect(screen.queryByText('国内')).not.toBeInTheDocument();
  await user.click(screen.getByRole('button', { name: provider }));
  expect(await screen.findByText('+.example.org')).toBeVisible();
  expect(screen.getByLabelText('选择规则集')).toHaveValue(provider);
});

it('keeps a draft across rule tabs and allows undo without writing', async () => {
  const { user, writes, dirty } = setup();
  await user.click(screen.getByRole('button', { name: /自定义规则/ }));
  await user.click(await screen.findByRole('button', { name: '添加规则' }));
  await user.type(screen.getByLabelText('第 1 条规则目标'), 'example.org');
  expect(dirty).toHaveBeenLastCalledWith(true);
  await user.click(screen.getByRole('button', { name: /生效规则/ }));
  await user.click(screen.getByRole('button', { name: /自定义规则/ }));
  expect(screen.getByLabelText('第 1 条规则目标')).toHaveValue('example.org');
  await user.click(screen.getByRole('button', { name: '撤销修改' }));
  expect(screen.queryByLabelText('第 1 条规则目标')).not.toBeInTheDocument();
  expect(writes).toEqual([]);
  expect(dirty).toHaveBeenLastCalledWith(false);
});

it('keeps save available after deleting the last rule and submits an empty list', async () => {
  const { user, writes, changed, dirty } = setup([{ match: 'domain', value: 'example.org', action: 'direct' }]);
  await user.click(screen.getByRole('button', { name: /自定义规则/ }));
  await user.click(await screen.findByRole('button', { name: '删除第 1 条规则' }));
  expect(writes).toEqual([]);
  await user.click(screen.getByRole('button', { name: '保存规则' }));
  expect(await screen.findByText('规则已保存并生效。')).toBeVisible();
  expect(writes).toEqual([[]]);
  expect(changed).toHaveBeenCalledTimes(1);
  expect(dirty).toHaveBeenLastCalledWith(false);
});

it('searches across type, payload, raw and displayed targets, preserving rule order', async () => {
  const { user } = setup();
  const input = screen.getByLabelText('搜索生效规则');
  await user.type(input, 'ruleset   国内 DIRECT');
  expect(screen.getByRole('button', { name: '国内' })).toBeVisible();
  expect(screen.queryByText('海外 / 媒体')).not.toBeInTheDocument();
  await user.clear(input);
  await user.type(input, 'RuleSet 媒体 所选节点');
  expect(screen.getByText('海外 / 媒体')).toBeVisible();
  expect(screen.getByRole('cell', { name: '2' })).toBeVisible();
  expect(screen.queryByText('国内')).not.toBeInTheDocument();
});

it('shows effective totals without adding user rules twice or guessing subscription settings', async () => {
  setup([{ match: 'domain', value: 'example.org', action: 'direct' }], {
    rules: [{ type: 'Domain', payload: 'example.org', target: 'DIRECT' }, { type: 'Match', payload: '', target: GROUP }],
  });
  expect(await screen.findByRole('button', { name: /自定义规则.*1/ })).toBeVisible();
  expect(screen.getByRole('button', { name: /生效规则.*2/ })).toBeVisible();
  expect(screen.getByText(/生效规则包含自定义规则和订阅或内置规则/)).toBeVisible();
  expect(screen.getByText('2 个规则集已加载')).toBeVisible();
  expect(screen.getByRole('region', { name: '订阅配置' })).toBeVisible();
  expect(screen.queryByText('本次加载')).not.toBeInTheDocument();
  expect(screen.getByText(/未获得 DNS 采用情况/)).toBeVisible();
  expect(screen.getByText(/TUN/)).toBeVisible();
});

it('links the empty-provider warning to that provider and reports only supplied config fields', async () => {
  const { user, provider } = setup([], {
    providers: [{ name: '国内', count: 2 }, { name: '海外 / 媒体', count: 0 }],
    config: { source: 'builtin', dns_applied: false, groups: 0, ignored: ['tun', 'allow-lan'] },
  });
  expect(screen.getByText('使用内置规则')).toBeVisible();
  expect(screen.getByText('未采用订阅 DNS')).toBeVisible();
  expect(screen.getByText('0 个分组')).toBeVisible();
  expect(screen.getByText('已忽略 tun、allow-lan')).toBeVisible();
  await user.click(screen.getByRole('button', { name: /2 个规则集，1 个暂无有效条目/ }));
  expect(screen.getByLabelText('选择规则集')).toHaveValue(provider);
  expect(screen.getByRole('status')).toHaveTextContent('海外 / 媒体 暂无有效条目');
});

it('separates applied DNS settings from defaults and accepts partial service reports', async () => {
  setup([], { config: { dns_applied: true, source: 'subscription' } });
  expect(await screen.findByRole('button', { name: /自定义规则.*0/ })).toBeVisible();
  expect(screen.getByText('使用订阅规则')).toBeVisible();
  expect(screen.getByText('已采用订阅 DNS')).toBeVisible();
  expect(screen.queryByText(/默认不导入/)).not.toBeInTheDocument();
  expect(screen.queryByText(/已忽略|个分组/)).not.toBeInTheDocument();
});
