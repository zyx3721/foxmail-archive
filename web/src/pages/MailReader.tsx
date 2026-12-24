import { useEffect, useRef, useState } from 'react';
import { useQuery } from '@tanstack/react-query';
import { api, fmtSize, MailView, qs } from '../api';
import { Button, Empty, Icon, Modal } from '../ui';

export interface MailReaderTarget {
  taskId: string;
  folder: string;
  name: string;
}

const previewScrollbarStyle = `<style>
  html { overflow: auto !important; }
  body { overflow: visible !important; max-width: 100% !important; }
  body * { max-width: 100% !important; }
  img { max-width: 100% !important; height: auto !important; cursor: zoom-in !important; }
  table { max-width: 100% !important; }
  *::-webkit-scrollbar { width: 10px; height: 10px; }
  *::-webkit-scrollbar-track { background: transparent; }
  *::-webkit-scrollbar-thumb { background-color: rgba(100, 116, 139, 0.42); border: 2px solid transparent; border-radius: 999px; background-clip: padding-box; }
  *::-webkit-scrollbar-thumb:hover { background-color: rgba(71, 85, 105, 0.65); }
  *::-webkit-scrollbar-corner { background: transparent; }
  *::-webkit-scrollbar-button { display: none; }
  @supports not selector(::-webkit-scrollbar) { * { scrollbar-width: thin; scrollbar-color: rgba(100, 116, 139, 0.42) transparent; } }
</style>`;

function withPreviewScrollbar(html: string): string {
  if (/<\/head>/i.test(html)) {
    return html.replace(/<\/head>/i, match => previewScrollbarStyle + match);
  }
  if (/<head[^>]*>/i.test(html)) {
    return html.replace(/<head[^>]*>/i, match => match + previewScrollbarStyle);
  }
  if (/<html[^>]*>/i.test(html)) {
    return html.replace(
      /<html[^>]*>/i,
      match => match + '<head>' + previewScrollbarStyle + '</head>'
    );
  }
  return `<!doctype html><html><head><meta charset="utf-8">${previewScrollbarStyle}</head><body>${html}</body></html>`;
}

