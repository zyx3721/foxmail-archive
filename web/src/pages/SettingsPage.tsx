import { useEffect, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, SettingsData } from '../api';
import { Badge, Button, Card, Empty, Field, Input, useToast } from '../ui';

export default function SettingsPage() {
  const { toast } = useToast();
  const qc = useQueryClient();
  const { data } = useQuery({
    queryKey: ['settings'],
    queryFn: () => api<SettingsData>('/settings'),
  });
  const [form, setForm] = useState({ archive_dir: '', backup_dir: '', foxmail_root: '' });
  const [newRoot, setNewRoot] = useState('');

  useEffect(() => {
    if (data) {
      setForm({
        archive_dir: data.archive_dir || '',
        backup_dir: data.backup_dir || '',
        foxmail_root: data.foxmail_root || '',
      });
    }
  }, [data]);

  const invalidate = () => {
    qc.invalidateQueries({ queryKey: ['settings'] });
    qc.invalidateQueries({ queryKey: ['overview'] });
    qc.invalidateQueries({ queryKey: ['vaultState'] });
  };

  const saveMut = useMutation({
    mutationFn: () => api<SettingsData>('/settings', { method: 'PUT', body: form }),
    onSuccess: () => {
      toast('设置已保存', 'ok');
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const addRootMut = useMutation({
    mutationFn: (path: string) => api('/archive/roots', { body: { path } }),
    onSuccess: () => {
      toast('已登记归档根目录', 'ok');
      setNewRoot('');
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const setDefaultMut = useMutation({
    mutationFn: (archiveDir: string) =>
      api('/settings', { method: 'PUT', body: { archive_dir: archiveDir } }),
    onSuccess: (_res, archiveDir) => {
      toast(`已将 ${archiveDir} 设为默认归档目录`, 'ok');
      setForm(f => ({ ...f, archive_dir: archiveDir }));
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const cleanupMut = useMutation({
    mutationFn: () =>
      api<{ removed: string[]; roots: string[] }>('/archive/roots/cleanup', {
        method: 'POST',
        body: {},
      }),
    onSuccess: r => {
      toast(
        r.removed && r.removed.length > 0
          ? `已清理 ${r.removed.length} 个无效归档根`
          : '没有无效的归档根',
        'ok'
      );
      invalidate();
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  if (!data) return <Empty text="加载中…" />;
  const foxmailRootPlaceholder =
    data.foxmail_root_auto ||
    (data.foxmail_root
      ? '留空将自动探测 Foxmail 数据目录'
      : '当前未探测到 Foxmail 数据目录，请手动填写');

  return (
    <div className="space-y-4">
      <Card
        title="目录设置"
        extra={
          <span className="text-xs text-fg-muted">
            数据目录固定为程序同目录下的 data/，不随设置变化
          </span>
        }
      >
        <div className="grid gap-4 lg:grid-cols-3">
          <Field
            label="默认归档目录（新任务使用）"
            hint="必须填绝对路径，例如 D:\MailArchive；提交任务时会锁定当时的目录"
          >
            <Input
              value={form.archive_dir}
              onChange={e => setForm({ ...form, archive_dir: e.target.value })}
            />
          </Field>
          <Field
            label="备份库目录"
            hint="Foxmail 账号目录（messages.db + Mail/）的存放位置；必须绝对路径"
          >
            <Input
              value={form.backup_dir}
              onChange={e => setForm({ ...form, backup_dir: e.target.value })}
              placeholder="例如 D:\MailBackup"
            />
          </Field>
          <Field
            label="Foxmail 数据目录"
            hint="未设置时自动探测（已设置则直接读取）；Windows 是含 Storage\ 和 FMStorage.list 的目录，macOS 是含 Profiles\ 的目录"
          >
            <Input
              value={form.foxmail_root}
              onChange={e => setForm({ ...form, foxmail_root: e.target.value })}
              placeholder={foxmailRootPlaceholder}
            />
          </Field>
        </div>
        <div className="mt-3 flex items-center gap-2">
          <Button variant="primary" disabled={saveMut.isPending} onClick={() => saveMut.mutate()}>
            {saveMut.isPending ? '保存中…' : '保存设置'}
          </Button>
          <span className="text-xs text-fg-muted">
            修改后对新操作生效；历史任务仍按数据库中记录的原路径读取。
          </span>
        </div>
      </Card>

      <Card
        title="已登记的归档根目录"
        extra={
          <div className="flex items-center gap-2">
            <Button size="sm" disabled={cleanupMut.isPending} onClick={() => cleanupMut.mutate()}>
              清理无效目录
            </Button>
          </div>
        }
      >
        <div className="space-y-1.5">
          {(data.archive_roots || []).map(r => (
            <div
              key={r}
              className="flex items-center justify-between gap-2 rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-800/50 px-3 py-2"
            >
              <span className="break-all font-mono text-xs text-fg">{r}</span>
              {r === data.archive_dir ? (
                <Badge tone="blue">当前默认</Badge>
              ) : (
                <Button
                  size="sm"
                  variant="softSuccess"
                  disabled={setDefaultMut.isPending}
                  onClick={() => setDefaultMut.mutate(r)}
                >
                  设为默认
                </Button>
              )}
            </div>
          ))}
          {(data.archive_roots || []).length === 0 && <Empty text="还没有登记归档根目录" />}
        </div>
        <div className="mt-3 flex flex-wrap items-end gap-2">
          <Field
            label="登记另一个归档根目录（已有 zip 的历史目录可继续浏览/检索）"
            className="min-w-[320px] flex-1"
          >
            <Input
              value={newRoot}
              onChange={e => setNewRoot(e.target.value)}
              placeholder="例如 Y:\foxmail-archive-data\20261203"
            />
          </Field>
          <Button
            disabled={!newRoot.trim() || addRootMut.isPending}
            onClick={() => addRootMut.mutate(newRoot.trim())}
          >
            添加
          </Button>
        </div>
      </Card>
    </div>
  );
}
