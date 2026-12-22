import { useEffect, useMemo, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, BrowseMail, fmtSize, qs, SearchItem, Task } from '../api';
import { Badge, Button, Card, Empty, Field, Icon, Input, useToast } from '../ui';
import {
  DateRangePicker,
  EMPTY_DATE_TIME_RANGE,
  Pagination,
  SelectMenu,
  type DateTimeRange,
} from '../controls';
import FolderTree, { type BrowseFolder } from './FolderTree';
import MailReader from './MailReader';

interface ManifestResp {
  task_id: string;
  mailbox: string;
  total: number;
  folders: BrowseFolder[];
}

interface MailListResp {
  total: number;
  page: number;
  size: number;
  items: BrowseMail[];
}

interface SearchResp {
  total: number;
  page: number;
  size: number;
  items: SearchItem[];
}

interface SearchForm {
  q: string;
  subject: string;
  body: string;
  sender: string;
  recipient: string;
  attachment: string;
  sentRange: DateTimeRange;
  receivedRange: DateTimeRange;
}

const emptySearch: SearchForm = {
  q: '',
  subject: '',
  body: '',
  sender: '',
  recipient: '',
  attachment: '',
  sentRange: EMPTY_DATE_TIME_RANGE,
  receivedRange: EMPTY_DATE_TIME_RANGE,
};

