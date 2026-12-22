import { act, fireEvent, render, renderHook, screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, expect, it, vi } from 'vitest';
import { Connections } from '@/components/connections';
import type { Info } from '@/lib/types';
import { useConnections, type Flow } from '@/lib/use-connections';

const info: Info = {
  version: 'test', proxy_port: 7888, admin_addr: '127.0.0.1:7889', nodes: 2,
  ready: true, needs_subscription: false, starting: false, updating: false,
};
const stats = { upload: 10, download: 20, duration_seconds: 75 };
const flows: Flow[] = [
  { ...stats, id: 'a/b', process: 'Chrome', kind: 'browser', pid: 10,
    target: 'one.example', rule: 'Global', chain: ['香港 01'] },
  { ...stats, id: 'b', process: 'Chrome', kind: 'browser', pid: 10,
    target: 'two.example', rule: 'Local', chain: ['DIRECT'] },
  { ...stats, id: 'c', process: 'curl', kind: 'other', pid: 20,
    target: 'three.example', rule: 'Global', chain: ['香港 02'] },
];

const page = (...capabilities: string[]) => <Connections info={{ ...info, capabilities }} offline={false} />;
const button = (name: string | RegExp) => screen.getByRole('button', { name });
function mockConnections() {
  let connections = flows;
  const request = vi.fn(async (url: string, options: RequestInit = {}) => {
    if (options.method === 'DELETE') {
      connections = url === '/api/connections' ? [] :
        connections.filter(flow => '/api/connections/' + encodeURIComponent(flow.id) !== url);
      return Response.json({ ok: true });
    }
    return Response.json({ connections, upload: 30, download: 60 });
  });
  vi.stubGlobal('fetch', request);
  return request;
}

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

it('does not probe older or offline servers for connection details', () => {
  const request = mockConnections();
  const { rerender } = render(<Connections info={info} offline={false} />);
  expect(screen.getByText('当前版本尚未提供连接信息')).toBeVisible();
  rerender(<Connections info={{ ...info, capabilities: ['connections'] }} offline />);
  expect(screen.getByText('连接信息暂不可用')).toBeVisible();
  expect(request).not.toHaveBeenCalled();
});

it('pauses polling, keeps the displayed snapshot and refreshes immediately on resume', async () => {
  vi.useFakeTimers();
  const request = mockConnections();
  render(page('connections'));
  await act(async () => {});
  expect(request).toHaveBeenCalledOnce();
  fireEvent.click(button('暂停刷新'));
  await act(async () => { await vi.advanceTimersByTimeAsync(6000); });
  expect(request).toHaveBeenCalledOnce();
  expect(screen.getByText('one.example')).toBeVisible();
  fireEvent.click(button('恢复刷新'));
  await act(async () => {});
  expect(request).toHaveBeenCalledTimes(2);
  await act(async () => { await vi.advanceTimersByTimeAsync(2000); });
  expect(request).toHaveBeenCalledTimes(3);
});

it('aborts an in-flight poll and discards late process data when support disappears', async () => {
  let resolve!: (response: Response) => void;
  const request = mockConnections();
  request.mockReturnValueOnce(new Promise<Response>(finish => { resolve = finish; }));
  const { result, rerender } = renderHook(enabled => useConnections(enabled, 2000), {
    initialProps: true,
  });
  const signal = request.mock.calls[0][1]?.signal;
  rerender(false);
  expect(signal?.aborted).toBe(true);
  await act(async () => resolve(Response.json({ connections: flows, upload: 10, download: 20 })));
  expect(result.current.data).toBeUndefined();
  expect(result.current.error).toBe('');
  expect(request).toHaveBeenCalledOnce();
});

it('combines program and text filters and hides disconnect actions without permission', async () => {
  const user = userEvent.setup();
  mockConnections();
  render(page('connections'));
  await screen.findByText('one.example');
  expect(screen.queryByRole('button', { name: /断开/ })).not.toBeInTheDocument();
  await user.click(button(/^Chrome/));
  await user.type(screen.getByRole('searchbox', { name: '搜索连接' }), 'GLOBAL');
  expect(screen.getByText('one.example')).toBeVisible();
  expect(screen.queryByText('two.example')).not.toBeInTheDocument();
  expect(screen.queryByText('three.example')).not.toBeInTheDocument();
  await user.type(screen.getByRole('searchbox'), '99');
  await user.click(button('显示全部'));
  expect(screen.getAllByRole('rowheader')).toHaveLength(3);
});

