import { useMemo, useState } from 'react';
import { useMutation } from '@tanstack/react-query';
import { api, fmtDuration, fmtSize, ProbeResult, TaskPrefill } from '../api';
import { Badge, Button, Card, Empty, Field, Input, useToast } from '../ui';

export default function ProbePage({
  onStartArchive,
}: {
  onStartArchive: (prefill: TaskPrefill) => void;
}) {
  const { toast } = useToast();
  const [mailbox, setMailbox] = useState('');
  const [password, setPassword] = useState('');
  const [host, setHost] = useState('imap.exmail.qq.com');
  const [port, setPort] = useState(993);
  const [result, setResult] = useState<ProbeResult | null>(null);
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const mutation = useMutation({
    mutationFn: () =>
      api<ProbeResult>('/probe', {
        body: { mailbox: mailbox.trim(), password, host: host.trim(), port: Number(port) || 993 },
      }),
    onSuccess: r => {
      setResult(r);
      setSelected(new Set(r.folders.filter(f => f.mails > 0).map(f => f.raw)));
      toast(`预检完成：${r.total_mails} 封 / ${fmtSize(r.total_size)}`, 'ok');
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const picked = useMemo(() => {
    if (!result) return { mails: 0, size: 0, count: 0 };
    let mails = 0;
    let size = 0;
    let count = 0;
    for (const f of result.folders) {
      if (selected.has(f.raw)) {
        mails += f.mails;
        size += f.size;
        count++;
      }
    }
    return { mails, size, count };
  }, [result, selected]);

  const toggle = (raw: string) => {
    setSelected(prev => {
      const next = new Set(prev);
      if (next.has(raw)) next.delete(raw);
      else next.add(raw);
      return next;
    });
  };

  const allSelected =
    !!result && result.folders.filter(f => f.mails > 0).every(f => selected.has(f.raw));

  const startArchive = () => {
    if (!result) return;
    const avg = result.avg_bps > 0 ? result.avg_bps : 1.2 * 1024 * 1024;
    onStartArchive({
      mailbox: mailbox.trim(),
      password,
      host: host.trim() || result.host,
      port: Number(port) || result.port,
      folders: result.folders.filter(f => selected.has(f.raw)).map(f => f.raw),
      est_size: picked.size,
      est_seconds: picked.size > 0 ? picked.size / avg : 0,
    });
  };

  return (
    <div className="space-y-4">
      <Card
        title="邮箱预检"
        extra={
          <span className="text-xs text-fg-muted">
            只连邮箱统计各文件夹的封数和体积，一封邮件都不下载
          </span>
        }
      >
        <div className="grid gap-3 md:grid-cols-2 xl:grid-cols-4">
          <Field label="邮箱地址">
            <Input
              value={mailbox}
              onChange={e => setMailbox(e.target.value)}
              placeholder="例如 zhangsan@sunline.cn"
              autoComplete="off"
            />
          </Field>
          <Field label="密码 / 客户端授权码" hint="仅用于本次连接，不存盘、不写日志">
            <Input
              type="password"
              value={password}
              onChange={e => setPassword(e.target.value)}
              placeholder="邮箱密码或授权码"
              autoComplete="off"
            />
          </Field>
          <Field label="IMAP 服务器">
            <Input value={host} onChange={e => setHost(e.target.value)} autoComplete="off" />
          </Field>
          <Field label="端口">
            <Input type="number" value={port} onChange={e => setPort(Number(e.target.value))} />
          </Field>
        </div>
        <div className="mt-3 flex items-center gap-3">
          <Button
            variant="primary"
            disabled={mutation.isPending || !mailbox.trim() || !password}
            onClick={() => mutation.mutate()}
          >
            {mutation.isPending ? '正在连接统计…' : '开始预检'}
          </Button>
        </div>
      </Card>

      {result && (
        <Card
          title={
            <span>
              预检结果 · <span className="font-mono">{result.mailbox}</span>
            </span>
          }
          extra={
            <div className="flex items-center gap-2">
              <Badge tone="blue">{result.total_mails} 封</Badge>
              <Badge tone="slate">{fmtSize(result.total_size)}</Badge>
              <Badge tone="purple">{result.workers} 条连接并行</Badge>
            </div>
          }
        >
          {result.total_mails === 0 && (
            <div className="mb-3 rounded-lg border border-amber-200 dark:border-amber-800/70 bg-amber-50 dark:bg-amber-950/40 px-3 py-2 text-xs leading-relaxed text-amber-800 dark:text-amber-200">
              该邮箱内没有可读邮件。全是 0 说明 IMAP 可能没真正开启，或邮件不在可读文件夹里。
            </div>
          )}

          <div className="mb-3 flex flex-wrap items-center justify-between gap-3 rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-800/50 px-3 py-2.5">
            <div className="text-sm text-fg">
              已选 <b>{picked.count}</b> 个文件夹，共 <b>{picked.mails.toLocaleString()}</b> 封 /{' '}
              <b>{fmtSize(picked.size)}</b>
              {picked.size > 0 && (
                <span className="ml-2 text-fg-muted">
                  · 预计耗时 约{' '}
                  {fmtDuration(
                    result.est_seconds > 0 && picked.size === result.total_size
                      ? result.est_seconds
                      : picked.size / (result.avg_bps || 1.2 * 1024 * 1024)
                  )}
                </span>
              )}
            </div>
            <div className="flex items-center gap-2">
              <Button
                size="sm"
                onClick={() =>
                  setSelected(
                    allSelected
                      ? new Set()
                      : new Set(result.folders.filter(f => f.mails > 0).map(f => f.raw))
                  )
                }
              >
                {allSelected ? '取消全选' : '全选'}
              </Button>
              <Button
                size="sm"
                variant="primary"
                disabled={picked.count === 0}
                onClick={startArchive}
              >
                按所选开始归档 →
              </Button>
            </div>
          </div>

          <div className="overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-700">
            <table className="w-full text-sm">
              <thead className="bg-slate-50 dark:bg-slate-800/60 text-left text-xs text-fg-muted">
                <tr>
                  <th className="w-10 px-3 py-2"></th>
                  <th className="px-3 py-2 font-medium">文件夹</th>
                  <th className="px-3 py-2 text-right font-medium">邮件数</th>
                  <th className="px-3 py-2 text-right font-medium">体积</th>
                  <th className="px-3 py-2 text-right font-medium">预计耗时</th>
                  <th className="px-3 py-2 font-medium">最早邮件</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
                {result.folders.map(f => (
                  <tr
                    key={f.raw}
                    className={
                      f.mails === 0
                        ? 'text-fg-muted'
                        : 'hover:bg-slate-50/70 dark:hover:bg-slate-800/40'
                    }
                  >
                    <td className="px-3 py-2">
                      <input
                        type="checkbox"
                        className="h-4 w-4 accent-blue-600"
                        checked={selected.has(f.raw)}
                        disabled={f.mails === 0}
                        onChange={() => toggle(f.raw)}
                      />
                    </td>
                    <td className="px-3 py-2 font-medium text-fg">{f.display}</td>
                    <td className="px-3 py-2 text-right tabular-nums">
                      {f.mails.toLocaleString()}
                    </td>
                    <td className="px-3 py-2 text-right tabular-nums">{fmtSize(f.size)}</td>
                    <td className="px-3 py-2 text-right tabular-nums text-fg-muted">
                      {f.size > 0
                        ? fmtDuration(f.size / (result.avg_bps || 1.2 * 1024 * 1024))
                        : '-'}
                    </td>
                    <td className="px-3 py-2 text-fg-muted">{f.oldest || '-'}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="mt-3 text-xs leading-relaxed text-fg-muted">
            提示：系统告警邮件又多又小，真正耗时的大头往往是带大附件的邮件——想省时间先看体积，再看封数。点右上角「按所选开始归档」后，
            邮箱、密码与勾选会自动带到「归档任务」页，确认后点「开始归档」。
          </p>
        </Card>
      )}

      {!result && !mutation.isPending && (
        <Empty text="填写邮箱与密码后点击「开始预检」，先看清每个文件夹再决定归档哪些" />
      )}
    </div>
  );
}
