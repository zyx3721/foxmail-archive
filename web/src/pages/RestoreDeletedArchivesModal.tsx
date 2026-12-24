import { useEffect, useState } from 'react';
import { DeletedArchive, fmtSize } from '../api';
import { Badge, Button, Empty, Modal } from '../ui';

export default function RestoreDeletedArchivesModal({
  open,
  items,
  loading,
  restoring,
  onClose,
  onConfirm,
}: {
  open: boolean;
  items: DeletedArchive[];
  loading: boolean;
  restoring: boolean;
  onClose: () => void;
  onConfirm: (ids: string[]) => void;
}) {
  const [picked, setPicked] = useState<Set<string>>(new Set());

  useEffect(() => {
    if (open) setPicked(new Set());
  }, [open]);

  const available = items.filter(d => !d.missing);
  const allPicked = available.length > 0 && available.every(d => picked.has(d.id));

  const toggle = (id: string) => {
    setPicked(prev => {
      const next = new Set(prev);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });
  };

  return (
    <Modal
      open={open}
      title={`恢复已删除的归档记录（${items.length}）`}
      width="max-w-4xl"
      onClose={() => {
        if (!restoring) onClose();
      }}
      footer={
        <>
          <Button disabled={restoring} onClick={onClose}>
            取消
          </Button>
          <Button
            variant="primary"
            disabled={picked.size === 0 || restoring}
            onClick={() => onConfirm(Array.from(picked))}
          >
            {restoring ? '恢复中…' : `恢复所选（${picked.size}）`}
          </Button>
        </>
      }
    >
      <p className="text-sm leading-relaxed text-fg-secondary">
        这里列出删除任务记录时保留了归档 zip
        的记录。恢复后会还原删除前的文件夹、封数、体积、文件夹进度与继续记录，不会重新下载邮件。
      </p>
      {loading && items.length === 0 ? (
        <Empty text="加载中…" />
      ) : items.length === 0 ? (
        <Empty text="没有可恢复的已删除归档记录" />
      ) : (
        <div className="mt-3">
          <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
            <label className="flex cursor-pointer items-center gap-1.5 text-xs text-fg-secondary">
              <input
                type="checkbox"
                className="h-3.5 w-3.5 accent-emerald-600"
                checked={allPicked}
                disabled={available.length === 0}
                onChange={() =>
                  setPicked(allPicked ? new Set() : new Set(available.map(d => d.id)))
                }
              />
              全选可恢复（{available.length}）
            </label>
            {picked.size > 0 && (
              <span className="text-xs text-fg-muted">已选 {picked.size} 条</span>
            )}
          </div>
          <div className="max-h-[380px] space-y-1.5 overflow-auto pr-1">
            {items.map(d => (
              <label
                key={d.id}
                className={
                  d.missing
                    ? 'flex cursor-not-allowed items-start gap-2 rounded-lg border border-slate-100 bg-slate-50/50 px-3 py-2 opacity-70 dark:border-slate-800 dark:bg-slate-800/30'
                    : 'flex cursor-pointer items-start gap-2 rounded-lg border border-slate-200 bg-slate-50/70 px-3 py-2 hover:border-emerald-300 dark:border-slate-700 dark:bg-slate-800/50 dark:hover:border-emerald-700/70'
                }
              >
                <input
                  type="checkbox"
                  className="mt-1 h-4 w-4 accent-emerald-600"
                  disabled={d.missing}
                  checked={picked.has(d.id)}
                  onChange={() => toggle(d.id)}
                />
                <span className="min-w-0 flex-1">
                  <span className="flex flex-wrap items-center gap-2">
                    <span className="break-all text-sm font-medium text-fg">
                      {d.mailbox || '(未知邮箱)'}
                    </span>
                    <Badge tone="purple">{d.folder_count} 个文件夹</Badge>
                    <Badge tone="blue">{d.mail_count} 封</Badge>
                    <Badge tone="green">{fmtSize(d.total_size)}</Badge>
                    {d.missing && <Badge tone="red">zip 不存在</Badge>}
                  </span>
                  <span className="mt-1 block break-all font-mono text-[11px] text-fg-muted">
                    {d.zip_path}
                  </span>
                  <span className="mt-1 flex flex-wrap gap-x-3 text-[11px] text-fg-muted">
                    {d.create_time && d.create_time !== d.start_time && (
                      <span>创建：{d.create_time}</span>
                    )}
                    {d.start_time && <span>开始：{d.start_time}</span>}
                    {d.end_time && <span>结束：{d.end_time}</span>}
                    <span>删除：{d.deleted_at || '-'}</span>
                  </span>
                </span>
              </label>
            ))}
          </div>
        </div>
      )}
    </Modal>
  );
}