it.each([
  ['断开 one.example', '/api/connections/a%2Fb', '已断开所选连接。'],
  ['全部断开', '/api/connections', '已断开全部连接，程序可能会自动重连。'],
])('requires explicit confirmation before %s, then refreshes', async (action, path, notice) => {
  const user = userEvent.setup();
  const request = mockConnections();
  const writes = () => request.mock.calls.filter(([, options]) => options?.method === 'DELETE');
  render(page('connections', 'disconnect'));
  await screen.findByText('one.example');
  await user.click(button(/^Chrome/));
  await user.click(button(action));
  const dialog = screen.getByRole('dialog');
  if (action === '全部断开') expect(dialog).toHaveTextContent('包括筛选范围外的连接');
  else expect(dialog).toHaveTextContent('Chrome 到 one.example');
  await user.click(within(dialog).getByRole('button', { name: '取消' }));
  expect(writes()).toHaveLength(0);
  await user.click(button(action));
  expect(writes()).toHaveLength(0);
  await user.click(button('确认断开'));
  expect(writes()).toEqual([[path, expect.objectContaining({ method: 'DELETE' })]]);
  expect(await screen.findByRole('status')).toHaveTextContent(notice);
  expect(screen.queryByText('one.example')).not.toBeInTheDocument();
  if (action === '全部断开') expect(screen.getByText('当前没有活跃连接')).toBeVisible();
  else expect(screen.getByText('three.example')).toBeVisible();
});

it('allows retrying a failed read and keeps a failed disconnect open without exposing URLs', async () => {
  const user = userEvent.setup();
  const request = mockConnections();
  const failure = () => new Response('操作失败 https://example.org/private-token', { status: 503 });
  request.mockResolvedValueOnce(failure());
  render(page('connections', 'disconnect'));
  expect(await screen.findByRole('alert')).toHaveTextContent('连接刷新失败');
  expect(document.body.textContent).not.toContain('private-token');
  expect(button('全部断开')).toBeDisabled();
  await user.click(button('重试'));
  await user.click(await screen.findByRole('button', { name: '断开 one.example' }));
  request.mockResolvedValueOnce(failure());
  await user.click(button('确认断开'));
  const dialog = within(screen.getByRole('dialog'));
  expect(await dialog.findByRole('alert')).toHaveTextContent('操作失败');
  expect(document.body.textContent).not.toContain('private-token');
  expect(dialog.getByRole('button', { name: '确认断开' })).toBeEnabled();
  expect(screen.queryByRole('status')).not.toBeInTheDocument();
});

it('uses the real Go snapshot totals, truncated active count, and closed recent clients', async () => {
  vi.stubGlobal('fetch', vi.fn(async () => Response.json({
    active: 301, upload_total: 1024, download_total: 2048,
    connections: [{ id: 'real', process: 'curl', browser: false, destination: 'example.com:443',
      chain: ['出口', '分组'], rule: 'Match', upload: 10, download: 20, start: new Date().toISOString() }],
    clients: [{ process: 'curl', browser: false, connections: 1, traffic: 4096, hosts: ['example.com'] },
      { process: 'Safari', browser: true, connections: 0, traffic: 1024, hosts: ['past.example'] }],
  })));
  const { result } = renderHook(() => useConnections(true, 2000));
  await act(async () => {});
  expect(result.current.data?.active).toBe(301);
  expect(result.current.data?.upload).toBe(1024);
  expect(result.current.data?.connections[0]).toMatchObject({ target: 'example.com:443', kind: 'other', chain: ['分组', '出口'] });
  expect(result.current.data?.recent_processes?.[1]).toMatchObject({ process: 'Safari', kind: 'browser', targets: ['past.example'], count: 0, bytes: 1024 });
});
