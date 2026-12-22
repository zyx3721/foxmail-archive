import { Fragment, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AccountInfo, api, VaultState } from '../api';
import { Badge, Button, Card, Confirm, Empty, Icon, Tooltip, useToast } from '../ui';

function AccountFolderChips({ a }: { a: AccountInfo }) {
  if (!a.folder_stats || a.folder_stats.length === 0) {
    return (
      <span className="text-xs text-fg-muted">
        {a.mails === null ? '索引读不出（Windows 版 Storage 为私有格式）' : '该账号没有文件夹统计'}
      </span>
    );
  }
  return (
    <div className="flex flex-wrap justify-center gap-1.5">
      {a.folder_stats.map((f, i) => (
        <span
          key={i}
          className={
            'rounded-full border px-2 py-0.5 text-[11px] ' +
            (f.mails > 0
              ? 'border-blue-200 bg-blue-50 text-blue-700 dark:border-blue-800 dark:bg-blue-950/60 dark:text-blue-300'
              : 'border-slate-200 bg-slate-50 text-fg-muted dark:border-slate-700 dark:bg-slate-800')
          }
        >
          {f.name} {f.mails}
        </span>
      ))}
    </div>
  );
}

const opBtn =
  'rounded-md border px-2 py-1 text-xs transition-colors hover:shadow-sm disabled:cursor-not-allowed disabled:opacity-40';

