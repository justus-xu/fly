'use client';

import { ArrowUpRight, Check, Info } from 'lucide-react';
import {
  Dialog, DialogContent, DialogDescription, DialogHeader, DialogTitle,
} from '@/components/ui/dialog';

interface Props {
  open: boolean;
  setOpen: (open: boolean) => void;
  port: number;
}

export function SetupHelp({ open, setOpen, port }: Props) {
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
          <DialogDescription>fly 在本机运行，通过 Proxy Switcher 接收浏览器请求。</DialogDescription>
        </DialogHeader>
        <ol className="space-y-5 text-[13px] leading-relaxed text-muted-foreground">
          <li className="flex gap-3">
            <Step index={1} />
            <div>
              <h3 className="mb-1 text-sm font-semibold text-foreground">添加订阅</h3>
              <p>点击「添加订阅」，粘贴订阅链接并保存，或导入本地文件。等节点列表加载完成后再配置插件。</p>
            </div>
          </li>
          <li className="flex gap-3">
            <Step index={2} />
            <div className="min-w-0 flex-1">
              <h3 className="mb-1 text-sm font-semibold text-foreground">配置 Proxy Switcher and Manager</h3>
              <p>
                在 Chrome 中
                <a className="mx-1 inline-flex items-center gap-0.5 font-medium text-primary hover:underline"
                  href="https://github.com/justus-xu/fly/blob/master/docs/PROXY_SWITCHER.md"
                  target="_blank" rel="noreferrer">
                  按图文教程安装插件<ArrowUpRight size={14} aria-hidden="true" />
                </a>
                ，选择 Manual Proxy，按下表填写。
              </p>
              <dl className="my-3 space-y-1.5 rounded-xl bg-muted px-4 py-3">
                {settings.map(([key, value]) => (
                  <div key={key} className="flex flex-wrap justify-between gap-x-2">
                    <dt>{key}</dt>
                    <dd className="font-mono text-foreground">{value}</dd>
                  </div>
                ))}
              </dl>
              <p>
                点击 Profile Name 右侧的绿色
                <Check className="mx-0.5 inline-block size-4 text-emerald-600" aria-label="勾号" />
                保存并启用。HTTP 和 HTTPS 网站共用这份配置，无需账号和密码。
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <Step index={3} />
            <div>
              <h3 className="mb-1 text-sm font-semibold text-foreground">选择节点并测试</h3>
              <p>回到 fly，手动选择节点或使用「自动选择」。本机代理启动后，可在「诊断」中测试网站，再用浏览器打开目标网页。</p>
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
