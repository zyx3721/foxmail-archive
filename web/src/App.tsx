import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  api,
  ArchiveStats,
  CollectStatus,
  fmtSize,
  TaskPrefill,
  useEvents,
  VaultState,
} from './api';
import { Button, cn, Icon, IconName, ToastProvider, Tooltip, useToast } from './ui';
import OverviewPage from './pages/OverviewPage';
import ProbePage from './pages/ProbePage';
import TasksPage from './pages/TasksPage';
import BatchPage from './pages/BatchPage';
import BrowsePage from './pages/BrowsePage';
import VaultCollectPage from './pages/VaultCollectPage';
import FoxmailAccountsPage from './pages/FoxmailAccountsPage';
import VaultBackupsPage from './pages/VaultBackupsPage';
import PushPage from './pages/PushPage';
import LogsPage from './pages/LogsPage';
import SettingsPage from './pages/SettingsPage';

interface PageMeta {
  id: string;
  label: string;
  title: string;
  subtitle: string;
  icon: IconName;
  count?: 'accounts' | 'backups' | 'tasks' | 'collect';
}

const NAV: { group: string; items: PageMeta[] }[] = [
  {
    group: '概览',
    items: [
      {
        id: 'overview',
        label: '总览',
        title: '总览',
        subtitle: '归档与备份库运行概况',
        icon: 'overview',
      },
    ],
  },
  {
    group: '归档',
    items: [
      {
        id: 'probe',
        label: '邮箱预检',
        title: '邮箱预检',
        subtitle: '先看清各文件夹封数与体积，再决定归档哪些',
        icon: 'probe',
      },
      {
        id: 'tasks',
        label: '归档任务',
        title: '归档任务',
        subtitle: '提交归档、查看进度、下载与导入',
        icon: 'tasks',
        count: 'tasks',
      },
      {
        id: 'batch',
        label: '批量归档',
        title: '批量归档',
        subtitle: '一次提交一批邮箱，串行排队执行',
        icon: 'batch',
      },
      {
        id: 'browse',
        label: '邮件浏览',
        title: '邮件浏览',
        subtitle: '按原文件夹浏览已归档邮件，并跨邮箱全文检索',
        icon: 'browse',
      },
    ],
  },
  {
    group: '备份库',
    items: [
      {
        id: 'collect',
        label: '备份库采集',
        title: '备份库采集',
        subtitle: '直连 IMAP 把邮箱抓成 Foxmail 账号目录',
        icon: 'collect',
        count: 'collect',
      },
      {
        id: 'foxmail-accounts',
        label: 'Foxmail 账号',
        title: 'Foxmail 账号',
        subtitle: 'Foxmail 里的账号目录，存档进备份库',
        icon: 'foxmail',
        count: 'accounts',
      },
      {
        id: 'backups',
        label: '备份库',
        title: '备份库',
        subtitle: '备份库账号目录，随时还原到 Foxmail',
        icon: 'vault',
        count: 'backups',
      },
      {
        id: 'push',
        label: '灌入 Foxmail',
        title: '灌入 Foxmail',
        subtitle: '启动本机只读 IMAP 服务，让 Foxmail 自己收信',
        icon: 'push',
      },
    ],
  },
  {
    group: '系统',
    items: [
      {
        id: 'logs',
        label: '操作记录',
        title: '操作记录',
        subtitle: '采集、存档、还原、删除、改名历史',
        icon: 'logs',
      },
      {
        id: 'settings',
        label: '设置',
        title: '设置',
        subtitle: '归档与备份库目录配置',
        icon: 'settings',
      },
    ],
  },
];

const ALL_PAGES: PageMeta[] = NAV.flatMap(g => g.items);