export default function FoxmailAccountsPage({ onNavigate }: { onNavigate: (p: string) => void }) {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [confirmDirs, setConfirmDirs] = useState<string[] | null>(null);

  const { data: state } = useQuery({
    queryKey: ['vaultState'],
    queryFn: () => api<VaultState>('/vault/state'),
    refetchInterval: 5000,
  });
  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ['vaultState'] });
    qc.invalidateQueries({ queryKey: ['overview'] });
  };

  const archiveMut = useMutation({
    mutationFn: (dirs: string[]) =>
      api<{ items: unknown[] }>('/vault/accounts/archive', { body: { dirs } }),
    onSuccess: () => {
      toast('已存档到备份库', 'ok');
      setSelected(new Set());
      setConfirmDirs(null);
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const revealMut = useMutation({
    mutationFn: (path: string) => api('/vault/reveal', { body: { path } }),
    onSuccess: () => toast('已打开所在位置', 'ok'),
    onError: (e: Error) => toast(e.message, 'err'),
  });

  if (!state) return <Empty text="加载中…" />;
  const accounts = state.accounts || [];
  const allChecked = accounts.length > 0 && accounts.every(a => selected.has(a.dir));

  const toggle = (dir: string) => {
    setSelected(prev => {
      const n = new Set(prev);
      if (n.has(dir)) n.delete(dir);
      else n.add(dir);
      return n;
    });
  };
  const toggleExpanded = (dir: string) => {
    setExpanded(prev => {
      const n = new Set(prev);
      if (n.has(dir)) n.delete(dir);
      else n.add(dir);
      return n;
    });
  };
  const copyCmd = async (path: string) => {
    const backupDir = state.backup_dir || (state.is_win ? 'D:\\备份库' : '备份库目录');
    const cmd = state.is_win ? `move "${path}" "${backupDir}\\"` : `mv "${path}" "${backupDir}/"`;
    try {
      await navigator.clipboard.writeText(cmd);
      toast('已复制存档命令', 'ok');
    } catch {
      toast('复制失败，请手动复制', 'err');
    }
  };

  return (
    <div className="space-y-4">
      <Card
        title={
          <span className="flex items-baseline gap-2">
            <span>Foxmail 里的账号</span>
            <span className="text-xs font-normal text-fg-muted">共 {accounts.length} 个</span>
          </span>
        }
        extra={
          <span className="text-xs text-fg-muted">
            存档 = 整个账号目录移到备份库，Foxmail 里不再显示
          </span>
        }
      >
        <div className="space-y-1.5 text-left text-xs text-fg-muted">
          <div className="flex flex-wrap items-center justify-start gap-x-4 gap-y-1">
            <span>
              平台：
              <span className="font-medium text-fg">{state.platform}</span>
            </span>
            {state.is_win && (
              <span>
                FMStorage.list：
                <span className="break-all font-mono text-fg">
                  {state.storage_list || '当前未探测到'}
                </span>
              </span>
            )}
            <span>
              账号目录：
              <span className="break-all font-mono text-fg">
                {state.profiles_dir || '当前未探测到'}
              </span>
            </span>
          </div>
          {!state.profiles_exists && (
            <div className="text-amber-600 dark:text-amber-400">
              （目录不存在或未探测到，请确认 Foxmail 已安装或到「设置」里填写 Foxmail 数据目录）
            </div>
          )}
        </div>

        {state.running && (
          <div className="mt-3 rounded-lg border border-blue-200 bg-blue-50 px-3 py-2 text-left text-xs leading-relaxed text-blue-800 dark:border-blue-800 dark:bg-blue-950/50 dark:text-blue-200">
            Foxmail 现在开着。点「存档」时会先自动退出
            Foxmail（期间请不要发信/收信），完成后再点右上角「打开 Foxmail」。
          </div>
        )}
        {state.is_win && (
          <div className="mt-3 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-left text-xs leading-relaxed text-amber-800 dark:border-amber-800/70 dark:bg-amber-950/40 dark:text-amber-200">
            安全提醒：Windows 版 Foxmail 的账号配置 <span className="font-mono">Account.rec0</span>{' '}
            可能保存明文/近似明文口令。把账号目录拷进备份库等于把密码一起拷走——备份库请按敏感数据保管，离职账号归档后建议重置密码。
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm text-fg-secondary">
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                className="h-4 w-4 accent-blue-600"
                checked={allChecked}
                onChange={() =>
                  setSelected(allChecked ? new Set() : new Set(accounts.map(a => a.dir)))
                }
              />
              全选
            </label>
            <span className="text-xs text-fg-muted">共 {accounts.length} 个账号</span>
          </div>
          <div className="flex items-center gap-2">
            <Button
              variant="primary"
              disabled={selected.size === 0 || archiveMut.isPending}
              onClick={() => setConfirmDirs(Array.from(selected))}
            >
              存档所选（{selected.size}）
            </Button>
            <Button onClick={() => onNavigate('collect')}>去采集新账号</Button>
          </div>
        </div>

        {accounts.length === 0 ? (
          <div className="mt-4">
            <Empty text="Foxmail 数据目录里还没有账号。可在「备份库」还原账号，或到「备份库采集」把离职邮箱直接采成账号目录。" />
          </div>
        ) : (
          <div className="mt-3 overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-700">
            <table className="w-full min-w-[900px] text-center text-sm">
              <thead className="bg-slate-50 text-xs text-fg-muted dark:bg-slate-800/70">
                <tr>
                  <th className="w-10 px-2 py-2.5 text-center font-medium">
                    <input
                      type="checkbox"
                      className="h-4 w-4 accent-blue-600"
                      checked={allChecked}
                      onChange={() =>
                        setSelected(allChecked ? new Set() : new Set(accounts.map(a => a.dir)))
                      }
                      aria-label="全选"
                    />
                  </th>
                  <th className="px-3 py-2.5 text-center font-medium">账号目录</th>
                  <th className="px-3 py-2.5 text-center font-medium">邮箱</th>
                  <th className="px-3 py-2.5 text-center font-medium">邮件</th>
                  <th className="px-3 py-2.5 text-center font-medium">文件夹</th>
                  <th className="px-3 py-2.5 text-center font-medium">大小</th>
                  <th className="px-3 py-2.5 text-center font-medium">最后更新</th>
                  <th className="px-3 py-2.5 text-center font-medium">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {accounts.map(a => {
                  const exp = expanded.has(a.dir);
                  return (
                    <Fragment key={a.dir}>
                      <tr className="align-middle hover:bg-slate-50/70 dark:hover:bg-slate-800/40">
                        <td className="px-2 py-3 text-center align-middle">
                          <input
                            type="checkbox"
                            className="h-4 w-4 accent-blue-600"
                            checked={selected.has(a.dir)}
                            onChange={() => toggle(a.dir)}
                            aria-label={`选择 ${a.dir}`}
                          />
                        </td>
                        <td className="px-3 py-3 text-center align-middle">
                          <div className="flex flex-wrap items-center justify-center gap-1.5">
                            <Tooltip content={exp ? '收起文件夹统计' : '展开文件夹统计'}>
                              <button
                                type="button"
                                onClick={() => toggleExpanded(a.dir)}
                                className={
                                  'rounded p-1 text-fg-muted transition-transform hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-700 ' +
                                  (exp ? 'rotate-90 text-blue-600 dark:text-blue-400' : '')
                                }
                                aria-label={exp ? '收起文件夹统计' : '展开文件夹统计'}
                              >
                                <Icon name="chevron-right" className="h-3.5 w-3.5" />
                              </button>
                            </Tooltip>
                            <span className="break-all font-mono text-xs font-semibold text-fg">
                              {a.dir}
                            </span>
                            {a.from_tool ? (
                              <Badge tone="amber">工具采集</Badge>
                            ) : (
                              <Badge tone="green">真实登录</Badge>
                            )}
                            {state.is_win && a.registered === false && (
                              <Badge tone="amber">未登记</Badge>
                            )}
                          </div>
                          <div className="mt-1 w-full">
                            <Tooltip content={a.path} align="start" wide className="w-full">
                              <span className="flex w-full justify-center">
                                <span className="block min-w-0 max-w-[360px] truncate font-mono text-[11px] leading-4 text-fg-muted">
                                  {a.path}
                                </span>
                              </span>
                            </Tooltip>
                          </div>
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle font-mono text-xs text-fg-secondary">
                          {a.mailbox}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle text-xs tabular-nums text-fg-secondary">
                          {a.mails === null ? '-' : a.mails}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle text-xs tabular-nums text-fg-secondary">
                          {a.boxes === null || a.boxes === undefined ? '-' : a.boxes}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle text-xs tabular-nums text-fg-secondary">
                          {a.size_text}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle font-mono text-xs text-fg-muted">
                          {a.mtime}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle">
                          <div className="flex items-center justify-center gap-1.5">
                            <button
                              type="button"
                              onClick={() => setConfirmDirs([a.dir])}
                              className={
                                opBtn +
                                ' border-blue-300 bg-blue-50 text-blue-600 hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60'
                              }
                            >
                              存档
                            </button>
                            <button
                              type="button"
                              onClick={() => copyCmd(a.path)}
                              className={
                                opBtn +
                                ' border-blue-300 bg-blue-50 text-blue-600 hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60'
                              }
                            >
                              复制命令
                            </button>
                            <button
                              type="button"
                              onClick={() => revealMut.mutate(a.path)}
                              className={
                                opBtn +
                                ' border-amber-300 bg-amber-50 text-amber-600 hover:border-amber-400 hover:bg-amber-100 hover:text-amber-700 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-300 dark:hover:bg-amber-950/60'
                              }
                            >
                              定位
                            </button>
                          </div>
                        </td>
                      </tr>
                      {exp && (
                        <tr className="bg-slate-50/60 dark:bg-slate-800/30">
                          <td colSpan={8} className="px-4 pb-3 pt-2 text-center">
                            {a.folder_stats && a.folder_stats.length > 0 && (
                              <div className="mb-1.5 text-[11px] text-fg-muted">
                                {a.folder_stats.length} 个文件夹 · 共{' '}
                                {a.folder_stats.reduce((sum, f) => sum + f.mails, 0)} 封
                              </div>
                            )}
                            <AccountFolderChips a={a} />
                          </td>
                        </tr>
                      )}
                    </Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Confirm
        open={!!confirmDirs}
        title="存档到备份库"
        confirmText="确认存档"
        message={
          <div className="space-y-2">
            <p>将把以下 Foxmail 账号目录整体移入备份库（不是复制）：</p>
            <div className="max-h-40 overflow-auto rounded-lg bg-slate-50 p-2 font-mono text-xs dark:bg-slate-800">
              {(confirmDirs || []).map(d => (
                <div key={d}>{d}</div>
              ))}
            </div>
            <p className="text-xs text-fg-muted">
              程序会自动退出正在运行的 Foxmail；存档后账号从 Foxmail 消失，可在「备份库」随时还原。
            </p>
          </div>
        }
        onCancel={() => setConfirmDirs(null)}
        onConfirm={() => confirmDirs && archiveMut.mutate(confirmDirs)}
      />
    </div>
  );
}
