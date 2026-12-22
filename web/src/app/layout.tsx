import type { Metadata } from 'next';
import './globals.css';

export const metadata: Metadata = {
  title: 'fly · 本地代理服务器',
  description: '管理本机代理、订阅节点与分流规则',
};

export default function RootLayout({ children }: Readonly<{ children: React.ReactNode }>) {
  return <html lang="zh-CN"><body>{children}</body></html>;
}
