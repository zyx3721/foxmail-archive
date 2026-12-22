import { useEffect, useRef, useState, type RefObject } from 'react';
import { createPortal } from 'react-dom';
import { Button, cn, Icon } from './ui';

export type SelectOption = { value: string; label: string };

/** 统一分页条：左侧展示总数，右侧提供首页、上一页、页码跳转、下一页与尾页。 */
export function Pagination({
  page,
  totalPages,
  total,
  unit,
  onPageChange,
  className,
}: {
  page: number;
  totalPages: number;
  total: number;
  unit: string;
  onPageChange: (page: number) => void;
  className?: string;
}) {
  const safeTotalPages = Math.max(1, totalPages);
  const [pageDraft, setPageDraft] = useState<string | null>(null);
  const pageValue = pageDraft ?? String(page);

  const goToPage = (next: number) => {
    const clamped = Math.min(safeTotalPages, Math.max(1, Math.floor(next) || 1));
    setPageDraft(null);
    onPageChange(clamped);
  };

  return (
    <div
      className={cn(
        'flex flex-wrap items-center justify-between gap-2 border-t border-slate-100 px-3 py-2 text-xs text-fg-muted dark:border-slate-800',
        className
      )}
    >
      <span>
        共 {total.toLocaleString()} {unit}
      </span>
      <div className="flex flex-wrap items-center gap-1">
        <Button variant="secondary" size="sm" disabled={page <= 1} onClick={() => goToPage(1)}>
          首页
        </Button>
        <Button
          variant="secondary"
          size="sm"
          disabled={page <= 1}
          onClick={() => goToPage(page - 1)}
        >
          上一页
        </Button>
        <span className="flex items-center gap-1 tabular-nums">
          第
          <input
            value={pageValue}
            onChange={event => setPageDraft(event.target.value.replace(/[^\d]/g, ''))}
            onKeyDown={event => {
              if (event.key === 'Enter') goToPage(Number(pageValue));
            }}
            onBlur={() => goToPage(Number(pageValue))}
            aria-label="跳转页码"
            className="h-7 w-11 rounded-md border border-slate-300 bg-white px-1 text-center text-xs text-fg outline-none transition-colors focus:border-blue-500 focus:ring-2 focus:ring-blue-100 dark:border-slate-600 dark:bg-slate-800 dark:focus:border-blue-400 dark:focus:ring-blue-900/50"
          />
          / {safeTotalPages} 页
        </span>
        <Button
          variant="secondary"
          size="sm"
          disabled={page >= safeTotalPages}
          onClick={() => goToPage(page + 1)}
        >
          下一页
        </Button>
        <Button
          variant="secondary"
          size="sm"
          disabled={page >= safeTotalPages}
          onClick={() => goToPage(safeTotalPages)}
        >
          尾页
        </Button>
      </div>
    </div>
  );
}