export default function BrowsePage() {
  const { toast } = useToast();
  const [taskId, setTaskId] = useState('');
  const [folder, setFolder] = useState('');
  const [page, setPage] = useState(1);
  const [mode, setMode] = useState<'folders' | 'search'>('folders');
  const [reader, setReader] = useState<{ taskId: string; folder: string; name: string } | null>(
    null
  );
  const [form, setForm] = useState<SearchForm>(emptySearch);
  const [mailboxes, setMailboxes] = useState<Set<string>>(new Set());
  const [applied, setApplied] = useState<{
    params: Record<string, string | string[]>;
    page: number;
  } | null>(null);
  const [mailboxQuery, setMailboxQuery] = useState('');
  const [mailboxTerm, setMailboxTerm] = useState('');
  const [mailboxPage, setMailboxPage] = useState(1);

  const tasksQ = useQuery({
    queryKey: ['browseTasks'],
    queryFn: () => api<{ items: Task[] }>('/browse/tasks'),
    refetchInterval: 10000,
  });
  const tasks = tasksQ.data?.items || [];
  const selectedTask = tasks.find(t => t.id === taskId);

  useEffect(() => {
    if (!taskId && tasks.length > 0) setTaskId(tasks[0].id);
  }, [tasks, taskId]);

  useEffect(() => {
    setMailboxQuery('');
    setMailboxTerm('');
    setMailboxPage(1);
  }, [taskId]);

  useEffect(() => {
    const q = mailboxQuery.trim();
    if (!q) {
      setMailboxTerm('');
      setMailboxPage(1);
      return;
    }
    const timer = window.setTimeout(() => {
      setMailboxTerm(q);
      setMailboxPage(1);
    }, 280);
    return () => window.clearTimeout(timer);
  }, [mailboxQuery]);

  const foldersQ = useQuery({
    queryKey: ['browseFolders', taskId],
    queryFn: () => api<ManifestResp>(`/browse/tasks/${taskId}/folders`),
    enabled: !!taskId,
  });
  const folders = foldersQ.data?.folders || [];

  useEffect(() => {
    if (folders.length > 0 && !folders.some(f => f.path === folder)) {
      const inbox = folders.find(f => f.path === '收件箱');
      setFolder(inbox ? inbox.path : folders[0].path);
      setPage(1);
    }
  }, [folders]); // eslint-disable-line react-hooks/exhaustive-deps

  const mailsQ = useQuery({
    queryKey: ['browseMails', taskId, folder, page],
    queryFn: () =>
      api<MailListResp>(`/browse/tasks/${taskId}/mails` + qs({ folder, page, size: 50 })),
    enabled: !!taskId && !!folder && mode === 'folders',
  });

  const searchQ = useQuery({
    queryKey: ['search', applied],
    queryFn: () =>
      api<SearchResp>(
        '/search' +
          qs({ ...(applied?.params || {}), page: applied?.page || 1, size: 50 } as Record<
            string,
            string | string[] | number
          >)
      ),
    enabled: !!applied && mode === 'search',
  });

  const mailboxSearchQ = useQuery({
    queryKey: ['mailboxSearch', taskId, selectedTask?.mailbox, mailboxTerm, mailboxPage],
    queryFn: () =>
      api<SearchResp>(
        '/search' +
          qs({
            q: mailboxTerm,
            mailbox: selectedTask?.mailbox || '',
            page: mailboxPage,
            size: 50,
          })
      ),
    enabled: !!selectedTask?.mailbox && mailboxTerm !== '' && mode === 'folders',
  });
  const mailboxSearchActive = mailboxTerm.length > 0;

  const allMailboxes = useMemo(() => {
    const set = new Set<string>();
    tasks.forEach(t => {
      if (t.mailbox) set.add(t.mailbox.toLowerCase());
    });
    return Array.from(set).sort();
  }, [tasks]);

  const toggleMailbox = (mb: string) => {
    setMailboxes(prev => {
      const next = new Set(prev);
      if (next.has(mb)) next.delete(mb);
      else next.add(mb);
      return next;
    });
  };

  const submitSearch = (e: React.FormEvent) => {
    e.preventDefault();
    const params: Record<string, string | string[]> = {};
    const f = form;
    (['q', 'subject', 'body', 'sender', 'recipient', 'attachment'] as const).forEach(k => {
      const v = f[k].trim();
      if (v) params[k] = v;
    });
    const addRange = (prefix: 'sent' | 'received', r: DateTimeRange) => {
      if (r.startDate) params[`${prefix}_from`] = `${r.startDate} ${r.startTime || '00:00'}`;
      if (r.endDate) params[`${prefix}_to`] = `${r.endDate} ${r.endTime || '23:59'}`;
    };
    addRange('sent', f.sentRange);
    addRange('received', f.receivedRange);
    if (mailboxes.size > 0) params.mailbox = Array.from(mailboxes);
    if (Object.keys(params).length === 0) {
      toast('请至少填写一个搜索条件', 'err');
      return;
    }
    setApplied({ params, page: 1 });
    setMode('search');
  };

  const clearSearch = () => {
    setApplied(null);
    setForm(emptySearch);
    setMode('folders');
  };

  const openSearchItem = (it: SearchItem) => {
    setReader({ taskId: it.task_id, folder: it.folder, name: it.name });
  };

  const clearMailboxSearch = () => {
    setMailboxQuery('');
    setMailboxTerm('');
    setMailboxPage(1);
  };

  const selectFolder = (path: string) => {
    setFolder(path);
    setPage(1);
    clearMailboxSearch();
  };

  return (
    <div className="space-y-4">
      <Card
        title="邮件浏览与检索"
        extra={
          <div className="flex items-center gap-2">
            <Button
              size="sm"
              variant={mode === 'folders' ? 'primary' : 'secondary'}
              onClick={() => setMode('folders')}
            >
              按文件夹浏览
            </Button>
            <Button
              size="sm"
              variant={mode === 'search' ? 'primary' : 'secondary'}
              onClick={() => setMode('search')}
            >
              搜索全部归档
            </Button>
          </div>
        }
      >
        {mode === 'folders' && (
          <div className="flex flex-wrap items-end gap-3">
            <Field label="归档邮箱" className="min-w-[280px]">
              <SelectMenu
                value={taskId}
                onChange={setTaskId}
                disabled={tasks.length === 0}
                ariaLabel="归档邮箱"
                placeholder="暂无归档邮箱"
                className="h-10 w-full"
                options={
                  tasks.length === 0
                    ? [{ value: '', label: '暂无归档邮箱' }]
                    : tasks.map(t => ({ value: t.id, label: t.mailbox }))
                }
              />
            </Field>
            {selectedTask && (
              <div className="pb-1.5 text-xs text-fg-muted">
                归档包：<span className="font-mono">{selectedTask.zip_path}</span>
              </div>
            )}
          </div>
        )}

        {mode === 'search' && (
          <form
            onSubmit={submitSearch}
            className="space-y-3 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50/60 dark:bg-slate-800/40 p-3"
          >
            <div className="grid gap-3 md:grid-cols-3 xl:grid-cols-4">
              <Field label="全文关键词">
                <Input
                  value={form.q}
                  onChange={e => setForm({ ...form, q: e.target.value })}
                  placeholder="主题/正文/发件人/收件人/附件名"
                />
              </Field>
              <Field label="主题">
                <Input
                  value={form.subject}
                  onChange={e => setForm({ ...form, subject: e.target.value })}
                />
              </Field>
              <Field label="发件人">
                <Input
                  value={form.sender}
                  onChange={e => setForm({ ...form, sender: e.target.value })}
                />
              </Field>
              <Field label="收件人">
                <Input
                  value={form.recipient}
                  onChange={e => setForm({ ...form, recipient: e.target.value })}
                />
              </Field>
              <Field label="附件名">
                <Input
                  value={form.attachment}
                  onChange={e => setForm({ ...form, attachment: e.target.value })}
                />
              </Field>
              <Field label="正文">
                <Input
                  value={form.body}
                  onChange={e => setForm({ ...form, body: e.target.value })}
                />
              </Field>
              <div>
                <div className="mb-1 text-xs font-medium text-fg-secondary">发件时间</div>
                <DateRangePicker
                  value={form.sentRange}
                  onChange={value => setForm({ ...form, sentRange: value })}
                  ariaLabel="发件时间范围"
                  className="w-full"
                />
              </div>
              <div>
                <div className="mb-1 text-xs font-medium text-fg-secondary">收件时间</div>
                <DateRangePicker
                  value={form.receivedRange}
                  onChange={value => setForm({ ...form, receivedRange: value })}
                  ariaLabel="收件时间范围"
                  className="w-full"
                />
              </div>
            </div>
            <div>
              <div className="mb-2 text-xs font-medium text-fg-secondary">
                归档邮箱（不选=搜索全部）
              </div>
              <div className="flex flex-wrap gap-2">
                {allMailboxes.length === 0 && (
                  <span className="text-xs text-fg-muted">暂无归档邮箱</span>
                )}
                {allMailboxes.map(mb => (
                  <label
                    key={mb}
                    className={
                      'inline-flex cursor-pointer items-center gap-1.5 rounded-full border px-2.5 py-1 text-xs transition-colors ' +
                      (mailboxes.has(mb)
                        ? 'border-blue-300 bg-blue-50 text-blue-700 hover:border-blue-400 hover:bg-blue-100/70 dark:border-blue-700 dark:bg-blue-950/50 dark:text-blue-300 dark:hover:border-blue-600 dark:hover:bg-blue-950/70'
                        : 'border-slate-200 bg-white text-fg-secondary hover:border-blue-300 hover:bg-blue-50/60 hover:text-fg dark:border-slate-700 dark:bg-slate-900 dark:hover:border-blue-700 dark:hover:bg-blue-950/30 dark:hover:text-fg')
                    }
                  >
                    <input
                      type="checkbox"
                      className="h-3.5 w-3.5 accent-blue-600"
                      checked={mailboxes.has(mb)}
                      onChange={() => toggleMailbox(mb)}
                    />
                    {mb}
                  </label>
                ))}
              </div>
            </div>
            <div className="flex items-center gap-2">
              <Button type="submit" variant="primary" disabled={searchQ.isFetching}>
                搜索
              </Button>
              <Button type="button" onClick={clearSearch}>
                清除搜索
              </Button>
              <span className="text-xs text-fg-muted">
                中文关键词使用包含匹配，邮箱地址里的 @ 和点号不会出错
              </span>
            </div>
          </form>
        )}
      </Card>

      {tasks.length === 0 && (
        <Empty text="还没有已完成的归档任务。先到「归档任务」或「批量归档」完成一个邮箱归档。" />
      )}

      {tasks.length > 0 && mode === 'folders' && (
        <div className="grid gap-4 lg:grid-cols-[350px_minmax(0,1fr)]">
          <Card
            title={`文件夹（${folders.length}）`}
            extra={
              foldersQ.data ? (
                <span className="text-xs text-fg-muted">{foldersQ.data.total} 封</span>
              ) : null
            }
          >
            <div className="max-h-[70vh] space-y-0.5 overflow-auto pr-0.5">
              <FolderTree folders={folders} activePath={folder} onSelect={selectFolder} />
              {foldersQ.isLoading && <div className="p-2 text-xs text-fg-muted">加载中…</div>}
            </div>
          </Card>

          <Card
            title={mailboxSearchActive ? '当前邮箱搜索结果' : folder || '选择文件夹'}
            extra={
              <span className="text-xs text-fg-muted">
                {mailboxSearchActive
                  ? `跨文件夹全文检索 · ${selectedTask?.mailbox || ''}`
                  : '点击邮件查看正文与附件'}
              </span>
            }
          >
            <div className="space-y-3">
              {selectedTask && (
                <div className="relative">
                  <Icon
                    name="probe"
                    className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-fg-muted"
                  />
                  <Input
                    value={mailboxQuery}
                    onChange={e => setMailboxQuery(e.target.value)}
                    onKeyDown={e => {
                      if (e.key === 'Enter') {
                        setMailboxTerm(mailboxQuery.trim());
                        setMailboxPage(1);
                      }
                      if (e.key === 'Escape' && mailboxQuery) clearMailboxSearch();
                    }}
                    placeholder="全文检索当前邮箱，输入关键词实时搜索"
                    className="h-9 pl-8 pr-8"
                    aria-label="全文检索当前邮箱"
                  />
                  {mailboxQuery && (
                    <button
                      type="button"
                      onClick={clearMailboxSearch}
                      className="absolute right-2 top-1/2 -translate-y-1/2 rounded p-0.5 text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800"
                      aria-label="清除当前邮箱搜索"
                    >
                      <Icon name="close" className="h-3.5 w-3.5" />
                    </button>
                  )}
                </div>
              )}
              {mailboxSearchActive ? (
                <div className="overflow-hidden rounded-lg border border-slate-200 dark:border-slate-700">
                  <div className="flex items-center justify-between gap-2 border-b border-slate-100 px-3 py-2 text-xs text-fg-muted dark:border-slate-800">
                    <span className="min-w-0 truncate">
                      关键词：<span className="font-medium text-fg">{mailboxTerm}</span>
                    </span>
                    <span className="shrink-0">
                      {mailboxSearchQ.isFetching && !mailboxSearchQ.isLoading
                        ? '更新中…'
                        : mailboxSearchQ.data
                          ? `共 ${mailboxSearchQ.data.total.toLocaleString()} 封`
                          : ''}
                    </span>
                  </div>
                  <div className="max-h-[62vh] overflow-auto">
                    {(mailboxSearchQ.data?.items || []).map(it => (
                      <button
                        key={`${it.task_id}-${it.id}`}
                        onClick={() => openSearchItem(it)}
                        className="block w-full border-b border-slate-100 px-3 py-2.5 text-left last:border-b-0 hover:bg-slate-50 dark:border-slate-800 dark:hover:bg-slate-800/50"
                      >
                        <div className="flex items-start justify-between gap-3">
                          <span className="line-clamp-1 text-sm font-medium text-fg">
                            {it.subject || it.name}
                          </span>
                          <span className="whitespace-nowrap text-xs text-fg-muted">
                            {it.received_date || it.sent_date || it.date}
                          </span>
                        </div>
                        <div className="mt-1 flex items-center justify-between gap-3 text-xs text-fg-muted">
                          <span className="min-w-0 truncate">
                            <Badge tone="blue" className="mr-2">
                              {it.folder}
                            </Badge>
                            {it.sender}
                          </span>
                          <span className="whitespace-nowrap">
                            {it.attachments ? `附件：${it.attachments} · ` : ''}
                            {fmtSize(it.size)}
                          </span>
                        </div>
                      </button>
                    ))}
                    {mailboxSearchQ.isLoading && (
                      <div className="p-4 text-sm text-fg-muted">搜索中…</div>
                    )}
                    {mailboxSearchQ.isError && (
                      <div className="p-4 text-sm text-red-600 dark:text-red-400">
                        {(mailboxSearchQ.error as Error).message}
                      </div>
                    )}
                    {!mailboxSearchQ.isLoading &&
                      !mailboxSearchQ.isError &&
                      (mailboxSearchQ.data?.items || []).length === 0 && (
                        <div className="p-6 text-center text-sm text-fg-muted">
                          当前邮箱没有匹配「{mailboxTerm}」的邮件
                        </div>
                      )}
                  </div>
                  {mailboxSearchQ.data && (
                    <Pagination
                      page={mailboxSearchQ.data.page}
                      totalPages={Math.max(
                        1,
                        Math.ceil(mailboxSearchQ.data.total / mailboxSearchQ.data.size)
                      )}
                      total={mailboxSearchQ.data.total}
                      unit="封"
                      onPageChange={setMailboxPage}
                    />
                  )}
                </div>
              ) : (
                folder && (
                  <div className="overflow-hidden rounded-lg border border-slate-200 dark:border-slate-700">
                    <div className="max-h-[65vh] overflow-auto">
                      {(mailsQ.data?.items || []).map(m => (
                        <button
                          key={m.name}
                          onClick={() => setReader({ taskId, folder: m.folder, name: m.name })}
                          className="block w-full border-b border-slate-100 px-3 py-2.5 text-left last:border-b-0 hover:bg-slate-50 dark:border-slate-800 dark:hover:bg-slate-800/50"
                        >
                          <div className="flex items-start justify-between gap-3">
                            <span className="line-clamp-1 text-sm font-medium text-fg">
                              {m.subject || m.name}
                            </span>
                            <span className="whitespace-nowrap text-xs text-fg-muted">
                              {m.date || ''}
                            </span>
                          </div>
                          <div className="mt-1 flex items-center justify-between gap-3 text-xs text-fg-muted">
                            <span className="truncate">{m.from || '-'}</span>
                            <span className="whitespace-nowrap">{fmtSize(m.size)}</span>
                          </div>
                        </button>
                      ))}
                      {mailsQ.isLoading && (
                        <div className="p-4 text-sm text-fg-muted">加载中…</div>
                      )}
                      {!mailsQ.isLoading && (mailsQ.data?.items || []).length === 0 && (
                        <div className="p-6 text-center text-sm text-fg-muted">
                          该文件夹暂无邮件
                        </div>
                      )}
                    </div>
                    {mailsQ.data && (
                      <Pagination
                        page={mailsQ.data.page}
                        totalPages={Math.max(1, Math.ceil(mailsQ.data.total / mailsQ.data.size))}
                        total={mailsQ.data.total}
                        unit="封"
                        onPageChange={setPage}
                      />
                    )}
                  </div>
                )
              )}
            </div>
          </Card>
        </div>
      )}

      {tasks.length > 0 && mode === 'search' && (
        <Card
          title="搜索结果"
          extra={
            searchQ.data ? (
              <Badge tone="blue">共 {searchQ.data.total.toLocaleString()} 封</Badge>
            ) : (
              <span className="text-xs text-fg-muted">填写条件后点击搜索</span>
            )
          }
        >
          {!applied && <Empty text="填写搜索条件，检索全部已归档邮箱" />}
          {applied && (
            <div className="overflow-hidden rounded-lg border border-slate-200 dark:border-slate-700">
              <div className="max-h-[65vh] overflow-auto">
                {(searchQ.data?.items || []).map(it => (
                  <button
                    key={`${it.task_id}-${it.id}`}
                    onClick={() => openSearchItem(it)}
                    className="block w-full border-b border-slate-100 dark:border-slate-800 px-3 py-2.5 text-left last:border-b-0 hover:bg-slate-50 dark:hover:bg-slate-800/50"
                  >
                    <div className="flex items-start justify-between gap-3">
                      <span className="text-sm font-medium text-fg">
                        {it.subject || it.name}
                        <span className="ml-2 text-xs font-normal text-fg-muted">
                          [{it.folder}]
                        </span>
                      </span>
                      <span className="whitespace-nowrap text-xs text-fg-muted">
                        {it.received_date || it.sent_date || it.date}
                      </span>
                    </div>
                    <div className="mt-1 flex items-center justify-between gap-3 text-xs text-fg-muted">
                      <span className="truncate">
                        <Badge tone="purple" className="mr-2">
                          {it.mailbox}
                        </Badge>
                        {it.sender}
                        {it.recipients ? ` → ${it.recipients}` : ''}
                      </span>
                      <span className="whitespace-nowrap">
                        {it.attachments ? `附件：${it.attachments}` : ''} · {fmtSize(it.size)}
                      </span>
                    </div>
                  </button>
                ))}
                {searchQ.isLoading && <div className="p-4 text-sm text-fg-muted">搜索中…</div>}
                {!searchQ.isLoading && (searchQ.data?.items || []).length === 0 && (
                  <div className="p-6 text-center text-sm text-fg-muted">
                    没有找到符合条件的邮件
                  </div>
                )}
              </div>
              {searchQ.data && (
                <Pagination
                  page={searchQ.data.page}
                  totalPages={Math.max(1, Math.ceil(searchQ.data.total / searchQ.data.size))}
                  total={searchQ.data.total}
                  unit="封"
                  onPageChange={p => setApplied(a => (a ? { ...a, page: p } : a))}
                />
              )}
            </div>
          )}
        </Card>
      )}

      <MailReader target={reader} onClose={() => setReader(null)} />
    </div>
  );
}
