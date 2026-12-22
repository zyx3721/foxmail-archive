import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, VaultState } from '../api';
import {
  DateRangePicker,
  EMPTY_DATE_TIME_RANGE,
  SelectMenu,
  type DateTimeRange,
} from '../controls';
import {
  EVENT_EXPORT_FIELDS,
  EVENT_EXPORT_FORMATS,
  buildEventExportFile,
  sanitizeExportName,
  type EventExportFieldId,
  type EventExportFormat,
} from '../eventExport';
import {
  Badge,
  Button,
  Card,
  Confirm,
  Empty,
  Field,
  Icon,
  Input,
  Modal,
  Tooltip,
  VAULT_ACTION_LABEL,
  vaultActionTone,
  useToast,
} from '../ui';

const filterInputCls =
  'h-8 rounded-lg border border-slate-300 bg-white px-2 text-xs text-fg outline-none transition-colors placeholder:text-fg-muted focus:border-blue-500 focus:ring-2 focus:ring-blue-100 dark:border-slate-600 dark:bg-slate-800 dark:focus:border-blue-400 dark:focus:ring-blue-900/50';

const EVENT_GRID = 'grid-cols-[160px_88px_76px_minmax(0,1fr)_250px_120px]';

function localTimestamp(): string {
  const date = new Date();
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${date.getFullYear()}${pad(date.getMonth() + 1)}${pad(date.getDate())}${pad(
    date.getHours()
  )}${pad(date.getMinutes())}`;
}

function EventExportDialog({
  total,
  onClose,
  onExport,
}: {
  total: number;
  onClose: () => void;
  onExport: (format: EventExportFormat, name: string, fields: EventExportFieldId[]) => void;
}) {
  const { toast } = useToast();
  const [format, setFormat] = useState<EventExportFormat>('xlsx');
  const [filename, setFilename] = useState(`操作记录-${localTimestamp()}`);
  const [selected, setSelected] = useState<EventExportFieldId[]>(
    EVENT_EXPORT_FIELDS.map(field => field.id)
  );
  const selectedFields = EVENT_EXPORT_FIELDS.filter(field => selected.includes(field.id));
  const allSelected = selectedFields.length === EVENT_EXPORT_FIELDS.length;
  const previewName = `${sanitizeExportName(filename)}.${format}`;

  const toggleField = (id: EventExportFieldId) => {
    setSelected(current =>
      current.includes(id) ? current.filter(item => item !== id) : [...current, id]
    );
  };

  const handleExport = () => {
    if (selectedFields.length === 0) {
      toast('请选择至少一个导出字段', 'err');
      return;
    }
    onExport(
      format,
      filename,
      selectedFields.map(field => field.id)
    );
  };

  return (
    <Modal
      open
      onClose={onClose}
      title="导出操作记录"
      width="max-w-2xl"
      footer={
        <>
          <Button onClick={onClose}>取消</Button>
          <Button variant="primary" onClick={handleExport}>
            <Icon name="collect" className="h-3.5 w-3.5" />
            导出
          </Button>
        </>
      }
    >
      <p className="mb-4 text-xs text-fg-muted">将当前筛选后的 {total} 条操作记录进行导出</p>
      <div className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-[1fr_160px]">
          <Field label="导出名称">
            <Input value={filename} onChange={event => setFilename(event.target.value)} />
          </Field>
          <div>
            <span className="mb-1 block text-xs font-medium text-fg-secondary">扩展名</span>
            <SelectMenu
              value={format}
              onChange={value => setFormat(value as EventExportFormat)}
              ariaLabel="导出格式"
              className="h-10 w-full"
              options={EVENT_EXPORT_FORMATS.map(item => ({ value: item.id, label: item.label }))}
            />
          </div>
        </div>

        <div className="space-y-3 rounded-xl border border-slate-200 bg-slate-50/60 p-4 dark:border-slate-700 dark:bg-slate-800/40">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div>
              <p className="text-sm font-medium text-fg">导出字段</p>
              <p className="mt-1 text-xs text-fg-muted">默认导出全部字段，可按需取消</p>
            </div>
            <Button
              variant="secondary"
              size="sm"
              onClick={() =>
                setSelected(allSelected ? [] : EVENT_EXPORT_FIELDS.map(field => field.id))
              }
            >
              {allSelected ? '取消全选' : '全选'}
            </Button>
          </div>
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-3">
            {EVENT_EXPORT_FIELDS.map(field => {
              const active = selected.includes(field.id);
              return (
                <button
                  key={field.id}
                  type="button"
                  aria-pressed={active}
                  onClick={() => toggleField(field.id)}
                  className={
                    active
                      ? 'flex h-10 min-w-0 items-center gap-2 rounded-lg border border-blue-300 bg-blue-50 px-3 text-left text-sm text-blue-700 dark:border-blue-700 dark:bg-blue-950/60 dark:text-blue-300'
                      : 'flex h-10 min-w-0 items-center gap-2 rounded-lg border border-slate-200 bg-white px-3 text-left text-sm text-fg-muted transition-colors hover:text-fg dark:border-slate-700 dark:bg-slate-900'
                  }
                >
                  <span
                    className={
                      active
                        ? 'flex h-4 w-4 shrink-0 items-center justify-center rounded border border-blue-600 bg-blue-600 text-white'
                        : 'flex h-4 w-4 shrink-0 items-center justify-center rounded border border-slate-300 dark:border-slate-600'
                    }
                  >
                    {active ? <Icon name="check" className="h-3 w-3" /> : null}
                  </span>
                  <span className="truncate">{field.label}</span>
                </button>
              );
            })}
          </div>
        </div>

        <div className="flex items-center gap-3 rounded-lg border border-slate-200 bg-slate-50 px-3 py-3 text-sm text-fg-muted dark:border-slate-700 dark:bg-slate-800/60">
          <Icon name="collect" className="h-4 w-4 shrink-0" />
          <span className="min-w-0 flex-1 truncate font-mono text-xs text-fg-secondary">
            {previewName}
          </span>
          <span className="shrink-0 text-xs">
            {selectedFields.length}/{EVENT_EXPORT_FIELDS.length} 列
          </span>
        </div>
      </div>
    </Modal>
  );
}

export default function LogsPage() {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [search, setSearch] = useState('');
  const [actionFilter, setActionFilter] = useState('');
  const [range, setRange] = useState<DateTimeRange>(EMPTY_DATE_TIME_RANGE);
  const [exportOpen, setExportOpen] = useState(false);
  const [detailEvent, setDetailEvent] = useState<Record<string, unknown> | null>(null);
  const [clearTargets, setClearTargets] = useState<Record<string, unknown>[] | null>(null);

  const { data: state } = useQuery({
    queryKey: ['vaultState'],
    queryFn: () => api<VaultState>('/vault/state'),
    refetchInterval: 8000,
  });
  const events = state?.events || [];

  const startKey = range.startDate ? `${range.startDate} ${range.startTime || '00:00'}` : '';
  const endKey = range.endDate ? `${range.endDate} ${range.endTime || '23:59'}` : '';
  const q = search.trim().toLowerCase();
  const filtered = events.filter(ev => {
    const action = String(ev.action || '');
    if (actionFilter && action !== actionFilter) return false;
    const minute = String(ev.time || '').slice(0, 16);
    if (startKey && minute < startKey) return false;
    if (endKey && minute > endKey) return false;
    if (q) {
      const mails = ev.mails !== undefined && ev.mails !== null ? `${String(ev.mails)} 封` : '';
      const hay = [
        ev.time,
        ev.action,
        VAULT_ACTION_LABEL[action],
        ev.dir,
        ev.mailbox,
        ev.new_dir,
        ev.note,
        ev.error,
        ev.result,
        mails,
      ]
        .map(v => String(v ?? ''))
        .join(' ')
        .toLowerCase();
      if (!hay.includes(q)) return false;
    }
    return true;
  });

  const clearMut = useMutation({
    mutationFn: (targets: Record<string, unknown>[]) =>
      api<{ cleared: number }>('/vault/events/clear', {
        body: { confirm: true, events: targets },
      }),
    onSuccess: res => {
      toast(`已清空 ${res.cleared} 条操作记录`, 'ok');
      setClearTargets(null);
      qc.invalidateQueries({ queryKey: ['vaultState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const handleExport = (format: EventExportFormat, name: string, fields: EventExportFieldId[]) => {
    if (filtered.length === 0) {
      toast('没有可导出的操作记录', 'err');
      return;
    }
    const file = buildEventExportFile(filtered, fields, format);
    const filename = `${sanitizeExportName(name)}.${file.extension}`;
    const url = URL.createObjectURL(file.blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = filename;
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
    toast(`已开始导出 ${filtered.length} 条操作记录`, 'ok');
    setExportOpen(false);
  };

  return (
    <>
      <Card
        title={
          <span className="flex items-baseline gap-2">
            <span>操作记录</span>
            <span className="text-xs font-normal text-fg-muted">共 {filtered.length} 条</span>
          </span>
        }
        extra={
          <div className="flex flex-wrap items-center justify-end gap-2">
            <div className="relative">
              <Icon
                name="probe"
                className="pointer-events-none absolute left-2 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-fg-muted"
              />
              <input
                value={search}
                onChange={e => setSearch(e.target.value)}
                placeholder="搜索目录、邮箱、备注"
                aria-label="搜索操作记录"
                className={filterInputCls + ' w-40 pl-7'}
              />
            </div>
            <DateRangePicker value={range} onChange={setRange} ariaLabel="操作时间范围" />
            <SelectMenu
              ariaLabel="操作筛选"
              value={actionFilter}
              onChange={setActionFilter}
              placeholder="全部操作"
              clearable
              className="h-8 min-w-[104px] text-xs"
              options={Object.entries(VAULT_ACTION_LABEL).map(([value, label]) => ({
                value,
                label,
              }))}
            />
            <Button
              size="sm"
              variant="primary"
              className="h-8"
              onClick={() => setExportOpen(true)}
              disabled={filtered.length === 0}
            >
              <Icon name="collect" className="h-3.5 w-3.5" />
              导出
            </Button>
            <Button
              size="sm"
              variant="softDanger"
              className="h-8"
              onClick={() => setClearTargets(filtered)}
              disabled={filtered.length === 0 || clearMut.isPending}
            >
              <Icon name="trash" className="h-3.5 w-3.5" />
              清空
            </Button>
            <span className="text-xs text-fg-muted">只记目录、封数、时间，不记邮件内容</span>
          </div>
        }
      >
        {events.length === 0 ? (
          <Empty text="暂无操作记录。采集、存档、还原、删除、改名都会记在这里。" />
        ) : filtered.length === 0 ? (
          <Empty text="没有符合条件的操作记录。" />
        ) : (
          <div className="overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-700">
            <div className="min-w-[1020px]">
              <div className={`grid ${EVENT_GRID} items-center gap-2 border-b border-slate-200 bg-slate-50 px-2 py-2.5 text-center text-xs font-medium text-fg-muted dark:border-slate-700 dark:bg-slate-800/70`}>
                <span className="text-center">时间</span>
                <span className="text-center">操作</span>
                <span className="text-center">结果</span>
                <span className="text-center">对象</span>
                <span className="text-center">备注</span>
                <span className="text-center">详情</span>
              </div>
              <div className="divide-y divide-slate-100 dark:divide-slate-800">
                {filtered.map((ev, i) => {
                  const action = String(ev.action || '');
                  const primary = String(ev.dir || ev.mailbox || '');
                  const mailbox = String(ev.mailbox || '');
                  const newDir = String(ev.new_dir || '');
                  const error = String(ev.error || '');
                  const result = String(ev.result || '');
                  const resultText =
                    result === 'success'
                      ? '成功'
                      : result === 'fail'
                        ? '失败'
                        : result === 'cancelled'
                          ? '已取消'
                          : result;
                  const errorTip = error || (result === 'fail' ? '采集失败' : '');
                  const note = String(ev.note || '');
                  const mails = ev.mails !== undefined && ev.mails !== null ? String(ev.mails) : '';
                  const objectText = (
                    <>
                      <span>{primary || newDir}</span>
                      {newDir && primary && <span> → {newDir}</span>}
                      {mailbox && primary && mailbox !== primary && (
                        <span className="text-fg-muted"> · 邮箱 {mailbox}</span>
                      )}
                      {mails && <span className="text-fg-muted">（{mails} 封）</span>}
                    </>
                  );
                  return (
                    <div
                      key={i}
                      className={`grid ${EVENT_GRID} items-start gap-2 rounded-md px-2 py-2.5 text-sm transition-colors hover:bg-slate-50 dark:hover:bg-slate-800/50`}
                    >
                      <span className="whitespace-nowrap pt-0.5 text-center font-mono text-xs leading-5 text-fg-muted">
                        {String(ev.time || '')}
                      </span>
                      <div className="flex justify-center pt-0.5">
                        <Badge tone={vaultActionTone(action)}>
                          {VAULT_ACTION_LABEL[action] || action}
                        </Badge>
                      </div>
                      <div className="flex justify-center pt-0.5">
                        {result ? (
                          <Badge
                            tone={
                              result === 'success'
                                ? 'green'
                                : result === 'fail'
                                  ? 'red'
                                  : 'amber'
                            }
                          >
                            {resultText}
                          </Badge>
                        ) : (
                          <span className="text-xs text-fg-muted">-</span>
                        )}
                      </div>
                      <div className="min-w-0 pt-0.5 text-center text-xs leading-5 text-fg-secondary">
                        {errorTip ? (
                          <Tooltip content={errorTip} nowrap>
                            <span className="inline-block max-w-full cursor-help break-all border-b border-dashed border-slate-300/80 pb-px dark:border-slate-600/80">
                              {objectText}
                            </span>
                          </Tooltip>
                        ) : (
                          <div className="break-all">{objectText}</div>
                        )}
                      </div>
                      <div className="min-w-0 break-words pt-0.5 text-center text-[11px] leading-5 text-amber-600 dark:text-amber-400">
                        {note || <span className="text-fg-muted">-</span>}
                      </div>
                      <div className="flex justify-center pt-0.5">
                        <button
                          type="button"
                          onClick={() => setDetailEvent(ev)}
                          className="rounded-md border border-blue-300 bg-blue-50 px-2 py-1 text-xs text-blue-600 transition-colors hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60"
                        >
                          详情
                        </button>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>
          </div>
        )}
      </Card>

      {exportOpen ? (
        <EventExportDialog
          total={filtered.length}
          onClose={() => setExportOpen(false)}
          onExport={handleExport}
        />
      ) : null}

      <Modal
        open={!!detailEvent}
        title="操作详情"
        width="max-w-2xl"
        onClose={() => setDetailEvent(null)}
        footer={<Button onClick={() => setDetailEvent(null)}>关闭</Button>}
      >
        <pre className="max-h-[60vh] overflow-auto rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-xs leading-5 text-fg-secondary dark:border-slate-700 dark:bg-slate-950 dark:text-gray-200">
          {detailEvent ? JSON.stringify(detailEvent, null, 2) : ''}
        </pre>
      </Modal>

      <Confirm
        open={!!clearTargets}
        title="清空操作记录"
        danger
        confirmText={clearMut.isPending ? '清空中…' : '确认清空'}
        message={
          <div className="space-y-2">
            <p>将清空当前筛选下的 {clearTargets?.length ?? 0} 条操作记录。</p>
            <p className="text-xs text-red-600 dark:text-red-400">
              清空后不可恢复；只清理操作记录，不会删除归档邮件、备份库账号或 Foxmail 数据。
            </p>
          </div>
        }
        onCancel={() => setClearTargets(null)}
        onConfirm={() => clearTargets && !clearMut.isPending && clearMut.mutate(clearTargets)}
      />
    </>
  );
}