export default function MailReader({
  target,
  onClose,
}: {
  target: MailReaderTarget | null;
  onClose: () => void;
}) {
  const frameRef = useRef<HTMLIFrameElement | null>(null);
  const overlayRef = useRef<HTMLDivElement | null>(null);
  const dragRef = useRef<{
    startX: number;
    startY: number;
    originX: number;
    originY: number;
  } | null>(null);
  const [zoomed, setZoomed] = useState<{ src: string; alt: string } | null>(null);
  const [view, setView] = useState({ scale: 1, x: 0, y: 0 });
  const [dragging, setDragging] = useState(false);

  const openZoomed = (src: string, alt: string) => {
    setView({ scale: 1, x: 0, y: 0 });
    setZoomed({ src, alt });
  };
  const mailQ = useQuery({
    queryKey: ['mailView', target?.taskId, target?.folder, target?.name],
    queryFn: () =>
      api<MailView>(
        `/browse/tasks/${target!.taskId}/mail` + qs({ folder: target!.folder, name: target!.name })
      ),
    enabled: !!target,
  });
  const data = mailQ.data;
  const p = data?.parsed;

  useEffect(() => {
    setZoomed(null);
    setView({ scale: 1, x: 0, y: 0 });
  }, [target?.taskId, target?.folder, target?.name]);

  useEffect(() => {
    if (!zoomed) return;
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setZoomed(null);
    };
    const frameDoc = frameRef.current?.contentDocument;
    window.addEventListener('keydown', onKeyDown);
    frameDoc?.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener('keydown', onKeyDown);
      frameDoc?.removeEventListener('keydown', onKeyDown);
    };
  }, [zoomed]);

  useEffect(() => {
    if (!zoomed) return;
    const el = overlayRef.current;
    if (!el) return;
    const onWheel = (e: WheelEvent) => {
      e.preventDefault();
      const rect = el.getBoundingClientRect();
      const cx = e.clientX - rect.left - rect.width / 2;
      const cy = e.clientY - rect.top - rect.height / 2;
      setView(prev => {
        const factor = Math.exp(-e.deltaY * 0.0015);
        const scale = Math.min(8, Math.max(0.2, prev.scale * factor));
        const ratio = scale / prev.scale;
        return {
          scale,
          x: cx - (cx - prev.x) * ratio,
          y: cy - (cy - prev.y) * ratio,
        };
      });
    };
    el.addEventListener('wheel', onWheel, { passive: false });
    return () => el.removeEventListener('wheel', onWheel);
  }, [zoomed]);

  const startDrag = (e: React.PointerEvent<HTMLImageElement>) => {
    e.preventDefault();
    e.stopPropagation();
    e.currentTarget.setPointerCapture(e.pointerId);
    dragRef.current = {
      startX: e.clientX,
      startY: e.clientY,
      originX: view.x,
      originY: view.y,
    };
    setDragging(true);
  };

  const moveDrag = (e: React.PointerEvent<HTMLImageElement>) => {
    const drag = dragRef.current;
    if (!drag) return;
    setView(prev => ({
      ...prev,
      x: drag.originX + (e.clientX - drag.startX),
      y: drag.originY + (e.clientY - drag.startY),
    }));
  };

  const endDrag = (e: React.PointerEvent<HTMLImageElement>) => {
    if (dragRef.current) {
      try {
        e.currentTarget.releasePointerCapture(e.pointerId);
      } catch {
        /* ignore */
      }
    }
    dragRef.current = null;
    setDragging(false);
  };

  const bindPreviewImages = () => {
    const doc = frameRef.current?.contentDocument;
    if (!doc) return;
    Array.from(doc.images).forEach(img => {
      if (img.dataset.mailZoomBound === '1') return;
      img.dataset.mailZoomBound = '1';
      img.addEventListener('click', e => {
        const src = img.currentSrc || img.src;
        if (!src) return;
        e.preventDefault();
        e.stopPropagation();
        openZoomed(src, img.alt || '');
      });
    });
  };

  return (
    <>
      <Modal
        open={!!target}
        title="邮件内容"
        width="max-w-4xl"
        onClose={onClose}
        footer={
          <div className="flex w-full items-center justify-end gap-2">
            {data && (
              <a
                className="inline-flex h-9 items-center justify-center rounded-lg border border-blue-300 bg-blue-50 px-3.5 text-sm font-medium text-blue-600 transition-colors hover:border-blue-400 hover:bg-blue-100 hover:text-blue-700 focus:outline-none focus-visible:ring-2 focus-visible:ring-blue-200 dark:border-blue-800 dark:bg-blue-950/40 dark:text-blue-300 dark:hover:bg-blue-950/60 dark:focus-visible:ring-blue-900"
                href={data.raw_url}
              >
                下载邮件
              </a>
            )}
            <Button onClick={onClose}>关闭</Button>
          </div>
        }
      >
        {mailQ.isLoading && <Empty text="正在读取邮件…" />}
        {mailQ.isError && (
          <div className="text-sm text-red-600 dark:text-red-400">
            {(mailQ.error as Error).message}
          </div>
        )}
        {p && (
          <div className="space-y-3">
            <div>
              <h3 className="text-base font-semibold leading-relaxed text-fg">
                {p.subject || '（无主题）'}
              </h3>
              <div className="mt-2 space-y-1 text-xs text-fg-muted">
                <div>
                  <span className="text-fg-muted">发件人：</span>
                  {p.from || '-'}
                </div>
                <div>
                  <span className="text-fg-muted">收件人：</span>
                  {p.to || '-'}
                </div>
                {p.cc ? (
                  <div>
                    <span className="text-fg-muted">抄送：</span>
                    {p.cc}
                  </div>
                ) : null}
                <div>
                  <span className="text-fg-muted">时间：</span>
                  {p.date || '-'}
                </div>
                <div className="flex flex-wrap items-center gap-x-4">
                  <span>
                    <span className="text-fg-muted">文件夹：</span>
                    {data.folder || '-'}
                  </span>
                  <span>
                    <span className="text-fg-muted">大小：</span>
                    {data.size != null ? fmtSize(data.size) : '-'}
                  </span>
                </div>
              </div>
            </div>
            {!!p.attachments && p.attachments.length > 0 && (
              <div className="rounded-lg border border-slate-200 bg-slate-50/70 p-2.5 dark:border-slate-700 dark:bg-slate-800/50">
                <div className="mb-1 text-xs font-medium text-fg-muted">
                  附件（{p.attachments.length}）
                </div>
                <div className="flex flex-wrap gap-2">
                  {p.attachments.map((a, i) => (
                    <a
                      key={i}
                      href={
                        `/api/browse/tasks/${encodeURIComponent(data.task_id)}/attachment` +
                        qs({ folder: data.folder, name: data.name, index: i })
                      }
                      className="inline-flex items-center gap-1.5 rounded-md border border-slate-200 bg-white px-2 py-1 text-xs text-fg-secondary transition-colors hover:border-blue-300 hover:bg-blue-50 hover:text-blue-700 dark:border-slate-700 dark:bg-slate-900 dark:hover:border-blue-700 dark:hover:bg-blue-950/40 dark:hover:text-blue-300"
                    >
                      <Icon name="collect" className="h-3 w-3 shrink-0 text-fg-muted" />
                      <span>{a.name}</span>
                      <span className="text-fg-muted">({fmtSize(a.size)})</span>
                    </a>
                  ))}
                </div>
              </div>
            )}
            {p.html ? (
              <iframe
                ref={frameRef}
                title="邮件正文"
                sandbox="allow-same-origin"
                srcDoc={withPreviewScrollbar(p.html)}
                onLoad={bindPreviewImages}
                className="block h-[55vh] w-full rounded-lg border border-slate-200 bg-white dark:border-slate-700 dark:bg-slate-900"
              />
            ) : (
              <pre className="max-h-[55vh] overflow-auto whitespace-pre-wrap rounded-lg border border-slate-200 bg-slate-50 p-3 text-xs leading-relaxed text-fg dark:border-slate-700 dark:bg-slate-800/60">
                {p.text || '（无正文内容）'}
              </pre>
            )}
          </div>
        )}
      </Modal>
      {zoomed && (
        <div
          ref={overlayRef}
          className="fixed inset-0 z-[120] flex items-center justify-center overflow-hidden bg-slate-950/80 p-4 backdrop-blur-sm"
          onClick={() => setZoomed(null)}
          role="dialog"
          aria-modal="true"
          aria-label="图片放大预览"
        >
          <img
            src={zoomed.src}
            alt={zoomed.alt}
            draggable={false}
            onPointerDown={startDrag}
            onPointerMove={moveDrag}
            onPointerUp={endDrag}
            onPointerCancel={endDrag}
            onDoubleClick={e => {
              e.stopPropagation();
              setView({ scale: 1, x: 0, y: 0 });
            }}
            onClick={e => e.stopPropagation()}
            style={{ transform: `translate(${view.x}px, ${view.y}px) scale(${view.scale})` }}
            className={
              'max-h-[90vh] max-w-[94vw] touch-none select-none rounded-lg bg-white object-contain shadow-2xl ' +
              (dragging ? 'cursor-grabbing' : 'cursor-grab')
            }
          />
          <button
            type="button"
            onClick={() => setZoomed(null)}
            className="absolute right-4 top-4 flex h-9 w-9 items-center justify-center rounded-full bg-slate-900/75 text-white transition-colors hover:bg-slate-900"
            aria-label="关闭图片预览"
          >
            <Icon name="close" className="h-4 w-4" />
          </button>
          <div className="pointer-events-none absolute bottom-4 left-1/2 -translate-x-1/2 rounded-full bg-slate-900/75 px-3 py-1.5 text-xs text-slate-100">
            {Math.round(view.scale * 100)}% · 滚轮缩放 · 按住拖动 · 双击重置 · 点击空白处或按 Esc
            关闭
          </div>
        </div>
      )}
    </>
  );
}
