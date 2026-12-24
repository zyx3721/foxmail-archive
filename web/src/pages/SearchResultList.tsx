import { useEffect, useRef, useState } from 'react';
import { api, fmtSize, SearchItem } from '../api';
import { Badge, Button, HighlightText, useToast } from '../ui';

function itemKey(it: SearchItem): string {
  return `${it.task_id}|${it.id}`;
}

export interface SearchResultListProps {
  items: SearchItem[];
  /** 当前搜索条件下的结果总数（用于全选全部结果）。 */
  total: number;
  /** 拉取当前搜索条件下的全部结果（跨页），供「全选」使用。 */
  fetchAll: () => Promise<SearchItem[]>;
  /** 搜索条件变化时用于清空勾选，翻页不应改变该值。 */
  resetKey: string;
  /** 用于高亮邮件卡片中命中的搜索关键词。 */
  terms: string[];
  variant: 'mailbox' | 'global';
  loading?: boolean;
  error?: string;
  emptyText: React.ReactNode;
  onOpen: (it: SearchItem) => void;
  footer?: React.ReactNode;
  maxHeightClass?: string;
}

/** 搜索结果列表：支持逐封勾选、全选全部结果、跨页保留选择并批量保存 .eml 到所选文件夹。 */
export default function SearchResultList({
  items,
  total,
  fetchAll,
  resetKey,
  terms,
  variant,
  loading,
  error,
  emptyText,
  onOpen,
  footer,
  maxHeightClass = 'max-h-[65vh]',
}: SearchResultListProps) {
  const { toast } = useToast();
  const [selected, setSelected] = useState<Map<string, SearchItem>>(new Map());
  const [selectingAll, setSelectingAll] = useState(false);
  const [picking, setPicking] = useState(false);
  const [downloading, setDownloading] = useState(false);
  const headRef = useRef<HTMLInputElement>(null);

  useEffect(() => {
    setSelected(new Map());
  }, [resetKey]);

  const allSelected = total > 0 && selected.size >= total;
  const someSelected = selected.size > 0;

  useEffect(() => {
    if (headRef.current) headRef.current.indeterminate = someSelected && !allSelected;
  }, [someSelected, allSelected]);

  const toggleItem = (it: SearchItem) => {
    const key = itemKey(it);
    setSelected(prev => {
      const next = new Map(prev);
      if (next.has(key)) next.delete(key);
      else next.set(key, it);
      return next;
    });
  };

  const toggleAll = async () => {
    if (selectingAll || loading) return;
    if (allSelected) {
      setSelected(new Map());
      return;
    }
    setSelectingAll(true);
    try {
      const all = await fetchAll();
      const map = new Map<string, SearchItem>();
      all.forEach(it => map.set(itemKey(it), it));
      setSelected(map);
      if (all.length === 0) toast('当前条件下没有可下载的邮件', 'info');
    } catch (e) {
      toast((e as Error).message, 'err');
    } finally {
      setSelectingAll(false);
    }
  };

  const downloadSelected = async () => {
    if (selected.size === 0 || picking || downloading || selectingAll) return;
    const targets = Array.from(selected.values());
    setPicking(true);
    try {
      const picked = await api<{ path: string; canceled: boolean }>('/browse/pick-folder', {
        body: { title: '选择邮件下载文件夹' },
      });
      if (picked.canceled || !picked.path) return;
      setDownloading(true);
      toast(`正在保存 ${targets.length} 封邮件到 ${picked.path}…`, 'info');
      const res = await api<{ saved: number; dir: string }>('/browse/download', {
        body: {
          items: targets.map(it => ({
            task_id: it.task_id,
            folder: it.folder,
            name: it.name,
          })),
          dest_dir: picked.path,
        },
      });
      toast(`已保存 ${res.saved} 封邮件到 ${res.dir}`, 'ok');
    } catch (e) {
      toast((e as Error)?.message || '保存失败', 'err');
    } finally {
      setPicking(false);
      setDownloading(false);
    }
  };

  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-100 bg-slate-50/60 px-3 py-2 text-xs dark:border-slate-800 dark:bg-slate-800/40">
        <div className="flex flex-wrap items-center gap-2.5 text-fg-secondary">
          <label className="flex cursor-pointer items-center gap-1.5">
            <input
              ref={headRef}
              type="checkbox"
              className="h-3.5 w-3.5 accent-blue-600"
              checked={allSelected}
              disabled={total === 0 || selectingAll || loading}
              onChange={() => void toggleAll()}
              aria-label="全选全部搜索结果"
            />
            {selectingAll ? '正在加载全部结果…' : `全选（${total}）`}
          </label>
          {selected.size > 0 && (
            <>
              <span className="text-fg-muted">已选 {selected.size} 封</span>
              <button
                type="button"
                onClick={() => setSelected(new Map())}
                className="font-medium text-blue-600 hover:underline dark:text-blue-400"
              >
                清空选择
              </button>
            </>
          )}
        </div>
        <Button
          size="sm"
          variant="primary"
          disabled={selected.size === 0 || picking || downloading || selectingAll}
          onClick={() => void downloadSelected()}
        >
          {picking ? '选择文件夹…' : downloading ? '保存中…' : `下载所选（${selected.size}）`}
        </Button>
      </div>
      <div className={maxHeightClass + ' overflow-auto'}>
        {items.map(it => {
          const key = itemKey(it);
          const checked = selected.has(key);
          return (
            <div
              key={`${it.task_id}-${it.id}`}
              className="flex items-start gap-2 border-b border-slate-100 last:border-b-0 hover:bg-slate-50 dark:border-slate-800 dark:hover:bg-slate-800/50"
            >
              <label
                className="flex shrink-0 cursor-pointer items-center self-stretch pl-3"
                onClick={e => e.stopPropagation()}
              >
                <input
                  type="checkbox"
                  className="h-3.5 w-3.5 accent-blue-600"
                  checked={checked}
                  onChange={() => toggleItem(it)}
                  aria-label={`选择邮件 ${it.subject || it.name}`}
                />
              </label>
              <button
                type="button"
                onClick={() => onOpen(it)}
                className="block min-w-0 flex-1 py-2.5 pr-3 text-left"
              >
                <div className="flex items-start justify-between gap-3">
                  <span className="min-w-0 break-words text-sm font-medium text-fg">
                    <HighlightText text={it.subject || it.name} terms={terms} />
                    {variant === 'global' && (
                      <span className="ml-2 text-xs font-normal text-fg-muted">[{it.folder}]</span>
                    )}
                  </span>
                  <span className="shrink-0 whitespace-nowrap text-xs text-fg-muted">
                    {it.received_date || it.sent_date || it.date}
                  </span>
                </div>
                <div className="mt-1 flex items-center justify-between gap-3 text-xs text-fg-muted">
                  <span className="min-w-0 truncate">
                    <Badge tone={variant === 'global' ? 'purple' : 'blue'} className="mr-2">
                      {variant === 'global' ? it.mailbox : it.folder}
                    </Badge>
                    <HighlightText text={it.sender} terms={terms} />
                    {variant === 'global' && it.recipients ? (
                      <>
                        {' → '}
                        <HighlightText text={it.recipients} terms={terms} />
                      </>
                    ) : null}
                  </span>
                  <span className="shrink-0 whitespace-nowrap">
                    {it.attachments ? (
                      <>
                        附件：
                        <HighlightText text={it.attachments} terms={terms} /> ·{' '}
                      </>
                    ) : null}
                    {fmtSize(it.size)}
                  </span>
                </div>
                {it.snippet && (
                  <div className="mt-1 line-clamp-2 text-xs leading-relaxed text-fg-muted">
                    <HighlightText text={it.snippet} terms={terms} />
                  </div>
                )}
              </button>
            </div>
          );
        })}
        {loading && <div className="p-4 text-sm text-fg-muted">搜索中…</div>}
        {error && <div className="p-4 text-sm text-red-600 dark:text-red-400">{error}</div>}
        {!loading && !error && items.length === 0 && (
          <div className="p-6 text-center text-sm text-fg-muted">{emptyText}</div>
        )}
      </div>
      {footer}
    </>
  );
}
