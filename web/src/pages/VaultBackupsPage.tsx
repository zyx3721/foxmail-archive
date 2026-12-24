import { Fragment, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { AccountInfo, api, VaultState } from '../api';
import {
  Badge,
  Button,
  Card,
  Confirm,
  Empty,
  Field,
  FolderChips,
  Icon,
  Input,
  Modal,
  Tooltip,
  useToast,
} from '../ui';

function FolderStatsChips({ a }: { a: AccountInfo }) {
  if (!a.folder_stats || a.folder_stats.length === 0) {
    return (
      <span className="text-xs text-fg-muted">
        {a.mails === null ? '索引读不出（Windows 版 Storage 为私有格式）' : '该账号没有文件夹统计'}
      </span>
    );
  }
  return <FolderChips items={a.folder_stats} center />;
}

const opBtn =
  'rounded-md border px-2 py-1 text-xs transition-colors hover:shadow-sm disabled:cursor-not-allowed disabled:opacity-40';

export default function VaultBackupsPage({ onNavigate }: { onNavigate: (p: string) => void }) {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [restoreNames, setRestoreNames] = useState<string[] | null>(null);
  const [deleteNames, setDeleteNames] = useState<string[] | null>(null);
  const [deleteConfirm, setDeleteConfirm] = useState('');
  const [renameTarget, setRenameTarget] = useState<AccountInfo | null>(null);
  const [newName, setNewName] = useState('');

  const { data: state } = useQuery({
    queryKey: ['vaultState'],
    queryFn: () => api<VaultState>('/vault/state'),
    refetchInterval: 5000,
  });
  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ['vaultState'] });
    qc.invalidateQueries({ queryKey: ['overview'] });
  };

  const restoreMut = useMutation({
    mutationFn: (names: string[]) =>
      api<{ items: unknown[] }>('/vault/accounts/restore', { body: { names } }),
    onSuccess: () => {
      toast('已还原到 Foxmail 账号目录', 'ok');
      setRestoreNames(null);
      setSelected(new Set());
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const deleteMut = useMutation({
    mutationFn: (names: string[]) =>
      api<{ items: unknown[] }>('/vault/accounts/delete', { body: { names, confirm: true } }),
    onSuccess: (_res, names) => {
      toast(names.length > 1 ? `已删除 ${names.length} 个备份` : '已删除备份', 'ok');
      setDeleteNames(null);
      setDeleteConfirm('');
      setSelected(new Set());
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const renameMut = useMutation({
    mutationFn: () =>
      api<{ name: string; warnings?: string[] }>('/vault/accounts/rename', {
        body: { name: renameTarget?.dir || '', new_name: newName.trim() },
      }),
    onSuccess: res => {
      const warning = (res?.warnings || [])[0];
      toast(warning ? `改名成功；${warning}` : '改名成功', warning ? 'warn' : 'ok');
      setRenameTarget(null);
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
  const backups = state.backups || [];
  const isCrossPlatformBackup = (a: AccountInfo) =>
    state.is_win ? a.format === 'mac' : a.format === 'windows';
  const crossPlatformReason = (a: AccountInfo) =>
    state.is_win
      ? 'macOS 格式备份，Windows 无法直接还原；请到「灌入 Foxmail」使用本地 IMAP 灌入'
      : 'Windows 格式备份，macOS 无法直接还原';
  const selectedBackups = backups.filter(a => selected.has(a.dir));
  const selectedRestorable = selectedBackups
    .filter(a => !isCrossPlatformBackup(a))
    .map(a => a.dir);
  const selectedRestorableCount = selectedRestorable.length;
  const selectedCrossCount = selectedBackups.length - selectedRestorableCount;
  const hasCrossPlatformBackup = backups.some(isCrossPlatformBackup);
  const allChecked = backups.length > 0 && backups.every(a => selected.has(a.dir));
  const deleteBatch = (deleteNames?.length || 0) > 1;
  const deleteTarget =
    deleteNames && deleteNames.length === 1
      ? backups.find(a => a.dir === deleteNames[0])
      : undefined;
  const deleteExpected = (deleteBatch ? '删除' : deleteTarget?.dir || deleteTarget?.mailbox || '').trim();
  const deleteConfirmed =
    !!deleteNames &&
    deleteNames.length > 0 &&
    deleteExpected !== '' &&
    deleteConfirm.trim() !== '' &&
    deleteConfirm.trim().toLowerCase() === deleteExpected.toLowerCase();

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
    const pdir = (
      state.profiles_dir || (state.is_win ? 'Foxmail\\Storage' : 'Foxmail/Profiles')
    ).replace(/[\\/]+$/, '');
    const cmd = state.is_win ? `move "${path}" "${pdir}\\"` : `cp -R "${path}" "${pdir}/"`;
    try {
      await navigator.clipboard.writeText(cmd);
      toast('已复制还原命令', 'ok');
    } catch {
      toast('复制失败，请手动复制', 'err');
    }
  };

  const backupDir = (state.backup_dir || (state.is_win ? 'D:\\备份库' : '/备份库')).replace(
    /[\\/]+$/,
    ''
  );
  const profilesDir = (
    state.profiles_dir || (state.is_win ? 'C:\\Foxmail\\Storage' : '~/Foxmail/Profiles')
  ).replace(/[\\/]+$/, '');
  const restoreManual = state.is_win
    ? `move "${backupDir}\\<账号目录>" "${profilesDir}\\"`
    : `cp -R "${backupDir}/<账号目录>" "${profilesDir}/"`;
  const archiveManual = state.is_win
    ? `move "${profilesDir}\\<账号目录>" "${backupDir}\\"`
    : `mv "${profilesDir}/<账号目录>" "${backupDir}/"`;

  return (
    <div className="space-y-4">
      <Card
        title={
          <span className="flex items-baseline gap-2">
            <span>备份库</span>
            <span className="text-xs font-normal text-fg-muted">共 {backups.length} 个</span>
          </span>
        }
        extra={
          <span className="text-xs text-fg-muted">
            还原 = 原生账号目录移回 Foxmail，重启即可查看
          </span>
        }
      >
        <div className="space-y-1.5 text-left text-xs text-fg-muted">
          <div className="flex flex-wrap items-center justify-start gap-x-4 gap-y-1">
            <span>
              备份库目录：
              <span className="break-all font-mono text-fg">
                {state.backup_dir || '（未设置）'}
              </span>
            </span>
            {state.backup_ok && <Badge tone="green">目录可用</Badge>}
            <span>
              共 <b className="text-fg">{state.stats?.backup?.count ?? backups.length}</b> 个账号 ·{' '}
              <b className="text-fg">{state.stats?.backup?.mails ?? 0}</b> 封 ·{' '}
              {state.stats?.backup?.size_pending
                ? '体积计算中…'
                : state.stats?.backup?.size_text || '0 B'}
            </span>
          </div>
        </div>

        {!state.backup_dir && (
          <div className="mt-3 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-left text-xs leading-relaxed text-amber-800 dark:border-amber-800/70 dark:bg-amber-950/40 dark:text-amber-200">
            还没有设置备份库目录。请点「修改备份库目录」填写一个绝对路径（例如
            D:\MailBackup），或先还原/采集账号。
          </div>
        )}

        {state.backup_dir && backups.length > 0 && (
          <div className="mt-3 rounded-lg border border-blue-200 bg-blue-50 px-3 py-2 text-left text-xs leading-relaxed text-blue-800 dark:border-blue-800 dark:bg-blue-950/50 dark:text-blue-200">
            点「还原」把目录搬进 Foxmail；也可以点「复制命令」拿到{' '}
            <span className="font-mono font-medium">{state.is_win ? 'move' : 'cp -R'}</span>{' '}
            整条命令自己粘到{state.is_win ? '命令提示符' : '终端'}。
          </div>
        )}

        {hasCrossPlatformBackup && (
          <div className="mt-3 rounded-lg border border-amber-200 bg-amber-50 px-3 py-2 text-left text-xs leading-relaxed text-amber-800 dark:border-amber-800/70 dark:bg-amber-950/40 dark:text-amber-200">
            {state.is_win
              ? '检测到 macOS 格式的备份目录（如本工具采集账号），Windows 无法直接还原到 Storage；请使用「灌入 Foxmail」通过本机只读服务灌入。'
              : '检测到 Windows 格式的备份目录，macOS 无法直接还原；请到 Windows 环境处理。'}
            {state.is_win && (
              <button
                type="button"
                onClick={() => onNavigate('push')}
                className="ml-2 font-medium underline hover:no-underline"
              >
                去灌入 Foxmail
              </button>
            )}
          </div>
        )}

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-sm text-fg-secondary">
            <label className="flex cursor-pointer items-center gap-2">
              <input
                type="checkbox"
                className="h-4 w-4 accent-blue-600 disabled:cursor-not-allowed disabled:opacity-40"
                checked={allChecked}
                disabled={backups.length === 0}
                onChange={() =>
                  setSelected(allChecked ? new Set() : new Set(backups.map(a => a.dir)))
                }
              />
              全选
            </label>
            <span className="text-xs text-fg-muted">共 {backups.length} 个</span>
          </div>
          <div className="flex items-center gap-2">
            <Button
              variant="primary"
              disabled={
                selectedRestorableCount === 0 || selectedCrossCount > 0 || restoreMut.isPending
              }
              onClick={() => setRestoreNames(selectedRestorable)}
            >
              还原所选到 Foxmail（{selectedRestorableCount}）
            </Button>
            <Button
              variant="softDanger"
              disabled={selectedBackups.length === 0 || deleteMut.isPending}
              onClick={() => {
                setDeleteNames(selectedBackups.map(a => a.dir));
                setDeleteConfirm('');
              }}
            >
              {deleteMut.isPending ? '删除中…' : `全部删除（${selectedBackups.length}）`}
            </Button>
            <Button variant="softAmber" onClick={() => onNavigate('settings')}>
              修改备份库目录
            </Button>
          </div>
        </div>

        {backups.length === 0 ? (
          <div className="mt-4">
            <Empty
              text={
                state.backup_dir
                  ? '备份库里还没有账号目录。可到「Foxmail 账号」点存档，或到「备份库采集」直接采集邮箱。'
                  : '先设置备份库目录，再还原或采集账号。'
              }
            />
          </div>
        ) : (
          <div className="mt-3 overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-700">
            <table className="w-full min-w-[1000px] text-center text-sm">
              <thead className="bg-slate-50 text-xs text-fg-muted dark:bg-slate-800/70">
                <tr>
                  <th className="w-10 px-2 py-2.5 text-center font-medium">
                    <input
                      type="checkbox"
                      className="h-4 w-4 accent-blue-600 disabled:cursor-not-allowed disabled:opacity-40"
                      checked={allChecked}
                      disabled={backups.length === 0}
                      onChange={() =>
                        setSelected(allChecked ? new Set() : new Set(backups.map(a => a.dir)))
                      }
                      aria-label="全选"
                    />
                  </th>
                  <th className="px-3 py-2.5 text-center font-medium">目录名</th>
                  <th className="px-3 py-2.5 text-center font-medium">邮箱</th>
                  <th className="px-3 py-2.5 text-center font-medium">邮件</th>
                  <th className="px-3 py-2.5 text-center font-medium">文件夹</th>
                  <th className="px-3 py-2.5 text-center font-medium">大小</th>
                  <th className="px-3 py-2.5 text-center font-medium">备份时间</th>
                  <th className="px-3 py-2.5 text-center font-medium">操作</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {backups.map(a => {
                  const exp = expanded.has(a.dir);
                  const cross = isCrossPlatformBackup(a);
                  return (
                    <Fragment key={a.dir}>
                      <tr className="align-middle hover:bg-slate-50/70 dark:hover:bg-slate-800/40">
                        <td className="px-2 py-3 text-center align-middle">
                          <input
                            type="checkbox"
                            className="h-4 w-4 accent-blue-600 disabled:cursor-not-allowed disabled:opacity-40"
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
                            {a.from_tool && <Badge tone="purple">本工具</Badge>}
                            {cross && (
                              <Badge tone="amber">
                                {state.is_win ? 'macOS 格式' : 'Windows 格式'}
                              </Badge>
                            )}
                            {a.in_foxmail && <Badge tone="green">Foxmail 有同名目录</Badge>}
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
                          {a.size_pending ? '计算中…' : a.size_text}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle font-mono text-xs text-fg-muted">
                          {a.mtime}
                        </td>
                        <td className="whitespace-nowrap px-3 py-3 text-center align-middle">
                          <div className="flex items-center justify-center gap-1.5">
                            <Tooltip content={cross ? crossPlatformReason(a) : ''} wide>
                              <button
                                type="button"
                                disabled={cross}
                                onClick={() => setRestoreNames([a.dir])}
                                className={
                                  opBtn +
                                  ' border-blue-300 bg-blue-50 text-blue-600 hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60'
                                }
                              >
                                还原
                              </button>
                            </Tooltip>
                            <Tooltip content={cross ? crossPlatformReason(a) : ''} wide>
                              <button
                                type="button"
                                disabled={cross}
                                onClick={() => copyCmd(a.path)}
                                className={
                                  opBtn +
                                  ' border-blue-300 bg-blue-50 text-blue-600 hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60'
                                }
                              >
                                复制命令
                              </button>
                            </Tooltip>
                            <button
                              type="button"
                              onClick={() => {
                                setRenameTarget(a);
                                setNewName(a.dir);
                              }}
                              className={
                                opBtn +
                                ' border-blue-300 bg-blue-50 text-blue-600 hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60'
                              }
                            >
                              改名
                            </button>
                            <button
                              type="button"
                              onClick={() => {
                                setDeleteNames([a.dir]);
                                setDeleteConfirm('');
                              }}
                              className={
                                opBtn +
                                ' border-red-300 bg-red-50 text-red-600 hover:border-red-400 hover:bg-red-100 hover:text-red-700 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300 dark:hover:bg-red-950/60'
                              }
                            >
                              删除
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
                            <FolderStatsChips a={a} />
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

      <Card
        title="手动拷贝怎么做"
        extra={<span className="text-xs text-fg-muted">不想用按钮的时候，命令行两条就够</span>}
      >
        <div className="mb-2 text-left text-xs text-fg-muted">
          每个账号就是一个完整目录，拷进拷出都行：
        </div>
        <div className="overflow-x-auto rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs leading-6 text-fg-secondary dark:border-slate-700 dark:bg-slate-800/50">
          <div># 备份库 → Foxmail（查看）</div>
          <div className="break-all">{restoreManual}</div>
          <div className="mt-2"># Foxmail → 备份库（收起）</div>
          <div className="break-all">{archiveManual}</div>
        </div>
        <div className="mt-2 space-y-1 text-left text-xs leading-relaxed text-fg-muted">
          <p>
            拷贝前后完全退出 Foxmail（
            {state.is_win ? '右键任务栏图标 → 退出' : 'Cmd+Q'}
            ），否则它正开着、看不到新目录，也可能锁住数据库。
          </p>
          {hasCrossPlatformBackup && (
            <p className="text-amber-600 dark:text-amber-400">
              {state.is_win
                ? 'macOS 格式备份在 Windows 下不能直接移动到 Storage，请使用「灌入 Foxmail」。'
                : 'Windows 格式备份在 macOS 下不能直接移动，请到 Windows 环境处理。'}
            </p>
          )}
          {state.is_win && (
            <p>
              Windows 上手工搬的话，还要在{' '}
              <code className="rounded bg-slate-100 px-1.5 py-0.5 font-mono text-[11px] text-fg-secondary dark:bg-slate-800">
                FMStorage.list
              </code>{' '}
              里加/删这个邮箱，Foxmail 才会显示/隐藏它——用上面的「还原」「存档」按钮会自动做这件事。
            </p>
          )}
        </div>
      </Card>

      <Confirm
        open={!!restoreNames}
        title="还原到 Foxmail"
        confirmText={restoreMut.isPending ? '还原中…' : '确认还原'}
        confirmDisabled={restoreMut.isPending}
        cancelDisabled={restoreMut.isPending}
        message={
          <div className="space-y-2">
            <p>将把以下备份目录移回 Foxmail 账号目录（不是复制）：</p>
            <div className="max-h-40 overflow-auto rounded-lg bg-slate-50 dark:bg-slate-800/60 p-2 font-mono text-xs">
              {(restoreNames || []).map(n => (
                <div key={n}>{n}</div>
              ))}
            </div>
            <p className="text-xs text-fg-muted">
              程序会自动退出正在运行的 Foxmail；还原后重启 Foxmail 就能看到账号。若 Foxmail
              里已有同名账号会被拦住。
            </p>
          </div>
        }
        onCancel={() => {
          if (!restoreMut.isPending) setRestoreNames(null);
        }}
        onConfirm={() => {
          if (!restoreNames || restoreMut.isPending) return;
          restoreMut.mutate(restoreNames);
        }}
      />

      <Confirm
        open={!!deleteNames}
        title={deleteBatch ? `删除备份（${deleteNames?.length || 0}）` : '删除备份'}
        danger
        confirmText={deleteMut.isPending ? '删除中…' : '确认删除'}
        confirmDisabled={!deleteConfirmed || deleteMut.isPending}
        cancelDisabled={deleteMut.isPending}
        message={
          <div className="space-y-2">
            <p>
              {deleteBatch
                ? `将永久删除以下 ${deleteNames?.length || 0} 个备份账号目录（含索引与全部邮件），不可恢复：`
                : '将永久删除以下备份账号目录（含索引与全部邮件），不可恢复：'}
            </p>
            <div className="max-h-40 overflow-auto rounded-lg bg-red-50 p-2 font-mono text-xs text-red-700 dark:bg-red-950/40 dark:text-red-300">
              {(deleteNames || []).map(n => (
                <div key={n}>{n}</div>
              ))}
            </div>
            <div>
              <div className="mb-1 text-xs font-medium text-fg-secondary">
                {deleteBatch ? '请输入「删除」以确认批量删除' : '请输入要删除的目录名以确认'}
              </div>
              <Input
                value={deleteConfirm}
                onChange={e => setDeleteConfirm(e.target.value)}
                placeholder={deleteExpected || '输入目录名'}
                autoComplete="off"
                autoFocus
                aria-label={deleteBatch ? '确认批量删除' : '确认删除目录名'}
              />
              <div
                className={
                  'mt-1 text-xs ' +
                  (deleteConfirm && !deleteConfirmed
                    ? 'text-red-600 dark:text-red-400'
                    : 'text-fg-muted')
                }
              >
                {deleteConfirm && !deleteConfirmed
                  ? deleteBatch
                    ? '输入的确认词与「删除」不一致'
                    : '输入的目录名与要删除的账号不一致'
                  : deleteBatch
                    ? '请输入 删除 后才能批量删除'
                    : `请输入 ${deleteExpected || '要删除的目录名'} 后才能删除`}
              </div>
            </div>
          </div>
        }
        onCancel={() => {
          if (deleteMut.isPending) return;
          setDeleteNames(null);
          setDeleteConfirm('');
        }}
        onConfirm={() => {
          if (deleteMut.isPending) return;
          if (deleteNames && deleteConfirmed) deleteMut.mutate(deleteNames);
        }}
      />

      <Modal
        open={!!renameTarget}
        title={`改名 · ${renameTarget?.dir || ''}`}
        onClose={() => setRenameTarget(null)}
        footer={
          <>
            <Button onClick={() => setRenameTarget(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={
                !newName.trim() || newName.trim() === renameTarget?.dir || renameMut.isPending
              }
              onClick={() => renameMut.mutate()}
            >
              确认改名
            </Button>
          </>
        }
      >
        <Field
          label="新目录名"
          hint={
            '不能包含 / 或 \\，不要以 . 开头。建议：姓名_邮箱，例如 张三_zhangsan@example.com；改名会同步更新账号目录内的邮箱身份信息'
          }
        >
          <Input value={newName} onChange={e => setNewName(e.target.value)} autoFocus />
        </Field>
      </Modal>
    </div>
  );
}