function initialPage(): string {
  const h = window.location.hash.replace(/^#\/?/, '');
  return ALL_PAGES.some(p => p.id === h) ? h : 'overview';
}

function shortArchiveTime(v?: string): string {
  if (!v) return '-';
  const m = /^(\d{4})-(\d{2})-(\d{2})[ T](\d{2}):(\d{2})/.exec(v);
  return m ? `${m[1]}-${m[2]}-${m[3]} ${m[4]}:${m[5]}` : v;
}

function AppInner() {
  const qc = useQueryClient();
  const { toast } = useToast();
  const [page, setPage] = useState<string>(initialPage);
  const [prefill, setPrefill] = useState<TaskPrefill | null>(null);
  const [refreshing, setRefreshing] = useState(false);
  const [dark, setDark] = useState(() => document.documentElement.classList.contains('dark'));
  const timer = useRef<number | undefined>();

  const toggleTheme = () => {
    const next = !dark;
    setDark(next);
    document.documentElement.classList.toggle('dark', next);
    try {
      window.localStorage.setItem('foxmail-archive-theme', next ? 'dark' : 'light');
    } catch {
      /* ignore storage failures */
    }
  };

  const { data: vault } = useQuery({
    queryKey: ['vaultState'],
    queryFn: () => api<VaultState>('/vault/state'),
    refetchInterval: 30000,
    staleTime: 5000,
  });
  const { data: foxmailStatus } = useQuery({
    queryKey: ['foxmailRunning'],
    queryFn: () => api<{ running: boolean }>('/foxmail/status'),
    refetchInterval: 5000,
    staleTime: 2000,
    refetchOnWindowFocus: true,
  });
  const { data: archiveStats } = useQuery({
    queryKey: ['stats'],
    queryFn: () => api<ArchiveStats>('/stats'),
    refetchInterval: 10000,
  });
  const { data: collectStatus } = useQuery({
    queryKey: ['collectStatus'],
    queryFn: () => api<CollectStatus>('/vault/collect/status'),
    refetchInterval: 5000,
  });

  const procMut = useMutation({
    mutationFn: (act: 'quit' | 'open') =>
      api<{ quit?: boolean }>(`/vault/foxmail/${act}`, { method: 'POST', body: {} }),
    onSuccess: (res, act) => {
      if (act === 'quit') {
        toast(res?.quit ? 'Foxmail 已退出' : 'Foxmail 当前未运行', res?.quit ? 'ok' : 'info');
      } else {
        toast('已打开 Foxmail', 'ok');
        window.setTimeout(() => {
          qc.invalidateQueries({ queryKey: ['foxmailRunning'] });
          qc.invalidateQueries({ queryKey: ['vaultState'] });
          qc.invalidateQueries({ queryKey: ['overview'] });
        }, 2000);
      }
      qc.invalidateQueries({ queryKey: ['foxmailRunning'] });
      qc.invalidateQueries({ queryKey: ['vaultState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const refreshCurrent = async () => {
    if (refreshing) return;
    setRefreshing(true);
    try {
      await qc.refetchQueries({ type: 'active' });
      toast('已刷新当前界面', 'ok');
    } catch (e) {
      toast(e instanceof Error ? e.message : '刷新失败', 'err');
    } finally {
      setRefreshing(false);
    }
  };

  const accountCount = vault?.accounts?.length ?? 0;
  const backupCount = vault?.backups?.length ?? 0;
  const taskCount = archiveStats?.total_tasks ?? 0;
  const collectCount = (collectStatus?.recent || []).reduce((sum, job) => {
    let n = 0;
    for (const a of job.accounts || []) {
      if (a.status === 'waiting' || a.status === 'running' || a.resumable) n++;
    }
    return sum + n;
  }, 0);

  useEffect(() => {
    const onHash = () => {
      const h = window.location.hash.replace(/^#\/?/, '');
      if (ALL_PAGES.some(p => p.id === h)) setPage(h);
    };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  useEffect(() => {
    return () => {
      if (timer.current) window.clearTimeout(timer.current);
    };
  }, []);

  // Let the SPA work without hash noise: optionally show a browser compatibility hint once.
  useEffect(() => {
    const ua = navigator.userAgent;
    if (/MSIE|Trident\//.test(ua)) {
      // Very old IE would not even run this bundle; this is for embedded IE shells.
      document.body.innerHTML =
        '<div style="padding:40px;font-family:sans-serif;line-height:1.8">当前浏览器版本过旧。请使用 Chrome / Edge 109 或 Firefox 115 ESR 打开本控制台。</div>';
    }
  }, []);

  const connected = useEvents(type => {
    if (type === 'push-log') {
      qc.invalidateQueries({ queryKey: ['pushState'] });
      return;
    }
    if (type === 'collect-updated') {
      qc.invalidateQueries({ queryKey: ['collectStatus'] });
      return;
    }
    if (type === 'probe-updated') {
      qc.invalidateQueries({ queryKey: ['probeState'] });
      return;
    }
    if (type === 'vault-changed') {
      qc.invalidateQueries({ queryKey: ['vaultState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
      qc.invalidateQueries({ queryKey: ['foxmailRunning'] });
    }
    if (type === 'index-updated') {
      qc.invalidateQueries({ queryKey: ['stats'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    }
    if (timer.current) return;
    timer.current = window.setTimeout(() => {
      timer.current = undefined;
      qc.invalidateQueries({
        predicate: q => q.queryKey[0] !== 'vaultState' && q.queryKey[0] !== 'foxmailRunning',
      });
    }, 450);
  });

  const navigate = (id: string) => {
    if (!ALL_PAGES.some(p => p.id === id)) return;
    setPage(id);
    if (window.location.hash !== '#/' + id) window.location.hash = '/' + id;
  };

  const meta = ALL_PAGES.find(p => p.id === page) || ALL_PAGES[0];

  let content: React.ReactNode = null;
  switch (page) {
    case 'overview':
      content = <OverviewPage onNavigate={navigate} foxmailRunning={foxmailStatus?.running} />;
      break;
    case 'probe':
      content = (
        <ProbePage
          onStartArchive={p => {
            setPrefill(p);
            navigate('tasks');
          }}
        />
      );
      break;
    case 'tasks':
      content = <TasksPage prefill={prefill} onConsumePrefill={() => setPrefill(null)} />;
      break;
    case 'batch':
      content = <BatchPage />;
      break;
    case 'browse':
      content = <BrowsePage />;
      break;
    case 'collect':
      content = <VaultCollectPage />;
      break;
    case 'foxmail-accounts':
      content = <FoxmailAccountsPage onNavigate={navigate} />;
      break;
    case 'backups':
      content = <VaultBackupsPage onNavigate={navigate} />;
      break;
    case 'push':
      content = <PushPage />;
      break;
    case 'logs':
      content = <LogsPage />;
      break;
    case 'settings':
      content = <SettingsPage />;
      break;
    default:
      content = <OverviewPage onNavigate={navigate} foxmailRunning={foxmailStatus?.running} />;
  }

  return (
    <div className="flex h-screen overflow-hidden">
      <aside className="flex w-60 shrink-0 flex-col border-r border-slate-200 bg-gradient-to-b from-white via-white to-slate-100/80 text-fg-secondary shadow-sm dark:border-slate-800 dark:from-slate-900 dark:via-slate-900 dark:to-slate-950 dark:shadow-black/20">
        <div className="flex items-center gap-2.5 border-b border-slate-200 px-4 py-3 dark:border-slate-800">
          <img src="/favicon.svg" alt="" aria-hidden="true" className="h-9 w-9 shrink-0" />
          <div className="flex min-h-[46px] min-w-0 flex-col justify-center">
            <div className="truncate text-sm font-semibold tracking-tight text-fg">
              Foxmail Archive
            </div>
            <div className="mt-0.5 truncate text-[11px] text-fg-muted">邮箱归档 · 备份库</div>
          </div>
        </div>
        <nav className="no-scrollbar min-h-0 flex-1 space-y-4 overflow-y-auto px-3 pb-4 pt-2.5">
          {NAV.map(group => (
            <div key={group.group}>
              <div className="px-2 pb-1.5 text-[11px] font-medium uppercase tracking-wider text-fg-muted">
                {group.group}
              </div>
              <div className="space-y-0.5">
                {group.items.map(it => {
                  const active = it.id === page;
                  const count =
                    it.count === 'accounts'
                      ? accountCount
                      : it.count === 'backups'
                        ? backupCount
                        : it.count === 'tasks'
                          ? taskCount
                          : it.count === 'collect'
                            ? collectCount
                            : null;
                  return (
                    <button
                      key={it.id}
                      onClick={() => navigate(it.id)}
                      className={cn(
                        'relative flex w-full items-center gap-2.5 overflow-hidden rounded-lg px-3 py-2 text-left text-sm transition-colors',
                        active
                          ? 'bg-gradient-to-r from-blue-100 via-blue-50/80 to-blue-50/10 font-medium text-blue-700 shadow-sm shadow-blue-500/10 dark:from-blue-950/80 dark:via-blue-950/40 dark:to-transparent dark:text-blue-300'
                          : 'text-fg-secondary hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800/70'
                      )}
                    >
                      {active && (
                        <span
                          aria-hidden="true"
                          className="absolute bottom-1.5 left-0 top-1.5 w-[3px] rounded-full bg-blue-500 dark:bg-blue-400"
                        />
                      )}
                      <Icon name={it.icon} className="h-4 w-4 shrink-0 opacity-90" />
                      <span className="min-w-0 flex-1 truncate">{it.label}</span>
                      {count !== null && (
                        <span
                          className={cn(
                            'inline-flex min-w-[20px] items-center justify-center rounded-full px-1.5 py-0.5 text-[11px] font-medium leading-none tabular-nums',
                            active
                              ? 'bg-blue-500/15 text-blue-700 dark:bg-blue-400/15 dark:text-blue-200'
                              : 'bg-slate-100 text-fg-muted dark:bg-slate-800 dark:text-gray-300'
                          )}
                        >
                          {count}
                        </span>
                      )}
                    </button>
                  );
                })}
              </div>
            </div>
          ))}
        </nav>
        <div className="border-t border-slate-200 px-4 py-3 dark:border-slate-800">
          <div className="space-y-1.5 text-[11px]">
            <div className="flex items-center justify-between gap-2">
              <span className="text-fg-muted">累计归档</span>
              <span className="font-medium tabular-nums text-fg">
                {archiveStats ? `${archiveStats.total_mails.toLocaleString()} 封` : '-'}
              </span>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-fg-muted">打包体积</span>
              <span className="font-medium tabular-nums text-fg">
                {archiveStats ? fmtSize(archiveStats.total_size) : '-'}
              </span>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-fg-muted">完成任务</span>
              <span className="font-medium tabular-nums text-fg">
                {archiveStats ? `${archiveStats.completed_tasks} 个` : '-'}
              </span>
            </div>
            <div className="flex items-center justify-between gap-2">
              <span className="text-fg-muted">最近归档</span>
              <span className="font-medium tabular-nums text-fg">
                {archiveStats ? shortArchiveTime(archiveStats.last_archive_time) : '-'}
              </span>
            </div>
          </div>
          {archiveStats && archiveStats.running_tasks > 0 && (
            <div className="mt-2 text-[11px] text-blue-600 dark:text-blue-400">
              有 {archiveStats.running_tasks} 个任务正在归档中
            </div>
          )}
        </div>
        <div className="border-t border-slate-200 px-4 py-3 text-[11px] text-fg-muted dark:border-slate-800">
          <div className="flex items-center gap-2">
            <span
              className={
                'h-2 w-2 rounded-full ' +
                (connected
                  ? 'bg-emerald-500 dark:bg-emerald-400'
                  : 'bg-amber-500 dark:bg-amber-400')
              }
            ></span>
            {connected ? '实时连接正常' : '正在重连…'}
          </div>
          <div className="mt-1.5">仅本机 127.0.0.1 可访问</div>
        </div>
      </aside>

      <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
        <header className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-200 bg-white px-6 py-3 dark:border-slate-800 dark:bg-slate-900">
          <div className="min-w-0">
            <h1 className="text-lg font-semibold tracking-tight text-fg">{meta.title}</h1>
            <p className="mt-0.5 text-xs text-fg-muted">{meta.subtitle}</p>
          </div>
          <div className="flex flex-wrap items-center justify-end gap-2">
            <span
              className={cn(
                'inline-flex h-9 items-center gap-1.5 rounded-full border px-3 text-xs font-medium',
                foxmailStatus?.running
                  ? 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/60 dark:text-emerald-300'
                  : 'border-slate-200 bg-slate-50 text-fg-secondary dark:border-slate-700 dark:bg-slate-800'
              )}
            >
              <span
                className={cn(
                  'h-1.5 w-1.5 rounded-full',
                  foxmailStatus?.running ? 'bg-emerald-500' : 'bg-slate-400 dark:bg-slate-500'
                )}
              />
              {foxmailStatus
                ? foxmailStatus.running
                  ? 'Foxmail 运行中'
                  : 'Foxmail 未运行'
                : 'Foxmail 检测中…'}
            </span>
            <Button
              size="md"
              variant="softDanger"
              onClick={() => procMut.mutate('quit')}
              disabled={!foxmailStatus?.running || procMut.isPending}
            >
              退出 Foxmail
            </Button>
            <Button
              size="md"
              variant="softSuccess"
              onClick={() => procMut.mutate('open')}
              disabled={procMut.isPending || !!foxmailStatus?.running}
            >
              打开 Foxmail
            </Button>
            <Tooltip content="刷新当前页面数据">
              <Button
                size="icon"
                variant="primary"
                onClick={refreshCurrent}
                disabled={refreshing}
                aria-label="刷新当前页面数据"
              >
                <Icon name="refresh" className={cn('h-4 w-4', refreshing && 'animate-spin')} />
              </Button>
            </Tooltip>
            <Tooltip content={dark ? '切换为浅色模式' : '切换为深色模式'}>
              <Button
                size="icon"
                variant="softAmber"
                onClick={toggleTheme}
                aria-label={dark ? '切换为浅色模式' : '切换为深色模式'}
              >
                <Icon name={dark ? 'sun' : 'moon'} className="h-4 w-4" />
              </Button>
            </Tooltip>
          </div>
        </header>
        <main className="flex-1 overflow-auto p-5">
          <div className="mx-auto max-w-[1400px]">{content}</div>
        </main>
      </div>
    </div>
  );
}

export default function App() {
  return (
    <ToastProvider>
      <AppInner />
    </ToastProvider>
  );
}
