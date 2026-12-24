import { useEffect, useRef, useState } from 'react';

export interface ApiErrorShape {
  code: string;
  message: string;
}

export async function api<T>(path: string, opts?: { method?: string; body?: unknown }): Promise<T> {
  const method = opts?.method || (opts?.body !== undefined ? 'POST' : 'GET');
  const headers: Record<string, string> = {};
  if (opts?.body !== undefined) headers['Content-Type'] = 'application/json';
  if (method !== 'GET' && method !== 'HEAD') headers['X-Foxmail-Archive'] = '1';
  let res: Response;
  try {
    res = await fetch('/api' + path, {
      method,
      headers,
      body: opts?.body !== undefined ? JSON.stringify(opts.body) : undefined,
    });
  } catch (e) {
    throw new Error('无法连接到本机服务，请确认程序窗口仍在运行');
  }
  let json: { ok?: boolean; data?: T; error?: ApiErrorShape } | null = null;
  try {
    json = await res.json();
  } catch {
    json = null;
  }
  if (!res.ok || !json || !json.ok) {
    throw new Error(json?.error?.message || `请求失败（HTTP ${res.status}）`);
  }
  return json.data as T;
}

function filenameFromDisposition(v: string): string {
  if (!v) return '';
  const star = /filename\*=UTF-8''([^;]+)/i.exec(v);
  if (star) {
    try {
      return decodeURIComponent(star[1]);
    } catch {
      return star[1];
    }
  }
  const plain = /filename="?([^";]+)"?/i.exec(v);
  return plain ? plain[1] : '';
}

/** POST 下载二进制响应（如批量邮件 zip），自动解析服务端文件名并触发浏览器保存。 */
export async function apiDownload(
  path: string,
  body: unknown,
  fallbackName: string
): Promise<void> {
  let res: Response;
  try {
    res = await fetch('/api' + path, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', 'X-Foxmail-Archive': '1' },
      body: JSON.stringify(body),
    });
  } catch {
    throw new Error('无法连接到本机服务，请确认程序窗口仍在运行');
  }
  if (!res.ok) {
    let msg = `请求失败（HTTP ${res.status}）`;
    try {
      const json = await res.json();
      if (json?.error?.message) msg = json.error.message;
    } catch {
      /* ignore non-JSON error body */
    }
    throw new Error(msg);
  }
  const blob = await res.blob();
  const name =
    filenameFromDisposition(res.headers.get('Content-Disposition') || '') || fallbackName;
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = name;
  document.body.appendChild(a);
  a.click();
  a.remove();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}

export function qs(params: Record<string, string | number | undefined | null | string[]>): string {
  const sp = new URLSearchParams();
  for (const [k, v] of Object.entries(params)) {
    if (v === undefined || v === null || v === '') continue;
    if (Array.isArray(v)) {
      v.forEach(x => {
        if (x !== '') sp.append(k, x);
      });
    } else {
      sp.append(k, String(v));
    }
  }
  const s = sp.toString();
  return s ? '?' + s : '';
}

export interface Task {
  id: string;
  mailbox: string;
  imap_host: string;
  imap_port: number;
  status: string;
  folder_count: number;
  mail_count: number;
  done_count: number;
  fail_count: number;
  total_size: number;
  current_folder: string;
  archive_dir: string;
  folders: string;
  zip_path: string;
  error_msg: string;
  retry_count: number;
  done_size: number;
  est_size: number;
  foxmail_profile: string;
  foxmail_time: string;
  foxmail_mails: number;
  create_time: string;
  start_time: string;
  end_time: string;
}

export interface RetryRecord {
  id: number;
  task_id: string;
  at: string;
  kind: string;
  target: string;
  attempt: number;
  total: number;
  message: string;
  result: string;
}

export interface TaskPrefill {
  mailbox: string;
  password: string;
  host: string;
  port: number;
  folders: string[];
  est_size: number;
  est_seconds: number;
}

