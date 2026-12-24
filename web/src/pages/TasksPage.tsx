import { Fragment, useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import {
  api,
  DeletedArchive,
  fmtDuration,
  fmtSize,
  FolderProgress,
  Overview,
  qs,
  RetryRecord,
  Task,
  TASK_STATUS_LABEL,
  taskPercent,
  TaskPrefill,
} from '../api';
import { SelectMenu } from '../controls';
import {
  Badge,
  Button,
  Card,
  Confirm,
  Empty,
  Field,
  Input,
  Modal,
  ProgressBar,
  statusTone,
  Tooltip,
  useToast,
} from '../ui';
import RestoreDeletedArchivesModal from './RestoreDeletedArchivesModal';

interface FormState {
  mailbox: string;
  password: string;
  host: string;
  port: number;
}

const defaultForm: FormState = { mailbox: '', password: '', host: 'imap.exmail.qq.com', port: 993 };

function taskElapsedSeconds(t: Task): number | null {
  if (!t.start_time || !t.end_time) return null;
  const start = new Date(t.start_time.replace(' ', 'T')).getTime();
  const end = new Date(t.end_time.replace(' ', 'T')).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end)) return null;
  return Math.max(0, Math.round((end - start) / 1000));
}

const RETRY_KIND_META: Record<string, { label: string; tone: string }> = {
  batch: { label: '批次', tone: 'purple' },
  mail: { label: '邮件', tone: 'green' },
  save: { label: '保存', tone: 'amber' },
  continue: { label: '继续', tone: 'blue' },
};

const RETRY_RESULT_META: Record<string, { label: string; tone: string }> = {
  已提交: { label: '已提交', tone: 'green' },
  fail: { label: '失败', tone: 'red' },
  partial: { label: '部分失败', tone: 'amber' },
  success: { label: '成功', tone: 'green' },
  成功: { label: '成功', tone: 'green' },
  恢复: { label: '已恢复', tone: 'green' },
  已恢复: { label: '已恢复', tone: 'green' },
};

function retryKindMeta(kind: string): { label: string; tone: string } {
  return RETRY_KIND_META[kind] || { label: kind || '-', tone: 'slate' };
}

function retryResultMeta(result: string): { label: string; tone: string } {
  const key = result.trim();
  if (RETRY_RESULT_META[key]) return RETRY_RESULT_META[key];
  if (/成功|恢复|已提交/.test(key)) return { label: key, tone: 'green' };
  if (/失败|错误|超时/.test(key)) return { label: key, tone: 'red' };
  return { label: key, tone: 'amber' };
}

const TASK_STATUS_OPTIONS = [
  { value: '0', label: '排队中' },
  { value: '1', label: '归档中' },
  { value: '4', label: '已暂停' },
  { value: '2', label: '已完成' },
  { value: '3', label: '失败' },
  { value: '5', label: '已取消' },
];

const IMPORT_FOXMAIL_TIP =
  '把所选归档导入本机 Foxmail；Windows 会先写入备份库并通过本机只读服务自动收取，macOS 会生成独立账号并重启 Foxmail';

