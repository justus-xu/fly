'use client';

import { useEffect, useState } from 'react';
import { api, message } from './api';

export type Client = {
  process: string;
  pid?: number;
  kind: 'browser' | 'other' | 'service' | 'unknown';
};
export type Flow = Client & {
  id: string;
  target: string;
  rule: string;
  chain: string[];
  upload: number;
  download: number;
  duration_seconds: number;
};
export type Traffic = {
  connections: Flow[];
  active?: number;
  upload: number;
  download: number;
  matches?: { proxy: number; direct: number; reject: number };
  recent_processes?: (Client & { targets: string[]; count?: number; bytes?: number })[];
};

type WireTraffic = {
  active: number; upload_total: number; download_total: number;
  connections: Array<{ id: string; process: string; browser: boolean; destination: string;
    rule: string; chain: string[]; upload: number; download: number; start: string }>;
  clients: Array<{ process: string; browser: boolean; connections: number; traffic: number; hosts: string[] }>;
};
function kindOf(process: string, browser: boolean): Client['kind'] {
  return browser ? 'browser' : !process || process === '未知程序' ? 'unknown' : 'other';
}
function normalize(value: Traffic | WireTraffic): Traffic {
  if (!Array.isArray(value.connections)) throw new Error('未收到连接列表');
  if (!('upload_total' in value)) return value;
  return {
    active: value.active, upload: value.upload_total, download: value.download_total,
    connections: value.connections.map(row => ({
      id: row.id, process: row.process, kind: kindOf(row.process, row.browser),
      target: row.destination, rule: row.rule, chain: [...(row.chain ?? [])].reverse(),
      upload: row.upload, download: row.download,
      duration_seconds: Math.max(0, Math.floor((Date.now() - Date.parse(row.start)) / 1000)),
    })),
    recent_processes: (value.clients ?? []).map(row => ({
      process: row.process, kind: kindOf(row.process, row.browser), targets: row.hosts ?? [],
      count: row.connections, bytes: row.traffic,
    })),
  };
}

// The connection endpoint is optional. Don't probe, store, or log process names on older servers.
export function useConnections(enabled: boolean, interval: number, paused = false) {
  const [data, setData] = useState<Traffic>();
  const [error, setError] = useState('');
  const [revision, setRevision] = useState(0);
  const refresh = () => setRevision(n => n + 1);

  useEffect(() => {
    if (!enabled) {
      setData(undefined);
      setError('');
      return;
    }
    let timer: ReturnType<typeof setTimeout> | undefined;
    let controller: AbortController | undefined;
    function stop() {
      clearTimeout(timer);
      controller?.abort();
    }
    async function poll() {
      stop();
      if (document.hidden) return;
      const request = new AbortController();
      controller = request;
      try {
        const result = normalize(await api<Traffic | WireTraffic>('connections', { signal: request.signal }));
        if (!request.signal.aborted) {
          setData(result);
          setError('');
        }
      } catch (e) {
        if (!request.signal.aborted) setError(message(e));
      } finally {
        if (!paused && !request.signal.aborted) timer = setTimeout(poll, interval);
      }
    }
    if (!paused) {
      void poll();
      document.addEventListener('visibilitychange', poll);
    }
    return () => {
      stop();
      document.removeEventListener('visibilitychange', poll);
    };
  }, [enabled, interval, paused, revision]);

  return { data: enabled ? data : undefined, error: enabled ? error : '', refresh };
}
