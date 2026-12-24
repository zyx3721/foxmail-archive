import React, {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useLayoutEffect,
  useMemo,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';

export function cn(...parts: Array<string | false | null | undefined>): string {
  return parts.filter(Boolean).join(' ');
}

type ButtonProps = React.ButtonHTMLAttributes<HTMLButtonElement> & {
  variant?:
    | 'primary'
    | 'secondary'
    | 'danger'
    | 'softDanger'
    | 'ghost'
    | 'success'
    | 'softSuccess'
    | 'softPurple'
    | 'softAmber';
  size?: 'sm' | 'md' | 'icon';
};

export function Button({ variant = 'secondary', size = 'md', className, ...rest }: ButtonProps) {
  const base =
    'inline-flex shrink-0 items-center justify-center gap-1.5 whitespace-nowrap rounded-lg font-medium transition-colors disabled:cursor-not-allowed disabled:opacity-50 focus:outline-none focus-visible:ring-2 focus-visible:ring-offset-1 focus-visible:ring-offset-white dark:focus-visible:ring-offset-slate-900';
  const sizes = {
    sm: 'px-2.5 py-1 text-xs',
    md: 'h-9 px-3.5 text-sm',
    icon: 'h-9 w-9 p-0 text-sm',
  };
  const variants = {
    primary:
      'border border-blue-300 bg-blue-50 text-blue-600 hover:border-blue-400 hover:bg-blue-100 focus-visible:ring-blue-200 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60 dark:focus-visible:ring-blue-900',
    secondary:
      'border border-slate-300 bg-white text-fg hover:bg-slate-50 focus-visible:ring-slate-200 dark:border-slate-600 dark:bg-slate-800 dark:hover:bg-slate-700 dark:focus-visible:ring-slate-700',
    danger:
      'bg-red-600 text-white hover:bg-red-700 focus-visible:ring-red-300 dark:focus-visible:ring-red-800',
    softDanger:
      'border border-red-300 bg-red-50 text-red-600 hover:border-red-400 hover:bg-red-100 focus-visible:ring-red-200 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300 dark:hover:bg-red-950/60 dark:focus-visible:ring-red-900',
    success:
      'bg-emerald-600 text-white hover:bg-emerald-700 focus-visible:ring-emerald-300 dark:focus-visible:ring-emerald-800',
    softSuccess:
      'border border-emerald-300 bg-emerald-50 text-emerald-600 hover:border-emerald-400 hover:bg-emerald-100 focus-visible:ring-emerald-200 dark:border-emerald-800 dark:bg-emerald-950/40 dark:text-emerald-300 dark:hover:bg-emerald-950/60 dark:focus-visible:ring-emerald-900',
    softPurple:
      'border border-purple-300 bg-purple-50 text-purple-600 hover:border-purple-400 hover:bg-purple-100 focus-visible:ring-purple-200 dark:border-purple-800 dark:bg-purple-950/40 dark:text-purple-300 dark:hover:bg-purple-950/60 dark:focus-visible:ring-purple-900',
    softAmber:
      'border border-amber-300 bg-amber-50 text-amber-600 hover:border-amber-400 hover:bg-amber-100 focus-visible:ring-amber-200 dark:border-amber-800 dark:bg-amber-950/40 dark:text-amber-300 dark:hover:bg-amber-950/60 dark:focus-visible:ring-amber-900',
    ghost:
      'text-fg-secondary hover:bg-slate-100 focus-visible:ring-slate-200 dark:hover:bg-slate-800 dark:focus-visible:ring-slate-700',
  };
  return <button className={cn(base, sizes[size], variants[variant], className)} {...rest} />;
}

export function Card({
  title,
  extra,
  children,
  className,
  bodyClassName,
}: {
  title?: React.ReactNode;
  extra?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
  bodyClassName?: string;
}) {
  return (
    <section
      className={cn(
        'rounded-xl border border-slate-200 bg-white shadow-sm dark:border-slate-700 dark:bg-slate-900 dark:shadow-black/20',
        className
      )}
    >
      {(title || extra) && (
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-100 px-4 py-3 dark:border-slate-800">
          <h2 className="text-sm font-semibold text-fg">{title}</h2>
          {extra}
        </div>
      )}
      <div className={cn('p-4', bodyClassName)}>{children}</div>
    </section>
  );
}

export function FolderChips({
  items,
  className,
  center,
}: {
  items: { name: string; mails: number }[];
  className?: string;
  center?: boolean;
}) {
  return (
    <div className={cn('flex flex-wrap gap-1.5', center && 'justify-center', className)}>
      {items.map((f, i) => (
        <span
          key={`${f.name}-${i}`}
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

export function Field({
  label,
  hint,
  children,
  className,
}: {
  label?: React.ReactNode;
  hint?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <label className={cn('block', className)}>
      {label && <span className="mb-1 block text-xs font-medium text-fg-secondary">{label}</span>}
      {children}
      {hint && <span className="mt-1 block text-xs leading-relaxed text-fg-muted">{hint}</span>}
    </label>
  );
}

export const inputCls =
  'w-full rounded-lg border border-slate-300 bg-white px-3 py-2 text-sm text-fg outline-none transition-colors placeholder:text-fg-muted focus:border-blue-500 focus:ring-2 focus:ring-blue-100 disabled:bg-slate-100 dark:border-slate-600 dark:bg-slate-800 dark:focus:border-blue-400 dark:focus:ring-blue-900/50 dark:disabled:bg-slate-800/60';

export function Input(props: React.InputHTMLAttributes<HTMLInputElement>) {
  const { className, ...rest } = props;
  return <input className={cn(inputCls, className)} {...rest} />;
}

export function Textarea(props: React.TextareaHTMLAttributes<HTMLTextAreaElement>) {
  const { className, ...rest } = props;
  return <textarea className={cn(inputCls, 'min-h-[90px] leading-relaxed', className)} {...rest} />;
}

const badgeTones: Record<string, string> = {
  slate: 'bg-slate-100 text-fg-secondary border-slate-200 dark:bg-slate-800 dark:border-slate-600',
  blue: 'bg-blue-50 text-blue-700 border-blue-200 dark:bg-blue-950/60 dark:text-blue-300 dark:border-blue-800',
  green:
    'bg-emerald-50 text-emerald-700 border-emerald-200 dark:bg-emerald-950/60 dark:text-emerald-300 dark:border-emerald-800',
  red: 'bg-red-50 text-red-700 border-red-200 dark:bg-red-950/60 dark:text-red-300 dark:border-red-800',
  amber:
    'bg-amber-50 text-amber-700 border-amber-200 dark:bg-amber-950/60 dark:text-amber-300 dark:border-amber-800',
  purple:
    'bg-purple-50 text-purple-700 border-purple-200 dark:bg-purple-950/60 dark:text-purple-300 dark:border-purple-800',
};

export function Badge({
  tone = 'slate',
  children,
  className,
}: {
  tone?: keyof typeof badgeTones | string;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <span
      className={cn(
        'inline-flex items-center rounded-full border px-2 py-0.5 text-[11px] font-medium leading-4 whitespace-nowrap',
        badgeTones[tone] || badgeTones.slate,
        className
      )}
    >
      {children}
    </span>
  );
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}

/** 将文本中命中的搜索关键词标成高亮，深浅色主题共用同一套配色。 */
export function HighlightText({ text, terms }: { text: string; terms: string[] }) {
  const clean = Array.from(new Set(terms.map(t => t.trim()).filter(Boolean))).sort(
    (a, b) => b.length - a.length
  );
  if (!text || clean.length === 0) return <>{text}</>;
  const re = new RegExp(`(${clean.map(escapeRegExp).join('|')})`, 'gi');
  const parts = text.split(re);
  return (
    <>
      {parts.map((part, i) =>
        i % 2 === 1 && part ? (
          <mark
            key={i}
            className="rounded-sm bg-amber-200/80 px-0.5 text-slate-900 dark:bg-amber-400/30 dark:text-amber-50"
          >
            {part}
          </mark>
        ) : (
          part
        )
      )}
    </>
  );
}

export const VAULT_ACTION_LABEL: Record<string, string> = {
  collect: '采集',
  archive: '存档',
  restore: '还原',
  delete: '删除',
  rename: '改名',
};

export function vaultActionTone(action: string): string {
  switch (action) {
    case 'collect':
      return 'blue';
    case 'archive':
      return 'green';
    case 'restore':
      return 'purple';
    case 'delete':
      return 'red';
    case 'rename':
      return 'amber';
    default:
      return 'slate';
  }
}

export function statusTone(status: string): string {
  switch (status) {
    case '2':
    case 'success':
      return 'green';
    case '1':
    case 'running':
      return 'blue';
    case '3':
    case 'fail':
      return 'red';
    case '4':
    case 'paused':
      return 'amber';
    case '5':
    case 'cancelled':
      return 'slate';
    case 'partial':
      return 'amber';
    default:
      return 'slate';
  }
}

export function ProgressBar({
  value,
  tone = 'blue',
  className,
}: {
  value: number;
  tone?: 'blue' | 'green' | 'red' | 'amber';
  className?: string;
}) {
  const v = Math.max(0, Math.min(100, Number.isFinite(value) ? value : 0));
  const colors = {
    blue: 'bg-blue-500/70 dark:bg-blue-400/70',
    green: 'bg-emerald-500/70 dark:bg-emerald-400/70',
    red: 'bg-red-500/70 dark:bg-red-400/70',
    amber: 'bg-amber-500/70 dark:bg-amber-400/70',
  };
  return (
    <div
      className={cn(
        'h-2 w-full overflow-hidden rounded-full bg-slate-200/60 dark:bg-slate-700/50',
        className
      )}
    >
      <div
        className={cn('h-full rounded-full transition-all duration-300', colors[tone])}
        style={{ width: `${v}%` }}
      />
    </div>
  );
}

export function Modal({
  open,
  title,
  onClose,
  children,
  footer,
  width = 'max-w-lg',
}: {
  open: boolean;
  title?: React.ReactNode;
  onClose: () => void;
  children: React.ReactNode;
  footer?: React.ReactNode;
  width?: string;
}) {
  if (!open) return null;
  return (
    <div
      className="modal-backdrop fixed inset-0 z-50 flex items-center justify-center bg-slate-900/40 p-4 dark:bg-black/60"
      onMouseDown={onClose}
    >
      <div
        className={cn(
          'modal-panel flex max-h-[90vh] w-full flex-col overflow-hidden rounded-xl bg-white shadow-2xl dark:border dark:border-slate-700 dark:bg-slate-900 dark:shadow-black/40',
          width
        )}
        onMouseDown={e => e.stopPropagation()}
      >
        <div className="flex items-center justify-between border-b border-slate-100 px-5 py-3 dark:border-slate-800">
          <h3 className="text-base font-semibold text-fg">{title}</h3>
          <button
            type="button"
            onClick={onClose}
            className="flex h-8 w-8 shrink-0 items-center justify-center rounded-lg text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-200 dark:hover:bg-slate-800 dark:focus-visible:ring-blue-900"
            aria-label="关闭"
          >
            <Icon name="close" className="h-4 w-4" />
          </button>
        </div>
        <div className="flex-1 overflow-auto px-5 py-4">{children}</div>
        {footer && (
          <div className="flex justify-end gap-2 border-t border-slate-100 px-5 py-3 dark:border-slate-800">
            {footer}
          </div>
        )}
      </div>
    </div>
  );
}

export function Confirm({
  open,
  title,
  message,
  confirmText = '确认',
  danger,
  confirmDisabled,
  cancelDisabled,
  onConfirm,
  onCancel,
  children,
}: {
  open: boolean;
  title: string;
  message?: React.ReactNode;
  confirmText?: string;
  danger?: boolean;
  confirmDisabled?: boolean;
  cancelDisabled?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
  children?: React.ReactNode;
}) {
  const close = () => {
    if (!cancelDisabled) onCancel();
  };
  return (
    <Modal
      open={open}
      title={title}
      onClose={close}
      footer={
        <>
          <Button disabled={cancelDisabled} onClick={close}>
            取消
          </Button>
          <Button
            variant={danger ? 'softDanger' : 'primary'}
            disabled={confirmDisabled}
            onClick={onConfirm}
          >
            {confirmText}
          </Button>
        </>
      }
    >
      {message && <div className="text-sm leading-relaxed text-fg-secondary">{message}</div>}
      {children}
    </Modal>
  );
}

export function Empty({ text, action }: { text: string; action?: React.ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed border-slate-200 bg-slate-50/50 px-4 py-10 text-sm text-fg-muted dark:border-slate-700 dark:bg-slate-900/40">
      <span>{text}</span>
      {action}
    </div>
  );
}

// ---------- Icons ----------

export type IconName =
  | 'overview'
  | 'probe'
  | 'tasks'
  | 'batch'
  | 'browse'
  | 'collect'
  | 'foxmail'
  | 'vault'
  | 'push'
  | 'logs'
  | 'settings'
  | 'archive'
  | 'package'
  | 'activity'
  | 'check-circle'
  | 'x-circle'
  | 'info'
  | 'alert'
  | 'close'
  | 'refresh'
  | 'chevron-right'
  | 'sun'
  | 'moon'
  | 'trash'
  | 'calendar'
  | 'clock'
  | 'chevron-left'
  | 'chevron-down'
  | 'chevrons-left'
  | 'chevrons-right'
  | 'check';

const ICON_PATHS: Record<IconName, React.ReactNode> = {
  overview: (
    <>
      <rect x="3" y="3" width="7" height="7" rx="1" />
      <rect x="14" y="3" width="7" height="7" rx="1" />
      <rect x="3" y="14" width="7" height="7" rx="1" />
      <rect x="14" y="14" width="7" height="7" rx="1" />
    </>
  ),
  probe: (
    <>
      <circle cx="11" cy="11" r="7" />
      <path d="m20 20-3.5-3.5" />
    </>
  ),
  tasks: (
    <>
      <path d="M4 6h10M4 12h10M4 18h7" />
      <path d="m16 16 2 2 4-4" />
    </>
  ),
  batch: (
    <>
      <path d="m12 3 9 5-9 5-9-5 9-5Z" />
      <path d="m3 12 9 5 9-5" />
      <path d="m3 16 9 5 9-5" />
    </>
  ),
  browse: (
    <>
      <rect x="3" y="5" width="18" height="14" rx="2" />
      <path d="m3 7 9 6 9-6" />
    </>
  ),
  collect: (
    <>
      <path d="M12 3v12M7 11l5 5 5-5M4 21h16" />
    </>
  ),
  foxmail: (
    <>
      <path d="M3 7h5l2 2h11v10a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1z" />
    </>
  ),
  vault: (
    <>
      <path d="M3 6h18v4H3zM5 10v9h14v-9M10 14h4" />
    </>
  ),
  push: (
    <>
      <rect x="3" y="4" width="18" height="6" rx="1" />
      <rect x="3" y="14" width="18" height="6" rx="1" />
      <path d="M7 7h.01M7 17h.01M11 7h5M11 17h5" />
    </>
  ),
  logs: (
    <>
      <path d="M8 6h13M8 12h13M8 18h13M3.5 6h.01M3.5 12h.01M3.5 18h.01" />
    </>
  ),
  settings: (
    <>
      <circle cx="12" cy="12" r="3" />
      <path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 1 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 1 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 1 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9a1.65 1.65 0 0 0 1.51 1H21a2 2 0 1 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1z" />
    </>
  ),
  archive: (
    <>
      <rect x="3" y="4" width="18" height="4" rx="1" />
      <path d="M5 8v10a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8" />
      <path d="M10 12h4" />
    </>
  ),
  package: (
    <>
      <path d="m12 3 8 4.5v9L12 21l-8-4.5v-9L12 3Z" />
      <path d="m4 7.5 8 4.5 8-4.5M12 12v9" />
    </>
  ),
  activity: (
    <>
      <path d="M3 12h4l2.5-7 5 14 2.5-7H21" />
    </>
  ),
  'check-circle': (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="m8.5 12 2.5 2.5 4.5-5" />
    </>
  ),
  'x-circle': (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="m9 9 6 6M15 9l-6 6" />
    </>
  ),
  info: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 11v5" />
      <path d="M12 8h.01" />
    </>
  ),
  alert: (
    <>
      <path d="M10.3 3.9 2.5 17.2A1.7 1.7 0 0 0 4 19.8h16a1.7 1.7 0 0 0 1.5-2.6L13.7 3.9a2 2 0 0 0-3.4 0Z" />
      <path d="M12 9v4" />
      <path d="M12 17h.01" />
    </>
  ),
  close: (
    <>
      <path d="m6 6 12 12M18 6 6 18" />
    </>
  ),
  refresh: (
    <>
      <path d="M21 12a9 9 0 0 1-15.5 6.2L3 16" />
      <path d="M3 21v-5h5" />
      <path d="M3 12a9 9 0 0 1 15.5-6.2L21 8" />
      <path d="M21 3v5h-5" />
    </>
  ),
  'chevron-right': (
    <>
      <path d="m9 6 6 6-6 6" />
    </>
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 2v2M12 20v2M4.9 4.9l1.4 1.4M17.7 17.7l1.4 1.4M2 12h2M20 12h2M4.9 19.1l1.4-1.4M17.7 6.3l1.4-1.4" />
    </>
  ),
  moon: (
    <>
      <path d="M21 12.8A9 9 0 1 1 11.2 3a7 7 0 0 0 9.8 9.8Z" />
    </>
  ),
  trash: (
    <>
      <path d="M3 6h18M8 6V4h8v2M6 6l1 14h10l1-14M10 11v5M14 11v5" />
    </>
  ),
  calendar: (
    <>
      <rect x="3" y="5" width="18" height="16" rx="2" />
      <path d="M16 3v4M8 3v4M3 11h18" />
    </>
  ),
  clock: (
    <>
      <circle cx="12" cy="12" r="9" />
      <path d="M12 7v5l3 2" />
    </>
  ),
  'chevron-left': (
    <>
      <path d="m15 6-6 6 6 6" />
    </>
  ),
  'chevron-down': (
    <>
      <path d="m6 9 6 6 6-6" />
    </>
  ),
  'chevrons-left': (
    <>
      <path d="m11 6-6 6 6 6M19 6l-6 6 6 6" />
    </>
  ),
  'chevrons-right': (
    <>
      <path d="m13 6 6 6-6 6M5 6l6 6-6 6" />
    </>
  ),
  check: (
    <>
      <path d="m5 12 4 4 10-10" />
    </>
  ),
};

export function Icon({ name, className }: { name: IconName; className?: string }) {
  return (
    <svg
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      aria-hidden="true"
      className={cn('h-4 w-4 shrink-0', className)}
    >
      {ICON_PATHS[name]}
    </svg>
  );
}

// ---------- Tooltip ----------

export function Tooltip({
  content,
  children,
  side = 'top',
  align = 'center',
  wide = false,
  nowrap = false,
  fluid = false,
  className,
}: {
  content: React.ReactNode;
  children: React.ReactNode;
  side?: 'top' | 'bottom';
  align?: 'center' | 'start';
  wide?: boolean;
  nowrap?: boolean;
  fluid?: boolean;
  className?: string;
}) {
  const anchorRef = useRef<HTMLSpanElement>(null);
  const tipRef = useRef<HTMLDivElement>(null);
  const timerRef = useRef<number | undefined>();
  const [open, setOpen] = useState(false);
  const [coords, setCoords] = useState<{
    left: number;
    top: number;
    placement: 'top' | 'bottom';
    maxWidth?: number;
  } | null>(null);

  useEffect(() => {
    return () => {
      if (timerRef.current) window.clearTimeout(timerRef.current);
    };
  }, []);

  useLayoutEffect(() => {
    if (!open) return;
    const anchor = anchorRef.current;
    const tip = tipRef.current;
    if (!anchor || !tip) return;
    const a = anchor.getBoundingClientRect();
    const vw = document.documentElement.clientWidth;
    const vh = document.documentElement.clientHeight;
    const gap = 8;
    const margin = 8;
    const maxWidth = fluid ? Math.max(160, vw - a.left - margin) : undefined;
    if (maxWidth !== undefined) tip.style.maxWidth = `${maxWidth}px`;
    const tw = tip.offsetWidth;
    const th = tip.offsetHeight;
    let placement: 'top' | 'bottom' = side;
    const overflowTop = a.top - th - gap < margin;
    const overflowBottom = a.bottom + th + gap > vh - margin;
    if (placement === 'top' && overflowTop) placement = 'bottom';
    else if (placement === 'bottom' && overflowBottom) placement = 'top';
    if (overflowTop && overflowBottom) {
      placement = a.top > vh - a.bottom ? 'top' : 'bottom';
    }
    let left: number;
    if (align === 'start' || fluid) {
      left = a.left;
    } else {
      left = a.left + a.width / 2 - tw / 2;
    }
    if (left + tw > vw - margin) left = vw - margin - tw;
    if (left < margin) left = margin;
    const top = placement === 'top' ? a.top - gap : a.bottom + gap;
    setCoords({ left, top, placement, maxWidth });
  }, [open, side, align, content, fluid, wide, nowrap]);

  if (!content) return <>{children}</>;

  const show = () => {
    if (timerRef.current) window.clearTimeout(timerRef.current);
    timerRef.current = window.setTimeout(() => {
      setCoords(null);
      setOpen(true);
    }, 120);
  };
  const hide = () => {
    if (timerRef.current) window.clearTimeout(timerRef.current);
    setOpen(false);
    setCoords(null);
  };

  return (
    <>
      <span
        ref={anchorRef}
        className={cn('inline-flex', className)}
        onMouseEnter={show}
        onMouseLeave={hide}
        onFocus={show}
        onBlur={hide}
        onMouseDown={hide}
      >
        {children}
      </span>
      {open &&
        createPortal(
          <div
            ref={tipRef}
            role="tooltip"
            style={{
              left: coords ? coords.left : -9999,
              top: coords ? coords.top : -9999,
              transform: coords && coords.placement === 'top' ? 'translateY(-100%)' : undefined,
              visibility: coords ? 'visible' : 'hidden',
              maxWidth:
                coords?.maxWidth !== undefined
                  ? `${coords.maxWidth}px`
                  : fluid || nowrap
                    ? 'calc(100vw - 16px)'
                    : wide
                      ? 'min(560px, calc(100vw - 16px))'
                      : 'min(320px, calc(100vw - 16px))',
            }}
            className={cn(
              'pointer-events-none fixed z-[200] rounded-lg border border-slate-700 bg-slate-800 px-2.5 py-1.5 text-xs leading-5 text-gray-100 shadow-xl dark:border-slate-500 dark:bg-slate-700',
              (wide || fluid) && !nowrap && 'break-all',
              nowrap && 'whitespace-nowrap'
            )}
          >
            {content}
          </div>,
          document.body
        )}
    </>
  );
}

// ---------- Toast ----------

type ToastKind = 'ok' | 'err' | 'info' | 'warn';
interface ToastItem {
  id: number;
  msg: string;
  kind: ToastKind;
}

const TOAST_META: Record<ToastKind, { icon: IconName; box: string; iconWrap: string }> = {
  ok: {
    icon: 'check-circle',
    box: 'border-emerald-200 dark:border-emerald-800',
    iconWrap: 'bg-emerald-50 text-emerald-600 dark:bg-emerald-950/60 dark:text-emerald-400',
  },
  err: {
    icon: 'x-circle',
    box: 'border-red-200 dark:border-red-800',
    iconWrap: 'bg-red-50 text-red-600 dark:bg-red-950/60 dark:text-red-400',
  },
  info: {
    icon: 'info',
    box: 'border-blue-200 dark:border-blue-800',
    iconWrap: 'bg-blue-50 text-blue-600 dark:bg-blue-950/60 dark:text-blue-400',
  },
  warn: {
    icon: 'alert',
    box: 'border-amber-200 dark:border-amber-800',
    iconWrap: 'bg-amber-50 text-amber-600 dark:bg-amber-950/60 dark:text-amber-400',
  },
};

const ToastCtx = createContext<{ toast: (msg: string, kind?: ToastKind) => void }>({
  toast: () => undefined,
});

export function ToastProvider({ children }: { children: React.ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([]);
  const dismiss = useCallback((id: number) => {
    setItems(x => x.filter(t => t.id !== id));
  }, []);
  const toast = useCallback((msg: string, kind: ToastKind = 'info') => {
    const id = Date.now() + Math.random();
    setItems(x => [...x, { id, msg, kind }].slice(-4));
    window.setTimeout(
      () => setItems(x => x.filter(t => t.id !== id)),
      kind === 'err' ? 5500 : 3600
    );
  }, []);
  const value = useMemo(() => ({ toast }), [toast]);
  return (
    <ToastCtx.Provider value={value}>
      {children}
      <div
        className="pointer-events-none fixed left-1/2 top-5 z-[100] flex w-[calc(100vw-2rem)] max-w-[440px] -translate-x-1/2 flex-col items-center gap-2"
        aria-live="polite"
      >
        {items.map(t => {
          const meta = TOAST_META[t.kind];
          return (
            <div
              key={t.id}
              role={t.kind === 'err' ? 'alert' : 'status'}
              className={cn(
                'toast-item pointer-events-auto flex w-fit max-w-full items-start gap-2.5 rounded-xl border bg-white/95 px-3.5 py-3 text-sm text-fg shadow-lg shadow-slate-900/10 backdrop-blur-sm dark:bg-slate-900/95 dark:shadow-black/30',
                meta.box
              )}
            >
              <span
                className={cn(
                  'mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-full',
                  meta.iconWrap
                )}
              >
                <Icon name={meta.icon} className="h-4 w-4" />
              </span>
              <span className="min-w-0 break-all pt-0.5 leading-5">{t.msg}</span>
              <button
                type="button"
                onClick={() => dismiss(t.id)}
                className="-mr-1 shrink-0 rounded-md p-0.5 text-fg-muted transition-colors hover:bg-slate-100 hover:text-fg dark:hover:bg-slate-800"
                aria-label="关闭提示"
              >
                <Icon name="close" className="h-3.5 w-3.5" />
              </button>
            </div>
          );
        })}
      </div>
    </ToastCtx.Provider>
  );
}

export function useToast() {
  return useContext(ToastCtx);
}
