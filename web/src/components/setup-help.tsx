'use client';

import { useState } from 'react';
import { ArrowUpRight, Check, ChevronDown, Copy, Info } from 'lucide-react';
import { Button } from '@/components/ui/button';
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle,
} from '@/components/ui/dialog';

const storeURL = 'https://chromewebstore.google.com/detail/proxy-switcher-and-manage/onnfghpihccifgojkpnnncpagjcdbjod';
const downloadURL = 'https://dl.google.com/chrome/mac/universal/stable/GGRO/googlechrome.dmg';
const linkStyle = 'inline-flex items-center gap-0.5 font-medium text-primary hover:underline';

interface Props {
  open: boolean;
  setOpen: (open: boolean) => void;
  port: number;
  ready: boolean;
}

function TerminalCommand({ label, command }: { label: string; command: string }) {
  const [result, setResult] = useState<'copied' | 'failed'>();
  async function copy() {
    try {
      await navigator.clipboard.writeText(command);
      setResult('copied');
    } catch {
      setResult('failed');
    }
  }
  return (
    <div className="mt-2 rounded-lg border bg-card p-2.5">
      <div className="mb-1 flex items-center justify-between">
        <strong className="text-xs font-medium">Mac 终端</strong>
        <Button variant="ghost" size="xs" onClick={copy} aria-label={'复制' + label} className="text-primary">
          {result === 'copied' ? <><Check/>已复制</> : <><Copy/>复制{label}</>}
        </Button>
      </div>
      <code className="block select-all [overflow-wrap:anywhere] text-xs leading-5 text-foreground">{command}</code>
      {result === 'failed' && <p role="alert" className="mt-1 text-destructive">请选中上方命令手动复制。</p>}
    </div>
  );
}

function FirstConnection({ port, ready }: Pick<Props, 'port' | 'ready'>) {
  // The port is the only dynamic part of the shell commands.
  const available = ready && Number.isInteger(port) && port > 0 && port <= 65535;
  const proxy = 'http://127.0.0.1:' + port;
  const download = 'curl -q -fL --proto "=https" --noproxy "" --proxy ' + proxy
    + ' --no-clobber --remove-on-error -o "$HOME/Downloads/googlechrome-fly.dmg" ' + downloadURL;
  const launch = 'open -a "Google Chrome" --args --proxy-server=' + proxy + ' ' + storeURL;

  return (
    <details className="group my-3 rounded-xl bg-accent px-3">
      <summary className="flex cursor-pointer list-none items-center justify-between gap-2 py-3 font-medium text-primary [&::-webkit-details-marker]:hidden">
        没有 Chrome，或应用商店打不开？
        <ChevronDown aria-hidden="true" className="size-4 shrink-0 group-open:rotate-180"/>
      </summary>
      <div className="space-y-3 pb-3 text-accent-foreground">
        <p>在 Mac 上，先用 Safari 打开{' '}
          <a className={linkStyle} href="https://www.google.cn/chrome/?platform=mac&standalone=1" target="_blank" rel="noreferrer">
            Google 中国下载页<ArrowUpRight size={14} aria-hidden="true"/>
          </a>。已有 Chrome 可跳过下载。</p>
        {available ? (
          <>
            <div>
              <p><strong>下载失败</strong>　先确认节点可用，再把命令粘贴到终端执行。完成后，打开「下载」中的磁盘映像，将 Chrome 拖到「应用程序」。</p>
              <TerminalCommand label="下载命令" command={download}/>
            </div>
            <div>
              <p><strong>商店打不开</strong>　保存工作，按 ⌘Q 完全退出 Chrome。执行下方命令，让本次 Chrome 通过 fly 打开商店。</p>
              <TerminalCommand label="启动命令" command={launch}/>
            </div>
            <p>在常用的个人资料中安装插件，再按 ⌘Q 退出，正常重开 Chrome 后按下表配置。临时启动参数只在本次运行中生效。</p>
          </>
        ) : (
          <p>如果下载失败或商店打不开，请先让本机代理就绪。选好节点并测试通过后，回到这里复制下载或启动命令。</p>
        )}
      </div>
    </details>
  );
}

export function SetupHelp({ open, setOpen, port, ready }: Props) {
  const settings = [
    ['Profile Name', 'fly'],
    ['Server Type', 'HTTP'],
    ['HTTP / SSL Proxy', '127.0.0.1'],
    ['两行的 Port', port],
    ['Direct 地址列表', 'localhost, 127.0.0.1'],
  ];

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader className="pr-5 text-left">
          <DialogTitle>在浏览器中使用 fly</DialogTitle>
          <DialogDescription>用 Safari 就能完成前两步。安装插件后，可以在 Chrome 里随时切换代理和直连。</DialogDescription>
        </DialogHeader>
        <ol className="min-w-0 space-y-4 text-[13px] leading-relaxed text-muted-foreground">
          <li className="flex gap-3">
            <Step index={1} />
            <div>
              <h3 className="mb-1 text-sm font-semibold text-foreground">添加订阅</h3>
              <p>填入自己的订阅链接。下载失败时，选择「本地文件」，导入已包含节点和所需规则的配置。</p>
            </div>
          </li>
          <li className="flex gap-3">
            <Step index={2} />
            <div>
              <h3 className="mb-1 text-sm font-semibold text-foreground">选择并测试节点</h3>
              <p>看到「本机代理已启动」后，选择节点，在「诊断」中测试网站。打开管理页不会改变系统代理。</p>
            </div>
          </li>
          <li className="flex gap-3">
            <Step index={3} />
            <div className="min-w-0 flex-1">
              <h3 className="mb-1 text-sm font-semibold text-foreground">连接 Chrome</h3>
              <p>
                在 Chrome 中安装{' '}
                <a className={linkStyle} href={storeURL} target="_blank" rel="noreferrer">
                  Proxy Switcher and Manager<ArrowUpRight size={14} aria-hidden="true"/>
                </a>
              </p>
              <FirstConnection port={port} ready={ready}/>
              <p>在插件中选择 Manual Proxy，按下表填写。<a className={linkStyle}
                href="https://github.com/justus-xu/fly/blob/master/docs/PROXY_SWITCHER.md"
                target="_blank" rel="noreferrer">图文教程<ArrowUpRight size={14} aria-hidden="true"/></a>
              </p>
              <dl className="my-3 space-y-1.5 rounded-xl bg-muted px-4 py-3">
                {settings.map(([key, value]) => (
                  <div key={key} className="flex flex-wrap justify-between gap-x-2">
                    <dt>{key}</dt>
                    <dd className="font-mono text-foreground">{value}</dd>
                  </div>
                ))}
              </dl>
              <p>点击 Profile Name 右侧的绿色
                <Check className="mx-0.5 inline-block size-4 text-emerald-600" aria-label="勾号" />
                保存并启用，再用 Chrome 打开目标网站验证。</p>
            </div>
          </li>
        </ol>
        <p className="flex items-start gap-2 rounded-xl bg-accent p-3 text-[13px] leading-relaxed text-accent-foreground">
          <Info className="mt-0.5 size-4 shrink-0" aria-hidden="true" />
          请使用代理端口 {port}，避免填入管理页端口。停止 fly 前，先将插件切回 Direct（直连）。
        </p>
      </DialogContent>
    </Dialog>
  );
}

function Step({ index }: { index: number }) {
  return (
    <span aria-hidden="true" className="grid size-6 shrink-0 place-items-center rounded-full bg-accent font-semibold text-primary">
      {index}
    </span>
  );
}