/** 项目统一风格的下拉选择：按钮 + Portal 面板，展开时箭头翻转。 */
export function SelectMenu({
  value,
  options,
  onChange,
  ariaLabel,
  className,
  placeholder = '请选择',
  disabled,
  clearable = false,
}: {
  value: string;
  options: SelectOption[];
  onChange: (value: string) => void;
  ariaLabel: string;
  className?: string;
  placeholder?: string;
  disabled?: boolean;
  clearable?: boolean;
}) {
  const [open, setOpen] = useState(false);
  const [position, setPosition] = useState<{ top: number; left: number; width: number } | null>(
    null
  );
  const buttonRef = useRef<HTMLButtonElement>(null);
  const menuRef = useRef<HTMLDivElement>(null);
  const selected = options.find(option => option.value === value);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (buttonRef.current?.contains(target) || menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onScroll = (event: Event) => {
      const target = event.target;
      if (target instanceof Node && menuRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onResize = () => setOpen(false);
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    window.addEventListener('scroll', onScroll, true);
    window.addEventListener('resize', onResize);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('scroll', onScroll, true);
      window.removeEventListener('resize', onResize);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  const toggle = () => {
    if (disabled) return;
    if (open) {
      setOpen(false);
      return;
    }
    const rect = buttonRef.current?.getBoundingClientRect();
    if (!rect) return;
    const menuWidth = rect.width;
    const estimatedHeight = Math.min(options.length * 40 + 8, 320);
    const spaceBelow = window.innerHeight - rect.bottom;
    const top =
      spaceBelow < estimatedHeight + 8
        ? Math.max(8, rect.top - estimatedHeight - 4)
        : rect.bottom + 4;
    const left = Math.min(Math.max(8, rect.left), window.innerWidth - menuWidth - 8);
    setPosition({ top, left, width: menuWidth });
    setOpen(true);
  };

  return (
    <>
      <button
        ref={buttonRef}
        type="button"
        aria-label={ariaLabel}
        aria-haspopup="listbox"
        aria-expanded={open}
        disabled={disabled}
        onClick={toggle}
        className={cn(
          'inline-flex h-9 items-center justify-between gap-2 rounded-lg border border-slate-300 bg-white px-2.5 text-sm text-fg transition-colors hover:bg-slate-50 disabled:cursor-not-allowed disabled:opacity-50 dark:border-slate-600 dark:bg-slate-800 dark:hover:bg-slate-700',
          className
        )}
      >
        <span className="truncate">{selected?.label ?? placeholder}</span>
        {clearable && value !== '' ? (
          <span
            role="button"
            tabIndex={-1}
            aria-label={`清除${ariaLabel}`}
            title="清除筛选"
            onMouseDown={event => {
              event.preventDefault();
              event.stopPropagation();
            }}
            onClick={event => {
              event.stopPropagation();
              onChange('');
              setOpen(false);
            }}
            className="-mr-1 inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full text-fg-muted transition-colors hover:bg-slate-200/80 hover:text-fg dark:hover:bg-slate-700 dark:hover:text-gray-100"
          >
            <Icon name="close" className="h-3.5 w-3.5" />
          </span>
        ) : (
          <Icon
            name="chevron-down"
            className={cn(
              'h-4 w-4 shrink-0 text-fg-muted transition-transform duration-200',
              open && 'rotate-180'
            )}
          />
        )}
      </button>

      {open && position
        ? createPortal(
            <div
              ref={menuRef}
              role="listbox"
              aria-label={ariaLabel}
              style={{
                position: 'fixed',
                top: position.top,
                left: position.left,
                width: position.width,
                zIndex: 90,
              }}
              className="no-scrollbar max-h-80 overflow-y-auto rounded-xl border border-slate-200 bg-white py-1 shadow-xl dark:border-slate-700 dark:bg-slate-900 dark:shadow-black/40"
            >
              {options.map(option => {
                const active = option.value === value;
                return (
                  <button
                    key={option.value || 'empty'}
                    type="button"
                    role="option"
                    aria-selected={active}
                    onClick={() => {
                      onChange(option.value);
                      setOpen(false);
                    }}
                    className={cn(
                      'flex w-full items-center justify-between gap-2 px-3 py-2.5 text-left text-sm transition-colors',
                      active
                        ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300'
                        : 'text-fg hover:bg-slate-100 dark:hover:bg-slate-800'
                    )}
                  >
                    <span className="truncate">{option.label}</span>
                    {active ? <Icon name="check" className="h-3.5 w-3.5 shrink-0" /> : null}
                  </button>
                );
              })}
            </div>,
            document.body
          )
        : null}
    </>
  );
}

export type DateTimeRange = {
  startDate: string;
  startTime: string;
  endDate: string;
  endTime: string;
};

export const EMPTY_DATE_TIME_RANGE: DateTimeRange = {
  startDate: '',
  startTime: '',
  endDate: '',
  endTime: '',
};

const WEEKDAYS = ['一', '二', '三', '四', '五', '六', '日'];
const PANEL_WIDTH = 640;
const PANEL_HEIGHT = 486;

function formatDateValue(date: Date): string {
  const year = date.getFullYear();
  const month = String(date.getMonth() + 1).padStart(2, '0');
  const day = String(date.getDate()).padStart(2, '0');
  return `${year}-${month}-${day}`;
}

function parseDateValue(value: string): Date | null {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(value);
  if (!match) return null;
  const date = new Date(Number(match[1]), Number(match[2]) - 1, Number(match[3]));
  return Number.isNaN(date.valueOf()) ? null : date;
}

function sameDay(a: Date, b: Date): boolean {
  return (
    a.getFullYear() === b.getFullYear() &&
    a.getMonth() === b.getMonth() &&
    a.getDate() === b.getDate()
  );
}

function formatTimeValue(date: Date): string {
  const pad = (value: number) => String(value).padStart(2, '0');
  return `${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

/** 项目内时间范围选择器：双月面板、开始/结束日期与时间、范围高亮、清空/确定。 */
export function DateRangePicker({
  value,
  onChange,
  ariaLabel = '选择时间范围',
  className,
}: {
  value: DateTimeRange;
  onChange: (value: DateTimeRange) => void;
  ariaLabel?: string;
  className?: string;
}) {
  const [open, setOpen] = useState(false);
  const [position, setPosition] = useState<{ top: number; left: number; width: number } | null>(
    null
  );
  const [draft, setDraft] = useState<DateTimeRange>(value);
  const [activeField, setActiveField] = useState<'start' | 'end'>('start');
  const [hoverDate, setHoverDate] = useState('');
  const [anchorMonth, setAnchorMonth] = useState(() => {
    const base = parseDateValue(value.startDate) ?? new Date();
    return new Date(base.getFullYear(), base.getMonth(), 1);
  });
  const triggerRef = useRef<HTMLButtonElement>(null);
  const panelRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: MouseEvent) => {
      const target = event.target as Node;
      if (triggerRef.current?.contains(target) || panelRef.current?.contains(target)) return;
      setOpen(false);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setOpen(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      document.removeEventListener('mousedown', onPointerDown);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, [open]);

  const toggle = () => {
    if (open) {
      setOpen(false);
      return;
    }
    const rect = triggerRef.current?.getBoundingClientRect();
    if (!rect) return;
    const width = Math.min(PANEL_WIDTH, window.innerWidth - 24);
    const showAbove =
      window.innerHeight - rect.bottom - 8 < PANEL_HEIGHT && rect.top > PANEL_HEIGHT + 8;
    const left = Math.max(
      12,
      Math.min(rect.left + rect.width / 2 - width / 2, window.innerWidth - width - 12)
    );
    setPosition({
      top: showAbove ? rect.top - PANEL_HEIGHT - 8 : rect.bottom + 8,
      left,
      width,
    });
    setDraft(value);
    setActiveField('start');
    setHoverDate('');
    const base = parseDateValue(value.startDate) ?? new Date();
    setAnchorMonth(new Date(base.getFullYear(), base.getMonth(), 1));
    setOpen(true);
  };

  const updateDraft = (patch: Partial<DateTimeRange>) => {
    setDraft(current => ({ ...current, ...patch }));
  };

  const pickDate = (date: Date) => {
    const picked = formatDateValue(date);
    if (activeField === 'start' || !draft.startDate || draft.endDate) {
      updateDraft({
        startDate: picked,
        startTime: draft.startTime || '00:00',
        endDate: '',
        endTime: '',
      });
      setActiveField('end');
      setHoverDate('');
      return;
    }
    if (picked < draft.startDate) {
      updateDraft({
        startDate: picked,
        startTime: draft.startTime || '00:00',
        endDate: draft.startDate,
        endTime: draft.endTime || '23:59',
      });
      setHoverDate('');
      return;
    }
    updateDraft({ endDate: picked, endTime: draft.endTime || '23:59' });
    setHoverDate('');
  };

  const clear = () => {
    setDraft(EMPTY_DATE_TIME_RANGE);
    onChange(EMPTY_DATE_TIME_RANGE);
    setOpen(false);
  };

  const apply = () => {
    if (!draft.startDate || !draft.endDate) return;
    const normalized =
      draft.startDate > draft.endDate
        ? {
            startDate: draft.endDate,
            startTime: draft.endTime || '00:00',
            endDate: draft.startDate,
            endTime: draft.startTime || '23:59',
          }
        : {
            ...draft,
            startTime: draft.startTime || '00:00',
            endTime: draft.endTime || '23:59',
          };
    onChange(normalized);
    setOpen(false);
  };

  const startLabel = value.startDate ? `${value.startDate} ${value.startTime || ''}`.trim() : '';
  const endLabel = value.endDate ? `${value.endDate} ${value.endTime || ''}`.trim() : '';
  const hasValue = Boolean(startLabel || endLabel);
  const complete = Boolean(draft.startDate && draft.endDate);
  const rangeStart = parseDateValue(draft.startDate);
  const rangeEnd = parseDateValue(draft.endDate || (draft.startDate ? hoverDate : ''));
  const selectedDays =
    rangeStart && rangeEnd
      ? Math.abs(Math.round((rangeEnd.getTime() - rangeStart.getTime()) / 86_400_000)) + 1
      : 0;
  const leftMonth = new Date(anchorMonth.getFullYear(), anchorMonth.getMonth(), 1);
  const rightMonth = new Date(anchorMonth.getFullYear(), anchorMonth.getMonth() + 1, 1);

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        aria-label={ariaLabel}
        aria-haspopup="dialog"
        aria-expanded={open}
        onClick={toggle}
        className={cn(
          'inline-flex h-8 min-w-[220px] items-center gap-1.5 rounded-lg border border-slate-300 bg-white px-2.5 text-xs text-fg transition-colors hover:bg-slate-50 dark:border-slate-600 dark:bg-slate-800 dark:hover:bg-slate-700',
          className
        )}
      >
        <Icon name="clock" className="h-3.5 w-3.5 shrink-0 text-fg-muted" />
        <span className="grid min-w-0 flex-1 grid-cols-[1fr_auto_1fr] items-center gap-2">
          <span className={cn('truncate text-center', !startLabel && 'text-fg-muted')}>
            {startLabel || '开始时间'}
          </span>
          <span className="shrink-0 font-medium">至</span>
          <span className={cn('truncate text-center', !endLabel && 'text-fg-muted')}>
            {endLabel || '结束时间'}
          </span>
        </span>
        {hasValue ? (
          <span
            role="button"
            tabIndex={-1}
            aria-label="清空时间范围"
            onClick={event => {
              event.stopPropagation();
              clear();
            }}
            className="grid h-5 w-5 shrink-0 place-items-center rounded-full text-fg-muted hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-700"
          >
            <Icon name="close" className="h-3 w-3" />
          </span>
        ) : null}
      </button>

      {open && position
        ? createPortal(
            <div
              ref={panelRef}
              role="dialog"
              aria-label={ariaLabel}
              style={{
                position: 'fixed',
                top: position.top,
                left: position.left,
                width: position.width,
              }}
              className="z-[90] rounded-xl border border-slate-200 bg-white p-3 shadow-xl dark:border-slate-700 dark:bg-slate-900 dark:shadow-black/40"
            >
              <div className="grid grid-cols-[1fr_auto_1fr] items-center gap-2">
                <div className="grid min-w-0 grid-cols-[1fr_88px] gap-1.5">
                  <DateField
                    value={draft.startDate}
                    active={activeField === 'start'}
                    onClick={() => setActiveField('start')}
                    ariaLabel="开始日期"
                  />
                  <TimeField
                    value={draft.startTime}
                    onChange={startTime => updateDraft({ startTime })}
                    ariaLabel="开始时间"
                  />
                </div>
                <Icon
                  name="chevron-right"
                  className="h-3.5 w-3.5 shrink-0 self-center text-fg-muted"
                />
                <div className="grid min-w-0 grid-cols-[1fr_88px] gap-1.5">
                  <DateField
                    value={draft.endDate}
                    active={activeField === 'end'}
                    onClick={() => setActiveField('end')}
                    ariaLabel="结束日期"
                  />
                  <TimeField
                    value={draft.endTime}
                    onChange={endTime => updateDraft({ endTime })}
                    ariaLabel="结束时间"
                  />
                </div>
              </div>

              <div className="mt-3 flex gap-2">
                <MonthPanel
                  month={leftMonth}
                  start={draft.startDate}
                  end={draft.endDate}
                  hoverDate={hoverDate}
                  onHover={setHoverDate}
                  onPick={pickDate}
                  nav={{
                    prevYear: () =>
                      setAnchorMonth(
                        new Date(anchorMonth.getFullYear() - 1, anchorMonth.getMonth(), 1)
                      ),
                    prevMonth: () =>
                      setAnchorMonth(
                        new Date(anchorMonth.getFullYear(), anchorMonth.getMonth() - 1, 1)
                      ),
                  }}
                />
                <div className="hidden w-px shrink-0 bg-slate-200 dark:bg-slate-700 sm:block" />
                <div className="hidden min-w-0 flex-1 sm:block">
                  <MonthPanel
                    month={rightMonth}
                    start={draft.startDate}
                    end={draft.endDate}
                    hoverDate={hoverDate}
                    onHover={setHoverDate}
                    onPick={pickDate}
                    nav={{
                      nextMonth: () =>
                        setAnchorMonth(
                          new Date(anchorMonth.getFullYear(), anchorMonth.getMonth() + 1, 1)
                        ),
                      nextYear: () =>
                        setAnchorMonth(
                          new Date(anchorMonth.getFullYear() + 1, anchorMonth.getMonth(), 1)
                        ),
                    }}
                  />
                </div>
              </div>

              <div className="mt-3 flex items-center justify-between border-t border-slate-200 pt-2.5 dark:border-slate-700">
                <button
                  type="button"
                  onClick={clear}
                  disabled={!hasValue}
                  className="rounded-md px-2 py-1 text-xs font-medium text-red-600 transition-colors hover:bg-red-50 disabled:cursor-not-allowed disabled:opacity-45 dark:text-red-400 dark:hover:bg-red-950/40"
                >
                  清空
                </button>
                <span className="hidden text-xs text-fg-muted sm:block">
                  {complete ? `已选 ${selectedDays} 天` : '请选择开始和结束时间'}
                </span>
                <button
                  type="button"
                  onClick={apply}
                  disabled={!complete}
                  className="rounded-md border border-blue-300 bg-blue-50 px-3 py-1 text-xs font-medium text-blue-600 transition-colors hover:border-blue-400 hover:bg-blue-100 disabled:cursor-not-allowed disabled:opacity-45 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60"
                >
                  确定
                </button>
              </div>
            </div>,
            document.body
          )
        : null}
    </>
  );
}

function DateField({
  value,
  active,
  onClick,
  ariaLabel,
}: {
  value: string;
  active: boolean;
  onClick: () => void;
  ariaLabel: string;
}) {
  return (
    <button
      type="button"
      aria-label={ariaLabel}
      aria-pressed={active}
      onClick={onClick}
      className={cn(
        'flex h-9 min-w-0 items-center justify-between gap-1 rounded-md border px-2 text-xs transition-colors',
        active
          ? 'border-blue-500 bg-blue-50 text-blue-700 dark:border-blue-500 dark:bg-blue-950/60 dark:text-blue-300'
          : 'border-slate-200 bg-white text-fg hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800'
      )}
    >
      <span className={cn('truncate', !value && 'text-fg-muted')}>{value || '年/月/日'}</span>
      <Icon name="calendar" className="h-3.5 w-3.5 shrink-0 text-fg-muted" />
    </button>
  );
}

function TimeField({
  value,
  onChange,
  ariaLabel,
}: {
  value: string;
  onChange: (value: string) => void;
  ariaLabel: string;
}) {
  const [open, setOpen] = useState(false);
  const wrapRef = useRef<HTMLDivElement>(null);
  const hourRef = useRef<HTMLDivElement>(null);
  const minuteRef = useRef<HTMLDivElement>(null);
  const [hour = '', minute = ''] = value.split(':');

  useEffect(() => {
    if (!open) return;
    const onPointerDown = (event: MouseEvent) => {
      if (!wrapRef.current?.contains(event.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onPointerDown);
    return () => document.removeEventListener('mousedown', onPointerDown);
  }, [open]);

  useEffect(() => {
    if (!open) return;
    if (hourRef.current) hourRef.current.scrollTop = Math.max(0, Number(hour || 0) * 28 - 56);
    if (minuteRef.current) {
      minuteRef.current.scrollTop = Math.max(0, Number(minute || 0) * 28 - 56);
    }
  }, [open, hour, minute]);

  const pick = (part: 'hour' | 'minute', next: number) => {
    const padded = String(next).padStart(2, '0');
    onChange(part === 'hour' ? `${padded}:${minute || '00'}` : `${hour || '00'}:${padded}`);
  };

  return (
    <div ref={wrapRef} className="relative min-w-0">
      <button
        type="button"
        aria-label={ariaLabel}
        aria-expanded={open}
        onClick={() => setOpen(current => !current)}
        className="flex h-9 w-full items-center justify-between gap-1 rounded-md border border-slate-200 bg-white px-2 text-xs text-fg transition-colors hover:bg-slate-50 dark:border-slate-700 dark:bg-slate-900 dark:hover:bg-slate-800"
      >
        <span className={cn('truncate', !value && 'text-fg-muted')}>{value || '--:--'}</span>
        <Icon name="clock" className="h-3.5 w-3.5 shrink-0 text-fg-muted" />
      </button>

      {open ? (
        <div
          role="dialog"
          aria-label={ariaLabel}
          className="absolute right-0 top-full z-[95] mt-1 rounded-lg border border-slate-200 bg-white p-2 shadow-xl dark:border-slate-700 dark:bg-slate-900 dark:shadow-black/40"
        >
          <div className="flex gap-1">
            <TimeColumn
              label="时"
              items={24}
              selected={Number(hour || 0)}
              listRef={hourRef}
              onPick={value => pick('hour', value)}
            />
            <TimeColumn
              label="分"
              items={60}
              selected={Number(minute || 0)}
              listRef={minuteRef}
              onPick={value => pick('minute', value)}
            />
          </div>
          <button
            type="button"
            onClick={() => onChange(formatTimeValue(new Date()))}
            className="mt-1 w-full rounded-md border-t border-slate-200 py-1 text-xs font-medium text-blue-600 hover:bg-slate-100 dark:border-slate-700 dark:text-blue-400 dark:hover:bg-slate-800"
          >
            此刻
          </button>
        </div>
      ) : null}
    </div>
  );
}

function TimeColumn({
  label,
  items,
  selected,
  listRef,
  onPick,
}: {
  label: string;
  items: number;
  selected: number;
  listRef: RefObject<HTMLDivElement | null>;
  onPick: (value: number) => void;
}) {
  return (
    <div className="w-14">
      <p className="mb-1 text-center text-[11px] font-medium text-fg-muted">{label}</p>
      <div
        ref={listRef as RefObject<HTMLDivElement>}
        className="no-scrollbar max-h-44 space-y-0.5 overflow-y-auto"
      >
        {Array.from({ length: items }, (_, value) => (
          <button
            key={value}
            type="button"
            aria-pressed={value === selected}
            onClick={() => onPick(value)}
            className={cn(
              'grid h-7 w-full place-items-center rounded-md text-xs transition-colors',
              value === selected
                ? 'bg-blue-600 font-semibold text-white'
                : 'text-fg hover:bg-slate-100 dark:hover:bg-slate-800'
            )}
          >
            {String(value).padStart(2, '0')}
          </button>
        ))}
      </div>
    </div>
  );
}

function MonthPanel({
  month,
  start,
  end,
  hoverDate,
  onHover,
  onPick,
  nav,
}: {
  month: Date;
  start: string;
  end: string;
  hoverDate: string;
  onHover: (value: string) => void;
  onPick: (date: Date) => void;
  nav: {
    prevYear?: () => void;
    prevMonth?: () => void;
    nextMonth?: () => void;
    nextYear?: () => void;
  };
}) {
  const firstDay = new Date(month.getFullYear(), month.getMonth(), 1);
  const leading = (firstDay.getDay() + 6) % 7;
  const cells = Array.from(
    { length: 42 },
    (_, index) => new Date(month.getFullYear(), month.getMonth(), index - leading + 1)
  );
  const rangeEnd = end || (start ? hoverDate : '');
  const lower = start && rangeEnd ? (start < rangeEnd ? start : rangeEnd) : '';
  const upper = start && rangeEnd ? (start < rangeEnd ? rangeEnd : start) : '';
  const today = new Date();

  return (
    <div className="min-w-0 flex-1">
      <div className="relative mb-2 flex h-8 items-center justify-center">
        {nav.prevYear || nav.prevMonth ? (
          <div className="absolute left-0 flex items-center gap-0.5">
            {nav.prevYear ? (
              <button
                type="button"
                aria-label="上一年"
                onClick={nav.prevYear}
                className="grid h-7 w-7 place-items-center rounded-md text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800"
              >
                <Icon name="chevrons-left" className="h-4 w-4" />
              </button>
            ) : null}
            {nav.prevMonth ? (
              <button
                type="button"
                aria-label="上一个月"
                onClick={nav.prevMonth}
                className="grid h-7 w-7 place-items-center rounded-md text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800"
              >
                <Icon name="chevron-left" className="h-4 w-4" />
              </button>
            ) : null}
          </div>
        ) : null}
        <span className="text-sm font-semibold text-fg">
          {month.getFullYear()} 年 {month.getMonth() + 1} 月
        </span>
        {nav.nextMonth || nav.nextYear ? (
          <div className="absolute right-0 flex items-center gap-0.5">
            {nav.nextMonth ? (
              <button
                type="button"
                aria-label="下一个月"
                onClick={nav.nextMonth}
                className="grid h-7 w-7 place-items-center rounded-md text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800"
              >
                <Icon name="chevron-right" className="h-4 w-4" />
              </button>
            ) : null}
            {nav.nextYear ? (
              <button
                type="button"
                aria-label="下一年"
                onClick={nav.nextYear}
                className="grid h-7 w-7 place-items-center rounded-md text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800"
              >
                <Icon name="chevrons-right" className="h-4 w-4" />
              </button>
            ) : null}
          </div>
        ) : null}
      </div>

      <div className="grid grid-cols-7 gap-1 text-center text-[11px] text-fg-muted">
        {WEEKDAYS.map(day => (
          <span key={day} className="grid h-7 place-items-center font-medium">
            {day}
          </span>
        ))}
        {cells.map(date => {
          const key = formatDateValue(date);
          const inCurrentMonth = date.getMonth() === month.getMonth();
          const isStart = key === start;
          const isEnd = key === end;
          const inRange = Boolean(lower && upper && key > lower && key < upper);
          const isToday = sameDay(date, today);
          return (
            <button
              key={key}
              type="button"
              aria-pressed={isStart || isEnd}
              onClick={() => onPick(date)}
              onMouseEnter={() => onHover(key)}
              onFocus={() => onHover(key)}
              className={cn(
                'grid h-8 place-items-center rounded-md text-xs transition-colors',
                isStart || isEnd
                  ? 'bg-blue-600 font-semibold text-white shadow-sm'
                  : inRange
                    ? 'bg-blue-50 text-blue-700 dark:bg-blue-950/60 dark:text-blue-300'
                    : inCurrentMonth
                      ? 'text-fg hover:bg-slate-100 dark:hover:bg-slate-800'
                      : 'text-fg-muted hover:bg-slate-100 dark:hover:bg-slate-800',
                isToday && !isStart && !isEnd ? 'ring-1 ring-inset ring-blue-500/40' : ''
              )}
            >
              {date.getDate()}
            </button>
          );
        })}
      </div>
    </div>
  );
}