export interface FolderProgress {
  task_id: string;
  raw: string;
  display: string;
  mail_total: number;
  mail_done: number;
  size_total: number;
  size_done: number;
  seq: number;
}

export interface ProbeFolder {
  raw: string;
  display: string;
  mails: number;
  size: number;
  oldest?: string;
}

export interface ProbeResult {
  mailbox: string;
  host: string;
  port: number;
  folders: ProbeFolder[];
  total_mails: number;
  total_size: number;
  est_seconds: number;
  workers: number;
  avg_bps: number;
}

export interface ArchiveStats {
  completed_tasks: number;
  total_tasks: number;
  total_mails: number;
  total_size: number;
  last_archive_time: string;
  running_tasks: number;
}

export interface GroupStat {
  count: number;
  mails: number;
  size: number;
  size_text: string;
  unknown: number;
  size_pending?: boolean;
}

export interface FolderStat {
  name: string;
  mails: number;
}

export interface AccountInfo {
  dir: string;
  path: string;
  source: string;
  mailbox: string;
  nickname: string;
  mails: number | null;
  boxes: number | null;
  folder_stats?: FolderStat[];
  size: number;
  size_text: string;
  size_pending?: boolean;
  mtime: string;
  from_tool: boolean;
  registered?: boolean;
  in_foxmail?: boolean;
  format?: string;
}

export interface VaultState {
  ok: boolean;
  platform: string;
  is_win: boolean;
  accounts_dir_name: string;
  foxmail_root: string;
  foxmail_root_detected: boolean;
  foxmail_exe: string;
  storage_list: string;
  profiles_dir: string;
  profiles_exists: boolean;
  backup_dir: string;
  backup_ok: boolean;
  running: boolean;
  accounts: AccountInfo[];
  backups: AccountInfo[];
  events: Record<string, unknown>[];
  stats: { foxmail: GroupStat; backup: GroupStat };
  tpl: boolean;
}

export interface CollectFolder {
  name: string;
  done: number;
  total: number;
  size_total: number;
  size_done: number;
}

export interface CollectAccount {
  email: string;
  status: string;
  error?: string;
  resumable?: boolean;
  mails: number;
  bytes: number;
  failed: number;
  folders_total: number;
  folders_done: number;
  folders: CollectFolder[];
}

export interface CollectJob {
  id: string;
  status: string;
  started: string;
  finished?: string;
  current?: string;
  host: string;
  port: number;
  accounts: CollectAccount[];
  error?: string;
  deletable?: boolean;
}

export interface CollectStatus {
  running: boolean;
  job: CollectJob | null;
  recent: CollectJob[];
}

export interface PushAccount {
  name: string;
  path: string;
  folders: number;
  mails: number;
  folder_list: { name: string; mails: number }[];
  exists?: boolean;
}

export interface IngestItem {
  name: string;
  login_email?: string;
  dir?: string;
  status: string;
  message?: string;
}

export interface IngestReport {
  items: IngestItem[];
  created: number;
  skipped: number;
  failed: number;
  opened: boolean;
  open_error?: string;
}

export interface PushState {
  running: boolean;
  port: number;
  password: string;
  host: string;
  uptime: number;
  clients: number;
  stats: { logins: number; fetched: number; bytes: number; errors: number };
  accounts: PushAccount[];
  log: string[];
  ssl: boolean;
  last_ingest?: IngestReport | null;
}

export interface SearchItem {
  id: number;
  task_id: string;
  mailbox: string;
  folder: string;
  name: string;
  date: string;
  sent_date: string;
  received_date: string;
  sender: string;
  recipients: string;
  subject: string;
  attachments: string;
  size: number;
  snippet?: string;
}

export interface BrowseMail {
  folder: string;
  name: string;
  rel_path: string;
  size: number;
  date?: string;
  from?: string;
  subject?: string;
}

export interface ParsedAttachment {
  name: string;
  content_type: string;
  size: number;
}

