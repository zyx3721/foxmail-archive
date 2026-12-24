import type { ReactNode } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, fmtSize, Overview } from '../api';
import {
  Badge,
  Button,
  Card,
  cn,
  Empty,
  Icon,
  IconName,
  useToast,
  VAULT_ACTION_LABEL,
  vaultActionTone,
} from '../ui';

const EVENT_GRID = 'grid-cols-[150px_74px_minmax(0,1.2fr)_minmax(0,0.8fr)]';

function CopyPath({
  label,
  value,
  emptyText = '（未设置）',
}: {
  label: string;
  value?: string;
  emptyText?: string;
}) {
  const { toast } = useToast();
  const copy = async () => {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      toast('路径已复制', 'ok');
    } catch {
      toast('复制失败，请手动选择复制', 'err');
    }
  };
  return (
    <div className="rounded-lg border border-slate-100 bg-slate-50/60 px-3 py-2 dark:border-slate-800 dark:bg-slate-800/50">
      <div className="flex items-center justify-between gap-3">
        <div className="min-w-0 text-xs text-fg-muted">{label}</div>
        {value && (
          <Button size="sm" onClick={copy}>
            复制
          </Button>
        )}
      </div>
      {value ? (
        <div className="mt-0.5 break-all font-mono text-xs text-fg">{value}</div>
      ) : (
        <div className="mt-0.5 text-xs text-fg-muted">{emptyText}</div>
      )}
    </div>
  );
}

function Stat({
  label,
  value,
  sub,
  tone,
  icon,
  iconClass,
  onClick,
}: {
  label: string;
  value: string;
  sub?: string;
  tone?: string;
  icon: IconName;
  iconClass: string;
  onClick?: () => void;
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group relative w-full cursor-pointer rounded-xl border border-slate-200 bg-white px-4 py-3.5 text-left shadow-sm transition-all duration-300 ease-out hover:-translate-y-1 hover:border-blue-300 hover:shadow-md focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-300 dark:border-slate-700 dark:bg-slate-900 dark:hover:border-blue-500 dark:hover:shadow-black/30 dark:focus-visible:ring-blue-700"
    >
      <div className="text-xs text-fg-muted">{label}</div>
      <div className={'mt-1 text-xl font-semibold tracking-tight ' + (tone || 'text-fg')}>
        {value}
      </div>
      {sub && <div className="mt-1 text-xs text-fg-muted">{sub}</div>}
      <span
        className={cn(
          'pointer-events-none absolute right-2.5 top-2.5 flex h-6 w-6 items-center justify-center rounded-md border',
          iconClass
        )}
      >
        <Icon name={icon} className="h-3.5 w-3.5" />
      </span>
    </button>
  );
}

function OverviewSkeleton() {
  return (
    <div className="space-y-4 animate-pulse" aria-label="加载中">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        {Array.from({ length: 5 }).map((_, i) => (
          <div
            key={i}
            className="h-[92px] rounded-xl border border-slate-200 bg-slate-100/70 dark:border-slate-700 dark:bg-slate-800/50"
          />
        ))}
      </div>
      <div className="grid gap-4 lg:grid-cols-12">
        <div className="h-64 rounded-xl border border-slate-200 bg-slate-100/70 dark:border-slate-700 dark:bg-slate-800/50 lg:col-span-4" />
        <div className="h-64 rounded-xl border border-slate-200 bg-slate-100/70 dark:border-slate-700 dark:bg-slate-800/50 lg:col-span-8" />
      </div>
    </div>
  );
}

function GuideLink({ onClick, children }: { onClick: () => void; children: ReactNode }) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="ml-1 text-xs font-medium text-blue-600 transition-colors hover:text-blue-700 hover:underline dark:text-blue-400 dark:hover:text-blue-300"
    >
      {children}
    </button>
  );
}

