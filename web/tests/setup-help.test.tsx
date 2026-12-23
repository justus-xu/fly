import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { expect, it, vi } from 'vitest';
import { SetupHelp } from '@/components/setup-help';

async function openInstructions(ready: boolean, port = 8890) {
  const user = userEvent.setup();
  render(<SetupHelp open setOpen={() => {}} port={port} ready={ready} />);
  await user.click(screen.getByText('没有 Chrome，或应用商店打不开？'));
  return user;
}

it('offers a direct download and local file import before fly is ready', async () => {
  await openInstructions(false);
  expect(screen.getByText(/本地文件/)).toBeVisible();
  expect(screen.getByRole('link', { name: /Google 中国/ }).getAttribute('href')).toMatch(/^https:\/\/www\.google\.cn\/chrome\//);
  expect(screen.queryByRole('button', { name: /复制.*命令/ })).toBeNull();
  expect(screen.getByText(/先让本机代理就绪/)).toBeVisible();
});

it('copies only the requested command with the actual proxy port, in the regular Chrome profile', async () => {
  const user = await openInstructions(true);
  await user.click(screen.getByRole('button', { name: '复制下载命令' }));
  const download = await navigator.clipboard.readText();
  expect(download).toContain('--proxy http://127.0.0.1:8890');
  expect(download).toContain('https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg');
  expect(download).toContain('--no-clobber');
  expect(download).toContain('--proto "=https"');
  await user.click(screen.getByRole('button', { name: '复制启动命令' }));
  const launch = await navigator.clipboard.readText();
  expect(launch).toContain('--proxy-server=http://127.0.0.1:8890');
  expect(launch).toContain('https://chromewebstore.google.com/detail/proxy-switcher-and-manage/onnfghpihccifgojkpnnncpagjcdbjod');
  expect(launch).not.toMatch(/user-data-dir|7889|7888/);
});

it('makes the command selectable even if clipboard access fails', async () => {
  const user = await openInstructions(true);
  vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValueOnce(new Error('denied'));
  await user.click(screen.getByRole('button', { name: '复制启动命令' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('手动复制');
  expect(screen.getByText(/--proxy-server=/)).toBeVisible();
});

it('never offers shell commands when the server port is invalid', async () => {
  await openInstructions(true, 65536);
  expect(screen.queryByRole('button', { name: /复制.*命令/ })).toBeNull();
});