export default function TasksPage({
  prefill,
  onConsumePrefill,
}: {
  prefill: TaskPrefill | null;
  onConsumePrefill: () => void;
}) {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [form, setForm] = useState<FormState>(defaultForm);
  const [selectedFolders, setSelectedFolders] = useState<string[]>([]);
  const [estSize, setEstSize] = useState(0);
  const [estSeconds, setEstSeconds] = useState(0);
  const [expanded, setExpanded] = useState<Set<string>>(new Set());
  const [foldersData, setFoldersData] = useState<Record<string, FolderProgress[]>>({});
  const [retryTask, setRetryTask] = useState<Task | null>(null);
  const [retryForm, setRetryForm] = useState<FormState>(defaultForm);
  const [retryLogTask, setRetryLogTask] = useState<Task | null>(null);
  const [deleteTask, setDeleteTask] = useState<Task | null>(null);
  const [deleteFiles, setDeleteFiles] = useState(false);
  const [deleteAllOpen, setDeleteAllOpen] = useState(false);
  const [deleteAllFiles, setDeleteAllFiles] = useState(false);
  const [restoreOpen, setRestoreOpen] = useState(false);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [importTargets, setImportTargets] = useState<Task[] | null>(null);
  const [packageTargets, setPackageTargets] = useState<Task[] | null>(null);
  const [packageMode, setPackageMode] = useState<'download' | 'save'>('download');
  const [qMailbox, setQMailbox] = useState('');
  const [qStatus, setQStatus] = useState('');
  const [debouncedMailbox, setDebouncedMailbox] = useState('');
  const lastPrefill = useRef<TaskPrefill | null>(null);

  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedMailbox(qMailbox.trim()), 250);
    return () => window.clearTimeout(timer);
  }, [qMailbox]);

  const { data: tasksData } = useQuery({
    queryKey: ['tasks', debouncedMailbox, qStatus],
    queryFn: () =>
      api<{ items: Task[] }>(
        '/archive/tasks' + qs({ size: 200, mailbox: debouncedMailbox, status: qStatus })
      ),
    refetchInterval: 4000,
  });
  const { data: overview } = useQuery({
    queryKey: ['overview'],
    queryFn: () => api<Overview>('/overview'),
  });
  const { data: retriesData, isFetching: retriesLoading } = useQuery({
    queryKey: ['retries', retryLogTask?.id],
    queryFn: () => api<{ items: RetryRecord[] }>(`/archive/tasks/${retryLogTask!.id}/retries`),
    enabled: !!retryLogTask,
  });
  const {
    data: deletedData,
    refetch: refetchDeleted,
    isFetching: deletedLoading,
  } = useQuery({
    queryKey: ['deletedArchives'],
    queryFn: () => api<{ items: DeletedArchive[] }>('/archive/deleted'),
  });
  const tasks = tasksData?.items || [];
  const deletedItems = deletedData?.items || [];
  const isWin = overview?.is_win ?? true;
  const backupDir = overview?.backup_dir || '';
  const filtering = !!debouncedMailbox || !!qStatus;
  const pickable = tasks.filter(t => t.status === '2' && !!t.zip_path);
  const selectedIds = Array.from(picked);
  const selectedTasks = tasks.filter(t => picked.has(t.id));
  const allPicked = pickable.length > 0 && pickable.every(t => picked.has(t.id));

  useEffect(() => {
    const valid = new Set(
      (tasksData?.items || []).filter(t => t.status === '2' && !!t.zip_path).map(t => t.id)
    );
    setPicked(prev => {
      let changed = false;
      const next = new Set<string>();
      for (const id of prev) {
        if (valid.has(id)) next.add(id);
        else changed = true;
      }
      return changed ? next : prev;
    });
  }, [tasksData]);

  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ['tasks'] });
    qc.invalidateQueries({ queryKey: ['overview'] });
  };

  const createMut = useMutation({
    mutationFn: () =>
      api<Task>('/archive/tasks', {
        body: {
          mailbox: form.mailbox.trim(),
          password: form.password,
          host: form.host.trim(),
          port: Number(form.port) || 993,
          folders: selectedFolders.length > 0 ? selectedFolders : undefined,
          est_size: estSize || undefined,
          est_seconds: estSeconds || undefined,
        },
      }),
    onSuccess: () => {
      toast('任务已提交，开始排队归档', 'ok');
      setForm(f => ({ ...f, mailbox: '', password: '' }));
      setSelectedFolders([]);
      setEstSize(0);
      setEstSeconds(0);
      lastPrefill.current = null;
      onConsumePrefill();
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const prefillMut = useMutation({
    mutationFn: (p: TaskPrefill) =>
      api<Task>('/archive/tasks', {
        body: {
          mailbox: p.mailbox.trim(),
          password: p.password,
          host: p.host.trim(),
          port: Number(p.port) || 993,
          folders: p.folders,
          est_size: p.est_size || undefined,
          est_seconds: p.est_seconds || undefined,
        },
      }),
    onSuccess: (_task, p) => {
      toast(`已开始归档：${p.mailbox}`, 'ok');
      setForm(f => ({ ...f, mailbox: '', password: '' }));
      setSelectedFolders([]);
      setEstSize(0);
      setEstSeconds(0);
      lastPrefill.current = null;
      onConsumePrefill();
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  useEffect(() => {
    if (!prefill || prefill === lastPrefill.current) return;
    lastPrefill.current = prefill;
    setForm({
      mailbox: prefill.mailbox,
      password: prefill.password,
      host: prefill.host,
      port: prefill.port,
    });
    setSelectedFolders(prefill.folders || []);
    setEstSize(prefill.est_size || 0);
    setEstSeconds(prefill.est_seconds || 0);
    onConsumePrefill();
    prefillMut.mutate(prefill);
  }, [prefill]); // eslint-disable-line react-hooks/exhaustive-deps

  const actionMut = useMutation({
    mutationFn: (v: { id: string; action: string; body?: unknown }) =>
      api(`/archive/tasks/${v.id}/${v.action}`, { method: 'POST', body: v.body ?? {} }),
    onSuccess: () => invalidate(),
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const retryMut = useMutation({
    mutationFn: () =>
      api<Task>(`/archive/tasks/${retryTask?.id}/retry`, {
        body: {
          password: retryForm.password,
          host: retryForm.host.trim(),
          port: Number(retryForm.port) || 0,
        },
      }),
    onSuccess: () => {
      toast('已重新提交，将从已下载的地方继续', 'ok');
      setRetryTask(null);
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const deleteMut = useMutation({
    mutationFn: () =>
      api(`/archive/tasks/${deleteTask?.id}/delete`, {
        method: 'POST',
        body: { delete_files: deleteFiles },
      }),
    onSuccess: () => {
      toast(
        deleteFiles ? '任务及归档包已删除' : '任务已删除，保留的归档包可在「恢复已删除归档」中找回',
        'ok'
      );
      setDeleteTask(null);
      deleteFoldersState();
      invalidate();
      qc.invalidateQueries({ queryKey: ['browseTasks'] });
      qc.invalidateQueries({ queryKey: ['deletedArchives'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const deleteAllMut = useMutation({
    mutationFn: async () => {
      const failures: string[] = [];
      let removed = 0;
      for (const t of selectedTasks) {
        try {
          await api(`/archive/tasks/${t.id}/delete`, {
            method: 'POST',
            body: { delete_files: deleteAllFiles },
          });
          removed++;
        } catch (e) {
          failures.push(`${t.mailbox}：${(e as Error).message}`);
        }
      }
      return { removed, failures };
    },
    onSuccess: res => {
      if (res.failures.length > 0) {
        toast(
          `已删除 ${res.removed} 条，${res.failures.length} 条失败：${res.failures[0]}`,
          res.removed > 0 ? 'info' : 'err'
        );
      } else {
        toast(
          deleteAllFiles
            ? `已删除所选 ${res.removed} 条记录及归档包`
            : `已删除所选 ${res.removed} 条记录，归档包可在「恢复已删除归档」中找回`,
          'ok'
        );
      }
      setDeleteAllOpen(false);
      setDeleteAllFiles(false);
      setPicked(new Set());
      setFoldersData({});
      invalidate();
      qc.invalidateQueries({ queryKey: ['browseTasks'] });
      qc.invalidateQueries({ queryKey: ['deletedArchives'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const restoreMut = useMutation({
    mutationFn: (ids: string[]) =>
      api<{ restored: number; failed: { id: string; error: string }[] }>(
        '/archive/deleted/restore',
        {
          body: { ids },
        }
      ),
    onSuccess: res => {
      const failed = res.failed || [];
      if (failed.length > 0) {
        toast(
          `已恢复 ${res.restored} 条，${failed.length} 条失败：${failed[0].error}`,
          res.restored > 0 ? 'info' : 'err'
        );
      } else {
        toast(`已恢复 ${res.restored} 条归档记录`, 'ok');
      }
      if (res.restored > 0) setRestoreOpen(false);
      invalidate();
      qc.invalidateQueries({ queryKey: ['browseTasks'] });
      qc.invalidateQueries({ queryKey: ['deletedArchives'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const openRestoreModal = () => {
    setRestoreOpen(true);
    refetchDeleted();
  };

  const deleteFoldersState = () => {
    if (deleteTask) {
      setFoldersData(m => {
        const n = { ...m };
        delete n[deleteTask.id];
        return n;
      });
    }
  };

  const saveProfileMut = useMutation({
    mutationFn: (ids: string[]) =>
      api<{ items: unknown[]; backup_dir: string }>('/archive/foxmail-package/save', {
        body: { ids },
      }),
    onSuccess: res => {
      toast(`已保存 ${res.items.length} 个 Foxmail 账号档案到备份库`, 'ok');
      setPackageTargets(null);
      qc.invalidateQueries({ queryKey: ['vaultState'] });
      qc.invalidateQueries({ queryKey: ['pushState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const importMut = useMutation({
    mutationFn: (ids: string[]) =>
      api<{
        items: unknown[];
        report?: {
          created: number;
          skipped: number;
          failed: number;
          opened?: boolean;
          open_error?: string;
        } | null;
      }>('/archive/import-foxmail', { body: { ids } }),
    onSuccess: (res, ids) => {
      const report = res.report;
      if (report) {
        if (report.open_error) {
          toast(`已导入 ${report.created} 个账号，但${report.open_error}`, 'warn');
        } else if (report.failed > 0) {
          toast(
            `导入完成：成功 ${report.created}，跳过 ${report.skipped}，失败 ${report.failed}`,
            'warn'
          );
        } else if (report.created === 0 && report.skipped > 0) {
          toast(`所选 ${report.skipped} 个账号已存在于 Foxmail，未重复创建`, 'info');
        } else if (report.created === 0) {
          toast('没有可导入的账号', 'info');
        } else {
          toast(`已导入 ${report.created} 个账号到 Foxmail，将通过本机只读服务自动收取`, 'ok');
        }
      } else {
        toast(
          ids.length > 1
            ? `已导入 ${ids.length} 个账号到 Foxmail（如未安装会提示）`
            : '已生成账号档案并重启 Foxmail（如未安装会提示）',
          'ok'
        );
      }
      setImportTargets(null);
      setPicked(prev => {
        const next = new Set(prev);
        ids.forEach(id => next.delete(id));
        return next;
      });
      invalidate();
      qc.invalidateQueries({ queryKey: ['vaultState'] });
      qc.invalidateQueries({ queryKey: ['pushState'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const toggleFolders = async (t: Task) => {
    const next = new Set(expanded);
    if (next.has(t.id)) {
      next.delete(t.id);
      setExpanded(next);
      return;
    }
    next.add(t.id);
    setExpanded(next);
    try {
      const r = await api<{ items: FolderProgress[] }>(`/archive/tasks/${t.id}/folders`);
      setFoldersData(m => ({ ...m, [t.id]: r.items || [] }));
    } catch (e) {
      toast((e as Error).message, 'err');
    }
  };

  // refresh expanded folder progress when task list refreshes
  useEffect(() => {
    if (expanded.size === 0) return;
    let cancelled = false;
    const ids = Array.from(expanded);
    Promise.all(
      ids.map(async id => {
        try {
          const r = await api<{ items: FolderProgress[] }>(`/archive/tasks/${id}/folders`);
          return [id, r.items || []] as const;
        } catch {
          return [id, null] as const;
        }
      })
    ).then(pairs => {
      if (cancelled) return;
      setFoldersData(m => {
        const n = { ...m };
        for (const [id, items] of pairs) if (items) n[id] = items;
        return n;
      });
    });
    return () => {
      cancelled = true;
    };
  }, [tasksData]); // eslint-disable-line react-hooks/exhaustive-deps

  const submit = (e: React.FormEvent) => {
    e.preventDefault();
    if (!form.mailbox.trim() || !form.password) {
      toast('请填写邮箱地址和密码', 'err');
      return;
    }
    createMut.mutate();
  };

  const download = (id: string, kind: 'zip' | 'foxmail') => {
    if (kind === 'foxmail') toast('正在生成 Foxmail 档案包，大邮箱可能需要几十秒…', 'info');
    window.location.href = `/api/archive/tasks/${id}/download?kind=${kind}`;
  };

  const downloadFoxmailPackage = (ids: string[]) => {
    if (ids.length === 0) return;
    toast('正在生成 Foxmail 档案包，大邮箱可能需要几十秒…', 'info');
    window.location.href = `/api/archive/foxmail-package?ids=${encodeURIComponent(ids.join(','))}`;
  };

  const openFoxmailPackage = (targets: Task[]) => {
    if (targets.length === 0) return;
    setPackageMode('download');
    setPackageTargets(targets);
  };

  const confirmFoxmailPackage = () => {
    if (!packageTargets) return;
    if (packageMode === 'save') {
      saveProfileMut.mutate(packageTargets.map(t => t.id));
      return;
    }
    const ids = packageTargets.map(t => t.id);
    setPackageTargets(null);
    if (ids.length === 1) download(ids[0], 'foxmail');
    else downloadFoxmailPackage(ids);
  };

  const togglePicked = (id: string) => {
    setPicked(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  const toggleAllPicked = () => {
    setPicked(allPicked ? new Set() : new Set(pickable.map(t => t.id)));
  };

  const packageRestoreButtons = (
    <>
      <Tooltip content="生成 Foxmail 账号目录包（含 messages.db）；可下载 zip 或直接保存到备份库，之后通过「灌入 Foxmail」导入">
        <Button
          size="sm"
          variant="softPurple"
          disabled={selectedIds.length === 0}
          onClick={() => openFoxmailPackage(selectedTasks)}
        >
          下载 Foxmail 档案包（{selectedIds.length}）
        </Button>
      </Tooltip>
      <Tooltip content="恢复删除任务记录时保留了 zip 的归档">
        <Button
          size="sm"
          variant="softSuccess"
          disabled={deletedItems.length === 0}
          onClick={openRestoreModal}
        >
          恢复已删除归档（{deletedItems.length}）
        </Button>
      </Tooltip>
    </>
  );

  let lastError = '';
  void lastError;

  return (
    <div className="space-y-4">
      <Card
        title="提交归档任务"
        extra={
          <span className="text-xs text-fg-muted">
            同一邮箱同时只跑一个任务；多个邮箱在「批量归档」里一次提交排队
          </span>
        }
      >
        {selectedFolders.length > 0 && (
          <div className="mb-3 rounded-lg border border-blue-200 dark:border-blue-800 bg-blue-50 dark:bg-blue-950/50 px-3 py-2 text-xs text-blue-800 dark:text-blue-200">
            已按预检选区提交：<b>{selectedFolders.length}</b> 个文件夹
            {estSize > 0 && (
              <>
                {' '}
                · 预估 {fmtSize(estSize)}
                {estSeconds > 0 && <> · 预计约 {fmtDuration(estSeconds)}</>}
              </>
            )}
          </div>
        )}
        <form onSubmit={submit} className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
          <Field label="邮箱地址">
            <Input
              value={form.mailbox}
              onChange={e => setForm({ ...form, mailbox: e.target.value })}
              placeholder="例如 zhangsan@example.com"
              autoComplete="off"
            />
          </Field>
          <Field label="密码 / 客户端授权码" hint="仅本次任务内存中使用，不保存、不写日志">
            <Input
              type="password"
              value={form.password}
              onChange={e => setForm({ ...form, password: e.target.value })}
              placeholder="邮箱密码或授权码"
              autoComplete="off"
            />
          </Field>
          <Field label="IMAP 服务器">
            <Input
              value={form.host}
              onChange={e => setForm({ ...form, host: e.target.value })}
              autoComplete="off"
            />
          </Field>
          <Field label="端口">
            <Input
              type="number"
              value={form.port}
              onChange={e => setForm({ ...form, port: Number(e.target.value) })}
            />
          </Field>
          <div className="md:col-span-2 xl:col-span-4">
            <Button
              type="submit"
              variant="primary"
              disabled={createMut.isPending || prefillMut.isPending}
            >
              {prefillMut.isPending
                ? '正在开始归档…'
                : createMut.isPending
                  ? '提交中…'
                  : '开始归档'}
            </Button>
          </div>
        </form>
      </Card>

      <Card
        title={`归档记录（${tasks.length}）`}
        extra={
          <div className="flex flex-nowrap items-center gap-2">
            <div className="w-48 shrink-0">
              <Input
                value={qMailbox}
                onChange={e => setQMailbox(e.target.value)}
                placeholder="按邮箱搜索"
                aria-label="按邮箱搜索"
                className="h-9 w-full text-xs"
              />
            </div>
            <SelectMenu
              value={qStatus}
              options={TASK_STATUS_OPTIONS}
              onChange={setQStatus}
              ariaLabel="全部状态"
              placeholder="全部状态"
              clearable
              className="w-32 shrink-0 text-xs"
            />
          </div>
        }
      >
        {tasks.length === 0 ? (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-end gap-2 rounded-lg border border-slate-200 bg-slate-50/60 px-3 py-2 dark:border-slate-700 dark:bg-slate-800/40">
              {packageRestoreButtons}
              <Tooltip content={IMPORT_FOXMAIL_TIP}>
                <Button
                  size="sm"
                  variant="primary"
                  disabled={selectedIds.length === 0 || importMut.isPending}
                  onClick={() => setImportTargets(selectedTasks)}
                >
                  导入 Foxmail（{selectedIds.length}）
                </Button>
              </Tooltip>
              <Button
                size="sm"
                variant="softDanger"
                disabled={selectedIds.length === 0 || deleteAllMut.isPending}
                onClick={() => {
                  setDeleteAllFiles(false);
                  setDeleteAllOpen(true);
                }}
              >
                {deleteAllMut.isPending ? '删除中…' : `全部删除（${selectedIds.length}）`}
              </Button>
            </div>
            <Empty
              text={
                filtering
                  ? '没有符合条件的归档记录'
                  : '还没有归档任务。填写上面的邮箱和密码开始第一个任务。'
              }
            />
          </div>
        ) : (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-slate-200 bg-slate-50/60 px-3 py-2 dark:border-slate-700 dark:bg-slate-800/40">
              <div className="flex flex-wrap items-center gap-3 text-xs text-fg-secondary">
                <label className="flex cursor-pointer items-center gap-1.5">
                  <input
                    type="checkbox"
                    className="h-3.5 w-3.5 accent-blue-600"
                    checked={allPicked}
                    disabled={pickable.length === 0}
                    onChange={toggleAllPicked}
                  />
                  全选已完成（{pickable.length}）
                </label>
                {selectedIds.length > 0 && (
                  <span className="text-fg-muted">
                    已选 {selectedIds.length} 个员工，导入后 Foxmail 左侧会出现 {selectedIds.length}{' '}
                    个独立账号
                  </span>
                )}
              </div>
              <div className="flex flex-wrap items-center gap-2">
                {packageRestoreButtons}
                <Tooltip content={IMPORT_FOXMAIL_TIP}>
                  <Button
                    size="sm"
                    variant="primary"
                    disabled={selectedIds.length === 0 || importMut.isPending}
                    onClick={() => setImportTargets(selectedTasks)}
                  >
                    导入 Foxmail（{selectedIds.length}）
                  </Button>
                </Tooltip>
                <Button
                  size="sm"
                  variant="softDanger"
                  disabled={selectedIds.length === 0 || deleteAllMut.isPending}
                  onClick={() => {
                    setDeleteAllFiles(false);
                    setDeleteAllOpen(true);
                  }}
                >
                  {deleteAllMut.isPending ? '删除中…' : `全部删除（${selectedIds.length}）`}
                </Button>
              </div>
            </div>
            {tasks.map(t => {
              const pct = taskPercent(t);
              const isExpanded = expanded.has(t.id);
              const fRows = foldersData[t.id] || [];
              const status = t.status;
              const interrupted =
                status === '3' && !!t.error_msg && t.error_msg.includes('任务已中断');
              const active = status === '1';
              const zipReady = (status === '2' || status === '5') && !!t.zip_path;
              const canPick = status === '2' && !!t.zip_path;
              const elapsed = taskElapsedSeconds(t);
              const timeParts: string[] = [];
              if (t.create_time && t.create_time !== t.start_time) {
                timeParts.push(`创建 ${t.create_time}`);
              }
              if (t.start_time) timeParts.push(`开始 ${t.start_time}`);
              if (t.end_time) timeParts.push(`结束 ${t.end_time}`);
              if (elapsed !== null) timeParts.push(`耗时 ${fmtDuration(elapsed)}`);
              const hasZipSize = t.total_size > 0;
              const hasEstSize = t.est_size > 0;
              const hasMailCounts = t.mail_count > 0;
              const statItems: { key: string; value: string; hint: string }[] = [];
              if (hasZipSize) {
                if (hasEstSize) {
                  statItems.push({
                    key: 'progress',
                    value: `${fmtSize(t.done_size)} / ${fmtSize(t.est_size)}`,
                    hint: '已下载大小 / 预估总大小',
                  });
                  statItems.push({
                    key: 'zip',
                    value: `${fmtSize(t.total_size)} / ${fmtSize(t.est_size)}`,
                    hint: '实际打包大小 / 预估总大小',
                  });
                } else {
                  statItems.push({
                    key: 'progress',
                    value: fmtSize(t.done_size),
                    hint: '已下载大小',
                  });
                  statItems.push({
                    key: 'zip',
                    value: fmtSize(t.total_size),
                    hint: '实际打包大小',
                  });
                }
              } else if (hasEstSize) {
                statItems.push({
                  key: 'progress',
                  value: `${fmtSize(t.done_size)} / ${fmtSize(t.est_size)}`,
                  hint: '已下载大小 / 预估总大小',
                });
              }
              if (hasMailCounts) {
                statItems.push({
                  key: 'mails',
                  value: `${t.done_count}/${t.mail_count} 封`,
                  hint: '已下载封数 / 总封数',
                });
              }
              return (
                <div
                  key={t.id}
                  className="rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 p-4"
                >
                  <div className="flex flex-wrap items-start justify-between gap-3">
                    <div className="flex min-w-0 items-start gap-2.5">
                      <label
                        className="mt-0.5 flex shrink-0 items-center"
                        title={
                          canPick
                            ? '选择用于批量导出 / 导入'
                            : '只有已完成且含归档包的任务才能批量导出或导入'
                        }
                      >
                        <input
                          type="checkbox"
                          className="h-4 w-4 accent-blue-600"
                          disabled={!canPick}
                          checked={picked.has(t.id)}
                          onChange={() => togglePicked(t.id)}
                          aria-label={`选择 ${t.mailbox}`}
                        />
                      </label>
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <Tooltip
                            content={t.zip_path || t.archive_dir}
                            align="start"
                            fluid
                          >
                            <span className="cursor-help font-mono text-sm font-semibold text-fg">
                              {t.mailbox}
                            </span>
                          </Tooltip>
                          <Badge tone={interrupted ? 'amber' : statusTone(status)}>
                            {interrupted ? '已中断' : TASK_STATUS_LABEL[status] || status}
                          </Badge>
                          {t.folder_count > 0 && (
                            <Badge tone="blue">{t.folder_count} 个文件夹</Badge>
                          )}
                          {t.mail_count > 0 && <Badge tone="purple">{t.mail_count} 封</Badge>}
                          {t.retry_count > 0 && (
                            <Badge tone="amber">已继续 {t.retry_count} 次</Badge>
                          )}
                        </div>
                        <div className="mt-1 text-xs text-fg-muted">{timeParts.join(' · ')}</div>
                      </div>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      {status === '0' && (
                        <Button
                          size="sm"
                          variant="softDanger"
                          onClick={() => actionMut.mutate({ id: t.id, action: 'cancel' })}
                        >
                          取消
                        </Button>
                      )}
                      {status === '1' && (
                        <>
                          <Button
                            size="sm"
                            variant="softAmber"
                            onClick={() => actionMut.mutate({ id: t.id, action: 'pause' })}
                          >
                            暂停
                          </Button>
                          <Button
                            size="sm"
                            variant="softDanger"
                            onClick={() => actionMut.mutate({ id: t.id, action: 'cancel' })}
                          >
                            取消
                          </Button>
                        </>
                      )}
                      {status === '4' && (
                        <>
                          <Button
                            size="sm"
                            variant="primary"
                            onClick={() => actionMut.mutate({ id: t.id, action: 'resume' })}
                          >
                            恢复
                          </Button>
                          <Button
                            size="sm"
                            variant="softDanger"
                            onClick={() => actionMut.mutate({ id: t.id, action: 'cancel' })}
                          >
                            取消
                          </Button>
                        </>
                      )}
                      {zipReady && (
                        <>
                          <Tooltip content="原始归档包（分层 .eml + 清单 + 结构 + 说明），用于存档或手动导入 Outlook / Foxmail">
                            <Button
                              size="sm"
                              variant="primary"
                              onClick={() => download(t.id, 'zip')}
                            >
                              下载 zip
                            </Button>
                          </Tooltip>
                          <Tooltip content="Foxmail 账号目录包（含 messages.db）；可下载 zip 或直接保存到备份库，之后通过「灌入 Foxmail」导入">
                            <Button
                              size="sm"
                              variant="primary"
                              onClick={() => openFoxmailPackage([t])}
                            >
                              Foxmail 档案
                            </Button>
                          </Tooltip>
                          <Tooltip
                            content={
                              isWin
                                ? '把该归档写入备份库，再通过「灌入 Foxmail」创建本地 IMAP 账号并自动收取'
                                : '把该归档生成独立 Foxmail 账号并导入本机 Foxmail'
                            }
                          >
                            <Button
                              size="sm"
                              variant="softSuccess"
                              disabled={importMut.isPending}
                              onClick={() => setImportTargets([t])}
                            >
                              导入 Foxmail
                            </Button>
                          </Tooltip>
                          <Button
                            size="sm"
                            variant="softAmber"
                            onClick={() => actionMut.mutate({ id: t.id, action: 'reveal' })}
                          >
                            定位
                          </Button>
                        </>
                      )}
                      {(status === '3' ||
                        status === '5' ||
                        (status === '2' && t.fail_count > 0)) && (
                        <Button
                          size="sm"
                          variant="primary"
                          onClick={() => {
                            setRetryTask(t);
                            setRetryForm({
                              mailbox: t.mailbox,
                              password: '',
                              host: t.imap_host || 'imap.exmail.qq.com',
                              port: t.imap_port || 993,
                            });
                          }}
                        >
                          继续
                        </Button>
                      )}
                      {t.retry_count > 0 && (
                        <Button
                          size="sm"
                          variant="softPurple"
                          onClick={() => setRetryLogTask(t)}
                        >
                          继续记录
                        </Button>
                      )}
                      {['2', '3', '5'].includes(status) && (
                        <Button
                          size="sm"
                          variant="softDanger"
                          onClick={() => {
                            setDeleteTask(t);
                            setDeleteFiles(false);
                          }}
                        >
                          删除
                        </Button>
                      )}
                    </div>
                  </div>

                  {(status === '1' ||
                    status === '4' ||
                    status === '2' ||
                    status === '5' ||
                    status === '3') && (
                    <div className="mt-3">
                      <div className="mb-1 flex flex-wrap items-center justify-between gap-2 text-xs text-fg-muted">
                        <span>
                          {statItems.length > 0 && (
                            <span className="inline-flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
                              {statItems.map((item, idx) => (
                                <Fragment key={item.key}>
                                  {idx > 0 && <span className="text-fg-muted">·</span>}
                                  <Tooltip content={item.hint}>
                                    <span className="cursor-help border-b border-dashed border-slate-300/80 dark:border-slate-600/80">
                                      {item.value}
                                    </span>
                                  </Tooltip>
                                </Fragment>
                              ))}
                            </span>
                          )}
                          {t.fail_count > 0 && status !== '3' && (
                            <span className="ml-2 text-amber-600 dark:text-amber-400">
                              · {t.fail_count} 封没下到
                            </span>
                          )}
                        </span>
                        <span className="font-medium text-fg">{pct.toFixed(0)}%</span>
                      </div>
                      <ProgressBar
                        value={pct}
                        tone={
                          status === '2'
                            ? 'green'
                            : interrupted
                              ? 'amber'
                              : status === '3'
                                ? 'red'
                                : status === '4'
                                  ? 'amber'
                                  : 'blue'
                        }
                      />
                      {t.current_folder && active && (
                        <div className="mt-1 text-xs text-fg-muted">当前：{t.current_folder}</div>
                      )}
                      {t.error_msg && (
                        <div
                          className={
                            'mt-2 rounded-md px-2.5 py-1.5 text-xs leading-relaxed ' +
                            (status === '3' && !interrupted
                              ? 'bg-red-50 dark:bg-red-950/40 text-red-700 dark:text-red-300'
                              : 'bg-amber-50 dark:bg-amber-950/40 text-amber-700 dark:text-amber-300')
                          }
                        >
                          {t.error_msg}
                        </div>
                      )}
                      {t.foxmail_profile && (
                        <div className="mt-2 text-xs text-emerald-700 dark:text-emerald-300">
                          已导入 Foxmail：{t.foxmail_profile}（{t.foxmail_time}，{t.foxmail_mails}{' '}
                          封）
                        </div>
                      )}
                    </div>
                  )}

                  {(status === '1' ||
                    status === '2' ||
                    status === '4' ||
                    status === '3' ||
                    status === '5') && (
                    <div className="mt-2">
                      <button
                        className="text-xs font-medium text-blue-600 dark:text-blue-400 hover:underline"
                        onClick={() => toggleFolders(t)}
                      >
                        {isExpanded ? '收起各文件夹进度' : '各文件夹进度'}
                      </button>
                      {isExpanded && (
                        <div className="mt-2 space-y-1.5 rounded-lg bg-slate-50 dark:bg-slate-800/60 p-3">
                          {fRows.length === 0 && (
                            <div className="text-xs text-fg-muted">
                              暂无文件夹统计（任务可能还未开始或未统计到）。
                            </div>
                          )}
                          {fRows.map(f => {
                            const fp =
                              f.mail_total > 0
                                ? f.size_total > 0
                                  ? (f.size_done / f.size_total) * 100
                                  : (f.mail_done / f.mail_total) * 100
                                : 0;
                            return (
                              <div
                                key={f.raw}
                                className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-3 gap-y-1"
                              >
                                <div className="truncate text-xs text-fg-secondary">
                                  {f.display || f.raw}
                                </div>
                                <div className="whitespace-nowrap text-xs tabular-nums text-fg-muted">
                                  {f.mail_done}/{f.mail_total} 封 · {fmtSize(f.size_done)}/
                                  {fmtSize(f.size_total)}
                                </div>
                                <div className="col-span-2">
                                  <ProgressBar
                                    value={fp}
                                    className="h-1.5"
                                    tone={fp >= 100 ? 'green' : 'blue'}
                                  />
                                </div>
                              </div>
                            );
                          })}
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Modal
        open={!!retryTask}
        title={`继续归档 · ${retryTask?.mailbox || ''}`}
        onClose={() => setRetryTask(null)}
        footer={
          <>
            <Button onClick={() => setRetryTask(null)}>取消</Button>
            <Button
              variant="primary"
              disabled={!retryForm.password || retryMut.isPending}
              onClick={() => retryMut.mutate()}
            >
              {retryMut.isPending ? '提交中…' : '开始继续'}
            </Button>
          </>
        }
      >
        <p className="mb-3 text-sm leading-relaxed text-fg-secondary">
          出于安全考虑，邮箱密码不会保存。继续归档需要重新输入密码；已下载的邮件会自动跳过，只补抓没下到的部分，完成后才会生成归档包。
        </p>
        <div className="space-y-3">
          <Field label="邮箱密码 / 授权码">
            <Input
              type="password"
              value={retryForm.password}
              onChange={e => setRetryForm({ ...retryForm, password: e.target.value })}
              autoComplete="off"
              autoFocus
            />
          </Field>
          <div className="grid grid-cols-2 gap-3">
            <Field label="IMAP 服务器">
              <Input
                value={retryForm.host}
                onChange={e => setRetryForm({ ...retryForm, host: e.target.value })}
              />
            </Field>
            <Field label="端口">
              <Input
                type="number"
                value={retryForm.port}
                onChange={e => setRetryForm({ ...retryForm, port: Number(e.target.value) })}
              />
            </Field>
          </div>
        </div>
      </Modal>

      <Modal
        open={!!retryLogTask}
        title={`继续记录 · ${retryLogTask?.mailbox || ''}`}
        width="max-w-5xl"
        onClose={() => setRetryLogTask(null)}
        footer={<Button onClick={() => setRetryLogTask(null)}>关闭</Button>}
      >
        {retriesLoading ? (
          <Empty text="加载中…" />
        ) : !retriesData?.items?.length ? (
          <Empty text="暂无继续/重试明细（旧版本手动继续未写入记录，可能继续后直接完成）" />
        ) : (
          <div className="max-h-[60vh] overflow-auto rounded-lg border border-slate-200 dark:border-slate-700">
            <table className="w-full min-w-[860px] table-fixed text-center text-xs">
              <colgroup>
                <col className="w-[150px]" />
                <col className="w-[72px]" />
                <col className="w-[220px]" />
                <col className="w-[76px]" />
                <col className="w-[88px]" />
                <col />
              </colgroup>
              <thead className="bg-slate-50 text-fg-muted dark:bg-slate-800/70">
                <tr>
                  <th className="whitespace-nowrap px-2.5 py-2 text-center font-medium">时间</th>
                  <th className="whitespace-nowrap px-2.5 py-2 text-center font-medium">类型</th>
                  <th className="whitespace-nowrap px-2.5 py-2 text-center font-medium">对象</th>
                  <th className="whitespace-nowrap px-2.5 py-2 text-center font-medium">第几次</th>
                  <th className="whitespace-nowrap px-2.5 py-2 text-center font-medium">结果</th>
                  <th className="whitespace-nowrap px-2.5 py-2 text-center font-medium">原因</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {(retriesData?.items || []).map(r => (
                  <tr key={r.id}>
                    <td className="whitespace-nowrap px-2.5 py-2 text-center font-mono text-[11px] text-fg-muted">
                      {r.at || '-'}
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2 text-center">
                      <Badge tone={retryKindMeta(r.kind).tone}>{retryKindMeta(r.kind).label}</Badge>
                    </td>
                    <td className="px-2.5 py-2 text-center">
                      <Tooltip content={r.target || '-'} wide className="w-full min-w-0">
                        <span className="block w-full min-w-0 truncate font-mono text-[11px] text-fg-secondary">
                          {r.target || '-'}
                        </span>
                      </Tooltip>
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2 text-center tabular-nums text-fg-muted">
                      {r.attempt} 次
                    </td>
                    <td className="whitespace-nowrap px-2.5 py-2 text-center">
                      {r.result ? (
                        <Badge tone={retryResultMeta(r.result).tone}>
                          {retryResultMeta(r.result).label}
                        </Badge>
                      ) : (
                        '-'
                      )}
                    </td>
                    <td className="px-2.5 py-2 text-center">
                      {r.message ? (
                        <Tooltip content={r.message} wide className="w-full min-w-0">
                          <span className="block w-full min-w-0 truncate text-[11px] text-fg-muted">
                            {r.message}
                          </span>
                        </Tooltip>
                      ) : (
                        '-'
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Modal>

      <Modal
        open={!!packageTargets}
        title={
          packageTargets && packageTargets.length === 1
            ? `Foxmail 档案 · ${packageTargets[0].mailbox}`
            : `下载 Foxmail 档案包（${packageTargets?.length || 0}）`
        }
        onClose={() => {
          if (!saveProfileMut.isPending) setPackageTargets(null);
        }}
        footer={
          <>
            <Button disabled={saveProfileMut.isPending} onClick={() => setPackageTargets(null)}>
              取消
            </Button>
            <Button
              variant="primary"
              disabled={saveProfileMut.isPending || (packageMode === 'save' && !backupDir)}
              onClick={confirmFoxmailPackage}
            >
              {saveProfileMut.isPending
                ? '保存中…'
                : packageMode === 'save'
                  ? '保存到备份库'
                  : '下载档案 zip'}
            </Button>
          </>
        }
      >
        <div className="space-y-3 text-sm leading-relaxed text-fg-secondary">
          <p>
            每个归档会生成一个 Foxmail 账号目录（含 <code>messages.db</code> 与 <code>Mail/</code>
            ），可导入 Foxmail 或放入备份库后通过「灌入 Foxmail」导入。
          </p>
          <div className="space-y-2.5 rounded-lg border border-slate-200 bg-slate-50/70 p-3 dark:border-slate-700 dark:bg-slate-800/50">
            <label className="flex cursor-pointer items-start gap-2">
              <input
                type="radio"
                name="foxmail-package-mode"
                className="mt-0.5 h-4 w-4 accent-blue-600"
                checked={packageMode === 'download'}
                onChange={() => setPackageMode('download')}
              />
              <span>
                <span className="block font-medium text-fg">下载 Foxmail 档案包（zip）</span>
                <span className="mt-0.5 block text-xs text-fg-muted">
                  自行选择保存位置；macOS 可解压到 Profiles，Windows 可解压到备份库后再灌入。
                </span>
              </span>
            </label>
            <label className="flex cursor-pointer items-start gap-2">
              <input
                type="radio"
                name="foxmail-package-mode"
                className="mt-0.5 h-4 w-4 accent-blue-600"
                checked={packageMode === 'save'}
                onChange={() => setPackageMode('save')}
              />
              <span>
                <span className="block font-medium text-fg">直接保存到备份库目录</span>
                <span className="mt-0.5 block text-xs text-fg-muted">
                  保存后可在「备份库」页看到账号，再通过「灌入 Foxmail」导入；同名目录不会覆盖。
                </span>
                <span className="mt-1 block break-all font-mono text-[11px] text-fg-muted">
                  {backupDir || '尚未设置备份库目录（请先到「设置」填写）'}
                </span>
              </span>
            </label>
          </div>
          <p className="text-xs text-fg-muted">
            压缩包内附「如何导入Foxmail.txt」，包含 macOS 与 Windows 两种导入方式说明。
          </p>
        </div>
      </Modal>

      <Confirm
        open={!!importTargets}
        title="导入 Foxmail"
        confirmText={importMut.isPending ? '导入中…' : `确认导入（${importTargets?.length || 0}）`}
        message={`将把以下 ${importTargets?.length || 0} 个归档导入本机 Foxmail：`}
        onCancel={() => {
          if (!importMut.isPending) setImportTargets(null);
        }}
        onConfirm={() => {
          if (!importTargets || importMut.isPending) return;
          importMut.mutate(importTargets.map(t => t.id));
        }}
      >
        <ul className="mt-2 max-h-48 space-y-1 overflow-auto text-xs font-mono text-fg-secondary">
          {(importTargets || []).map(t => (
            <li key={t.id}>· {t.mailbox}</li>
          ))}
        </ul>
        <p className="mt-3 text-xs leading-relaxed text-fg-muted">
          {isWin
            ? 'Windows 会先把归档账号写入备份库，再复用「灌入 Foxmail」自动创建独立账号并打开 Foxmail；同名真实账号不会被覆盖。'
            : '每个归档会在 Foxmail 生成独立账号，还原原文件夹结构；导入前会自动退出 Foxmail，完成后重新打开。同名真实账号不会被覆盖。'}
        </p>
      </Confirm>

      <Confirm
        open={!!deleteTask}
        title="删除归档任务"
        danger
        confirmText={deleteMut.isPending ? '删除中…' : '确认删除'}
        confirmDisabled={deleteMut.isPending}
        cancelDisabled={deleteMut.isPending}
        message={`将删除归档任务记录「${deleteTask?.mailbox || ''}」${
          deleteFiles
            ? '，并删除磁盘上的归档 zip，此操作不可撤销。'
            : '，归档 zip 会保留并可稍后恢复。'
        }`}
        onCancel={() => {
          if (!deleteMut.isPending) setDeleteTask(null);
        }}
        onConfirm={() => {
          if (deleteMut.isPending) return;
          deleteMut.mutate();
        }}
      >
        <label className="mt-3 flex cursor-pointer items-center gap-2 text-sm text-fg-secondary">
          <input
            type="checkbox"
            className="h-4 w-4 accent-red-600"
            checked={deleteFiles}
            onChange={e => setDeleteFiles(e.target.checked)}
          />
          同时删除磁盘上的归档 zip（不可恢复）
        </label>
        <p className="mt-2 text-xs leading-relaxed text-fg-muted">
          不勾选时只删除任务记录、保留归档 zip，并移入「恢复已删除归档」列表。
        </p>
      </Confirm>

      <Confirm
        open={deleteAllOpen}
        title="删除全部归档任务"
        danger
        confirmText={deleteAllMut.isPending ? '删除中…' : '确认删除'}
        confirmDisabled={deleteAllMut.isPending || selectedIds.length === 0}
        cancelDisabled={deleteAllMut.isPending}
        message={
          <>
            将删除所选的 {selectedIds.length} 条归档任务记录
            {deleteAllFiles
              ? '，并删除磁盘上的归档 zip，此操作不可撤销。'
              : '，归档 zip 会保留并可稍后恢复。'}
          </>
        }
        onCancel={() => {
          if (!deleteAllMut.isPending) setDeleteAllOpen(false);
        }}
        onConfirm={() => {
          if (deleteAllMut.isPending || selectedIds.length === 0) return;
          deleteAllMut.mutate();
        }}
      >
        <label className="mt-3 flex cursor-pointer items-center gap-2 text-sm text-fg-secondary">
          <input
            type="checkbox"
            className="h-4 w-4 accent-red-600"
            checked={deleteAllFiles}
            onChange={e => setDeleteAllFiles(e.target.checked)}
          />
          同时删除磁盘上的归档 zip（不可恢复）
        </label>
        <p className="mt-2 text-xs leading-relaxed text-fg-muted">
          不勾选时只删除任务记录、保留归档 zip，并移入「恢复已删除归档」列表。
        </p>
      </Confirm>

      <RestoreDeletedArchivesModal
        open={restoreOpen}
        items={deletedItems}
        loading={deletedLoading}
        restoring={restoreMut.isPending}
        onClose={() => setRestoreOpen(false)}
        onConfirm={ids => restoreMut.mutate(ids)}
      />
    </div>
  );
}
