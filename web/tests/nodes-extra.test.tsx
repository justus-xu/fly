import { render, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { Nodes } from '@/components/nodes';
import { AUTO, GROUP, type Snapshot } from '@/lib/types';

const fallback = '备用线路';
const names = ['香港 01', 'HK02', '🇯🇵 Fast', '东京 04', '独享 A'];
function setup(mode: 'available' | 'not-in-group' | 'invalid' | 'selected' = 'available', compact = false) {
  const select = vi.fn(async () => true);
  const test = vi.fn(async () => true);
  const snapshot: Snapshot = {
    info: {
      version: 'test', proxy_port: 7888, admin_addr: '127.0.0.1:7889', nodes: names.length,
      ready: true, needs_subscription: false, starting: false, updating: false,
    },
    proxies: {
      [GROUP]: {
        now: mode === 'selected' ? fallback : AUTO,
        all: [AUTO, 'DIRECT', ...names, ...(mode === 'not-in-group' ? [] : [fallback])],
      },
      [AUTO]: { now: names[0], type: 'URLTest', all: names },
      [fallback]: { now: names[2], type: mode === 'invalid' ? 'Selector' : 'FaLlBaCk', all: names },
      [names[0]]: { history: [{ time: '2026-01-01T08:12:00', delay: 72 }] },
      [names[1]]: { history: [{ time: '2026-01-01T08:13:00', delay: 69 }] },
      [names[2]]: { history: [{ time: '2026-01-01T08:12:00', delay: 0 }] },
    },
    routing: { rules: [], providers: [] },
  };
  const props = {
    snapshot, disabled: false, busy: null, select, test, sites: vi.fn(), cancel: async () => {},
    compact, job: null, latencies: {
      [names[1]]: { status: 'ok' as const, name: names[1], url: '', delay: 22, at: '2026-01-01T08:14:00' },
    },
  };
  return { ...render(<Nodes {...props}/>), props, user: userEvent.setup() };
}
const button = (name: string) => screen.getByRole('button', { name });

it('combines region, status, name and sorting without counting selector groups as nodes', async () => {
  const { user, props } = setup();
  expect(button('全部地区 5')).toHaveAttribute('aria-pressed', 'true');
  expect(button('日本 2')).toBeVisible();
  expect(button('其他 1')).toBeVisible();
  await user.click(button('香港 2'));
  await user.click(button('检测通过'));
  await user.selectOptions(screen.getByLabelText('节点排序'), 'latency');
  const hongKong = screen.getAllByRole('button', { name: /^选择节点：(香港|HK)/ });
  expect(hongKong.map(node => node.getAttribute('aria-label'))).toEqual(['选择节点：HK02', '选择节点：香港 01']);
  await user.type(screen.getByLabelText('搜索节点'), '02');
  expect(screen.queryByRole('button', { name: '选择节点：香港 01' })).not.toBeInTheDocument();
  expect(button('选择节点：HK02')).toHaveTextContent('22 ms');
  await user.click(button('日本 2'));
  expect(screen.getByText('没有匹配的节点')).toBeVisible();
  await user.click(button('清除筛选'));
  expect(button('全部地区 5')).toHaveAttribute('aria-pressed', 'true');
  await user.click(button('其他 1'));
  expect(button('选择节点：独享 A')).toHaveTextContent('暂无检测记录');
  await user.click(button('测速'));
  expect(props.test).toHaveBeenCalledOnce();
});

it('shows only the most recent automatic or manual check time and result per node', () => {
  setup();
  expect(button('选择节点：香港 01')).toHaveTextContent(/自动检测.*08:12/);
  expect(button('选择节点：HK02')).toHaveTextContent(/手动测速.*08:14/);
  expect(button('选择节点：HK02')).not.toHaveTextContent('08:13');
});

it('selects a fallback only once through the exact group name provided by the server', async () => {
  const { user, props } = setup();
  const group = within(screen.getByRole('group', { name: '节点选择策略' }));
  expect(group.getByText('每 5 分钟检测延迟')).toBeVisible();
  expect(screen.getAllByRole('button', { name: '选择节点：备用线路' })).toHaveLength(1);
  await user.click(group.getByRole('button', { name: '选择节点：备用线路' }));
  expect(props.select).toHaveBeenCalledExactlyOnceWith(fallback);
});

it.each(['not-in-group', 'invalid'] as const)('avoids a fake fallback choice when %s', mode => {
  setup(mode);
  expect(screen.getByText('暂不可用')).toBeVisible();
  expect(screen.queryByRole('button', { name: '选择节点：备用线路' })).not.toBeInTheDocument();
  expect(button('全部地区 5')).toBeVisible();
});

it('retains the active fallback in compact mode without cluttering the overview with filters', () => {
  setup('selected', true);
  expect(button('选择节点：备用线路')).toHaveAttribute('aria-pressed', 'true');
  expect(screen.queryByRole('group', { name: '按地区筛选' })).not.toBeInTheDocument();
});

it('selects a member of a subscription group without changing the fly main picker', async () => {
  const { user, props } = setup('not-in-group');
  await user.selectOptions(screen.getByLabelText('分组：备用线路'), 'HK02');
  expect(props.select).toHaveBeenCalledExactlyOnceWith('HK02', '备用线路');
});