export interface ParsedMail {
  subject: string;
  from: string;
  to: string;
  cc: string;
  date?: string;
  message_id?: string;
  text?: string;
  html?: string;
  attachments?: ParsedAttachment[] | null;
  inline?: Record<string, string>;
}

export interface MailView {
  task_id: string;
  folder: string;
  name: string;
  size?: number;
  parsed: ParsedMail;
  raw_url: string;
}

export interface Overview {
  archive: ArchiveStats;
  archive_dir: string;
  data_dir: string;
  foxmail_root: string;
  accounts_dir_name: string;
  profiles_dir: string;
  storage_list: string;
  backup_dir: string;
  backup_ok: boolean;
  foxmail_running: boolean;
  vault_stats: { foxmail: GroupStat; backup: GroupStat };
  platform: string;
  is_win: boolean;
  events: Record<string, unknown>[];
  collect_running: boolean;
  push_running: boolean;
  version: string;
  commit?: string;
  build_date?: string;
}

export interface SettingsData {
  archive_dir: string;
  archive_roots: string[];
  backup_dir: string;
  foxmail_root: string;
  foxmail_root_auto?: string;
  app_dir?: string;
  data_dir?: string;
  tmp_dir?: string;
  version?: string;
  commit?: string;
  build_date?: string;
  platform?: string;
}

export function fmtSize(n: number | undefined | null): string {
  const v = Number(n || 0);
  if (v < 1024) return `${v} B`;
  const units = ['KB', 'MB', 'GB', 'TB'];
  let x = v;
  for (const u of units) {
    x /= 1024;
    if (x < 1024 || u === 'TB') {
      if (x >= 100) return `${x.toFixed(0)} ${u}`;
      if (x >= 10) return `${x.toFixed(1)} ${u}`;
      return `${x.toFixed(2).replace(/\.?0+$/, '')} ${u}`;
    }
  }
  return `${v} B`;
}

export function fmtDuration(sec: number | undefined | null): string {
  const s = Math.max(0, Math.round(Number(sec || 0)));
  if (!Number.isFinite(s) || s <= 0) return '0 秒';
  if (s < 60) return `${s} 秒`;
  const m = Math.floor(s / 60);
  if (m < 60) return `${m} 分 ${s % 60} 秒`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} 小时 ${m % 60} 分`;
  return `${Math.floor(h / 24)} 天 ${h % 24} 小时`;
}

export function taskPercent(t: Task): number {
  if (t.status === '2') return 100;
  let p = 0;
  if (t.est_size > 0) p = (t.done_size / t.est_size) * 100;
  else if (t.mail_count > 0) p = (t.done_count / t.mail_count) * 100;
  if (t.status !== '2') p = Math.min(p, 99);
  return Math.max(0, Math.min(100, p));
}

export const TASK_STATUS_LABEL: Record<string, string> = {
  '0': '排队中',
  '1': '归档中',
  '2': '已完成',
  '3': '失败',
  '4': '已暂停',
  '5': '已取消',
};

export function useEvents(onEvent: (type: string) => void) {
  const [connected, setConnected] = useState(false);
  const cb = useRef(onEvent);
  cb.current = onEvent;
  useEffect(() => {
    let stopped = false;
    let es: EventSource | null = null;
    let timer: number | undefined;
    const connect = () => {
      if (stopped) return;
      es = new EventSource('/api/events');
      es.onopen = () => setConnected(true);
      es.onmessage = e => {
        try {
          const d = JSON.parse(e.data);
          if (d && d.type) cb.current(d.type);
        } catch {
          /* ignore malformed event */
        }
      };
      es.onerror = () => {
        setConnected(false);
        try {
          es?.close();
        } catch {
          /* ignore */
        }
        if (!stopped) timer = window.setTimeout(connect, 3000);
      };
    };
    connect();
    return () => {
      stopped = true;
      if (timer) window.clearTimeout(timer);
      try {
        es?.close();
      } catch {
        /* ignore */
      }
    };
  }, []);
  return connected;
}