export default function OverviewPage({
  onNavigate,
  foxmailRunning,
}: {
  onNavigate: (page: string) => void;
  foxmailRunning?: boolean;
}) {
  const { data, isLoading } = useQuery({
    queryKey: ['overview'],
    queryFn: () => api<Overview>('/overview'),
    refetchInterval: 30000,
    staleTime: 5000,
  });
  if (isLoading) return <OverviewSkeleton />;
  if (!data) return <Empty text="无法加载总览" />;
  const a = data.archive;
  const vb = data.vault_stats?.backup;
  const vf = data.vault_stats?.foxmail;
  const totalAccounts = (vf?.count ?? 0) + (vb?.count ?? 0);
  const archivedCount = vb?.count ?? 0;
  const archivedPct =
    totalAccounts > 0 ? `${Math.round((archivedCount * 100) / totalAccounts)}%` : '-';
  const accountsDirName = data.accounts_dir_name || (data.is_win ? 'Storage' : 'Profiles');

  return (
    <div className="space-y-4">
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-5">
        <Stat
          label="已归档"
          value={archivedPct}
          sub={totalAccounts > 0 ? `${archivedCount} / ${totalAccounts} 个账号` : '还没有账号'}
          icon="archive"
          iconClass="border-blue-200 bg-blue-50 text-blue-600 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300"
          onClick={() => onNavigate('backups')}
        />
        <Stat
          label="打包体积"
          value={fmtSize(a.total_size)}
          sub="全部已完成归档"
          icon="package"
          iconClass="border-indigo-200 bg-indigo-50 text-indigo-600 dark:border-indigo-800 dark:bg-indigo-950/40 dark:text-indigo-300"
          onClick={() => onNavigate('tasks')}
        />
        <Stat
          label="备份库"
          value={`${vb?.count ?? 0} 个账号`}
          sub={vb ? `${vb.mails} 封 · ${vb.size_pending ? '体积计算中…' : vb.size_text}` : ''}
          icon="vault"
          iconClass="border-purple-200 bg-purple-50 text-purple-600 dark:border-purple-800 dark:bg-purple-950/40 dark:text-purple-300"
          onClick={() => onNavigate('backups')}
        />
        <Stat
          label="Foxmail 本机"
          value={`${vf?.count ?? 0} 个账号`}
          sub={vf ? `${vf.mails} 封 · ${vf.size_pending ? '体积计算中…' : vf.size_text}` : ''}
          icon="foxmail"
          iconClass="border-sky-200 bg-sky-50 text-sky-600 dark:border-sky-800 dark:bg-sky-950/40 dark:text-sky-300"
          onClick={() => onNavigate('foxmail-accounts')}
        />
        <Stat
          label="Foxmail 进程"
          value={foxmailRunning === undefined ? '检测中…' : foxmailRunning ? '运行中' : '未运行'}
          sub={data.platform}
          tone={foxmailRunning ? 'text-emerald-600 dark:text-emerald-400' : 'text-fg-muted'}
          icon="activity"
          iconClass={
            foxmailRunning
              ? 'border-emerald-200 bg-emerald-50 text-emerald-600 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300'
              : 'border-slate-200 bg-slate-50 text-fg-muted dark:border-slate-700 dark:bg-slate-800 dark:text-slate-400'
          }
          onClick={() => onNavigate('foxmail-accounts')}
        />
      </div>

      <div className="grid gap-4 lg:grid-cols-12">
        <Card
          title="目录"
          className="lg:col-span-4"
          extra={
            <button
              type="button"
              onClick={() => onNavigate('settings')}
              className="text-xs font-medium text-blue-600 transition-colors hover:text-blue-700 hover:underline dark:text-blue-400 dark:hover:text-blue-300"
            >
              修改目录设置
            </button>
          }
        >
          <div className="space-y-2">
            <CopyPath label="数据目录（程序同目录 data/）" value={data.data_dir} />
            <CopyPath
              label="默认归档目录"
              value={data.archive_dir}
              emptyText="还没设置，点「修改目录设置」"
            />
            <CopyPath
              label="备份库目录"
              value={data.backup_dir}
              emptyText="还没设置，点「修改目录设置」"
            />
            <CopyPath
              label={`Foxmail 账号目录（${accountsDirName}）`}
              value={data.profiles_dir}
              emptyText="（当前未探测到，请在「修改目录设置」里填写 Foxmail 数据目录）"
            />
            {data.is_win && (
              <CopyPath
                label="账号登记表"
                value={data.storage_list}
                emptyText="（当前未探测到，请在「修改目录设置」里填写 Foxmail 数据目录）"
              />
            )}
          </div>
          <div className="mt-3 flex flex-wrap gap-2">
            <Button size="sm" onClick={() => onNavigate('probe')}>
              开始预检
            </Button>
            <Button size="sm" onClick={() => onNavigate('collect')}>
              批量采集
            </Button>
          </div>
        </Card>

        <Card
          title={
            <span className="flex items-baseline gap-2">
              <span>最近操作</span>
              <span className="text-xs font-normal text-fg-muted">最新 8 条</span>
            </span>
          }
          className="lg:col-span-8"
          extra={
            <button
              type="button"
              onClick={() => onNavigate('logs')}
              className="text-xs font-medium text-blue-600 transition-colors hover:text-blue-700 hover:underline dark:text-blue-400 dark:hover:text-blue-300"
            >
              全部记录
            </button>
          }
        >
          {data.events.length === 0 ? (
            <Empty text="还没有操作记录" />
          ) : (
            <div>
              <div
                className={`grid ${EVENT_GRID} items-center gap-2 border-b border-slate-100 px-2 pb-1.5 text-center text-[11px] font-medium text-fg-muted dark:border-slate-800`}
              >
                <span>时间</span>
                <span>操作</span>
                <span>对象</span>
                <span>备注</span>
              </div>
              <div className="divide-y divide-slate-100 dark:divide-slate-800">
                {data.events.map((ev, i) => {
                  const action = String(ev.action || '');
                  const primary = String(ev.mailbox || ev.dir || '');
                  const newDir = String(ev.new_dir || '');
                  const note = String(ev.note || '');
                  const mails = ev.mails !== undefined && ev.mails !== null ? String(ev.mails) : '';
                  return (
                    <div
                      key={i}
                      className={`grid ${EVENT_GRID} items-start gap-2 rounded-md px-2 py-1.5 text-sm transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/50`}
                    >
                      <span className="whitespace-nowrap pt-0.5 text-center font-mono text-xs leading-5 text-fg-muted">
                        {String(ev.time || '')}
                      </span>
                      <div className="flex justify-center pt-0.5">
                        <Badge tone={vaultActionTone(action)}>
                          {VAULT_ACTION_LABEL[action] || action}
                        </Badge>
                      </div>
                      <div className="min-w-0 pt-0.5 text-center text-xs leading-5">
                        <div className="break-all">
                          <span className="text-fg">{primary || newDir}</span>
                          {newDir && primary && (
                            <span className="text-fg-secondary"> → {newDir}</span>
                          )}
                          {mails && <span className="text-fg-muted">（{mails} 封）</span>}
                        </div>
                      </div>
                      <div className="min-w-0 break-words pt-0.5 text-center text-[11px] leading-5 text-amber-600 dark:text-amber-400">
                        {note || <span className="text-fg-muted">-</span>}
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          )}
        </Card>
      </div>

      <Card title="怎么用">
        <ol className="ml-5 list-decimal space-y-2 text-sm leading-relaxed text-fg-secondary">
          {data.is_win ? (
            <>
              <li>
                <span className="font-semibold text-fg">灌入：</span>
                备份库里已有邮件、要让 Foxmail 能看，去「灌入 Foxmail」启动本机只读邮箱服务，在
                Foxmail 里加个账号指向 127.0.0.1 收下来。
                <GuideLink onClick={() => onNavigate('push')}>去灌入</GuideLink>
                <div className="mt-0.5 text-xs text-fg-muted">
                  还没有备份库的话：在 Foxmail
                  里登录离职邮箱（密码重置成统一密码），等它收完；或到「批量采集」直接把邮箱采成账号目录。
                  <GuideLink onClick={() => onNavigate('collect')}>去采集</GuideLink>
                </div>
              </li>
              <li>
                <span className="font-semibold text-fg">存档：</span>
                到「Foxmail 账号」点「存档」，账号目录搬进备份库，Foxmail
                里就看不到了（登记表也一并摘掉）。
                <GuideLink onClick={() => onNavigate('foxmail-accounts')}>
                  去 Foxmail 账号
                </GuideLink>
              </li>
            </>
          ) : (
            <>
              <li>
                <span className="font-semibold text-fg">采集：</span>
                把离职邮箱的密码重置成统一密码，到「批量采集」粘贴名单一次跑完，不用再一个个登录
                Foxmail。
                <GuideLink onClick={() => onNavigate('collect')}>去采集</GuideLink>
              </li>
              <li>
                <span className="font-semibold text-fg">查看：</span>
                到「备份库」点「还原」，账号目录搬进 Foxmail，打开就能看到完整文件夹和邮件。
                <GuideLink onClick={() => onNavigate('backups')}>去备份库</GuideLink>
              </li>
            </>
          )}
          <li>
            <span className="font-semibold text-fg">还原：</span>
            要查谁的邮件，在「备份库」点「还原」，打开 Foxmail
            就是完整文件夹和邮件；看完再「存档」收回去。
            <GuideLink onClick={() => onNavigate('backups')}>去备份库</GuideLink>
          </li>
          <li>
            <span className="font-semibold text-fg">归档邮箱：</span>
            需要按原文件夹打包
            zip、全文检索或下载导入包时，到「邮箱预检」看文件夹分布，或在「归档任务」直接提交。
            <GuideLink onClick={() => onNavigate('probe')}>去预检</GuideLink>
            <GuideLink onClick={() => onNavigate('tasks')}>去归档任务</GuideLink>
          </li>
        </ol>
      </Card>
    </div>
  );
}
