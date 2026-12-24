import { useEffect, useMemo, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, fmtDuration, fmtSize, ProbeFolder, ProbeState, TaskPrefill } from '../api';
import { Badge, Button, Card, Empty, Field, Input, ProgressBar, useToast } from '../ui';

function ProbeFolderTable({
  folders,
  avgBps,
  interactive,
  selected,
  onToggle,
}: {
  folders: ProbeFolder[];
  avgBps: number;
  interactive: boolean;
  selected: Set<string>;
  onToggle: (raw: string) => void;
}) {
  return (
    <div className="overflow-x-auto rounded-lg border border-slate-200 dark:border-slate-700">
      <table className="w-full text-sm">
        <thead className="bg-slate-50 dark:bg-slate-800/60 text-left text-xs text-fg-muted">
          <tr>
            {interactive && <th className="w-10 px-3 py-2"></th>}
            <th className="px-3 py-2 font-medium">文件夹</th>
            <th className="px-3 py-2 text-right font-medium">邮件数</th>
            <th className="px-3 py-2 text-right font-medium">体积</th>
            <th className="px-3 py-2 text-right font-medium">预计耗时</th>
            <th className="px-3 py-2 text-right font-medium">最早邮件</th>
          </tr>
        </thead>
        <tbody className="divide-y divide-slate-100 dark:divide-slate-800">
          {folders.map(f => (
            <tr
              key={f.raw}
              className={
                f.mails === 0 ? 'text-fg-muted' : 'hover:bg-slate-50/70 dark:hover:bg-slate-800/40'
              }
            >
              {interactive && (
                <td className="px-3 py-2">
                  <input
                    type="checkbox"
                    className="h-4 w-4 accent-blue-600"
                    checked={selected.has(f.raw)}
                    disabled={f.mails === 0}
                    onChange={() => onToggle(f.raw)}
                  />
                </td>
              )}
              <td className="px-3 py-2 font-medium text-fg">{f.display}</td>
              <td className="px-3 py-2 text-right tabular-nums">{f.mails.toLocaleString()}</td>
              <td className="px-3 py-2 text-right tabular-nums">{fmtSize(f.size)}</td>
              <td
                className={
                  'px-3 py-2 text-right tabular-nums ' + (f.size > 0 ? 'text-fg' : 'text-fg-muted')
                }
              >
                {f.size > 0 ? fmtDuration(f.size / (avgBps || 1.2 * 1024 * 1024)) : '-'}
              </td>
              <td
                className={
                  'px-3 py-2 text-right tabular-nums ' + (f.oldest ? 'text-fg' : 'text-fg-muted')
                }
              >
                {f.oldest || '-'}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function ProbePage({
  onStartArchive,
}: {
  onStartArchive: (prefill: TaskPrefill) => void;
}) {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [mailbox, setMailbox] = useState('');
  const [password, setPassword] = useState('');
  const [host, setHost] = useState('imap.exmail.qq.com');
  const [port, setPort] = useState(993);
  const [selected, setSelected] = useState<Set<string>>(new Set());

  const { data: state } = useQuery({
    queryKey: ['probeState'],
    queryFn: () => api<ProbeState>('/probe/state'),
    refetchInterval: query => {
      const current = query.state.data as ProbeState | undefined;
      return current?.status === 'running' ? 800 : false;
    },
  });

  const running = state?.status === 'running';
  const result = state?.result || null;

  useEffect(() => {
    if (state && state.mailbox) {
      setMailbox(state.mailbox);
      setHost(state.host || 'imap.exmail.qq.com');
      setPort(state.port || 993);
    }
  }, [state?.mailbox, state?.host, state?.port, state?.status]);

  useEffect(() => {
    if (state?.status === 'success' && state.result) {
      setSelected(new Set(state.result.folders.filter(f => f.mails > 0).map(f => f.raw)));
    }
  }, [state?.status, state?.started_at, state?.finished_at]);

  const mutation = useMutation({
    mutationFn: () =>
      api<ProbeState>('/probe', {
        body: { mailbox: mailbox.trim(), password, host: host.trim(), port: Number(port) || 993 },
      }),
    onSuccess: st => {
      qc.setQueryData(['probeState'], st);
      qc.invalidateQueries({ queryKey: ['probeState'] });
      toast('已开始预检，可切换到其他页面，完成后结果会保留', 'info');
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const clearMut = useMutation({
    mutationFn: () => api<ProbeState>('/probe/state', { method: 'DELETE' }),
    onSuccess: st => {
      qc.setQueryData(['probeState'], st);
      qc.invalidateQueries({ queryKey: ['probeState'] });
      setSelected(new Set());
      setPassword('');
      toast('已删除预检记录', 'ok');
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
    if (!password.trim()) {
      toast('密码不会保存，请重新输入邮箱密码 / 授权码后再开始归档', 'err');
      return;
    }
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

  const foldersTotal = state?.folders_total || 0;
  const foldersDone = state?.folders_done || 0;
  const folderMailsDone = state?.folder_mails_done || 0;
  const folderMailsTotal = state?.folder_mails_total || 0;
  const progress =
    foldersTotal > 0
      ? Math.min(
          100,
          ((foldersDone + (folderMailsTotal > 0 ? folderMailsDone / folderMailsTotal : 0)) /
            foldersTotal) *
            100
        )
      : 0;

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
          <Field label="密码 / 客户端授权码" hint="仅在内存中使用，不存盘、不写日志">
            <Input
              type="password"
              value={password}
              onChange={e => setPassword(e.target.value)}
              placeholder="邮箱密码或授权码（刷新/切换页面后需重新输入）"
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
            disabled={mutation.isPending || running || !mailbox.trim() || !password}
            onClick={() => mutation.mutate()}
          >
            {running ? '正在预检…' : mutation.isPending ? '正在提交…' : '开始预检'}
          </Button>
          {running && <span className="text-xs text-fg-muted">可切换页面，预检会继续进行</span>}
        </div>
      </Card>

      {running && (
        <Card
          title={
            <span>
              正在预检 · <span className="font-mono">{state?.mailbox}</span>
            </span>
          }
          extra={
            <div className="flex items-center gap-2">
              <Badge tone="blue">{foldersTotal || '…'} 个文件夹</Badge>
              {result?.workers ? <Badge tone="purple">{result.workers} 条连接</Badge> : null}
            </div>
          }
        >
          <div className="mb-1 flex flex-wrap items-center justify-between gap-2 text-xs">
            <span className="text-fg-secondary">
              当前：{state?.current_folder || '连接邮箱、读取文件夹列表…'}
            </span>
            <span className="font-medium text-fg">{progress.toFixed(0)}%</span>
          </div>
          <ProgressBar value={progress} />
          <div className="mt-2 text-xs text-fg-muted">
            已完成 {foldersDone}/{foldersTotal || '…'} 个文件夹 · 已统计{' '}
            {result?.total_mails?.toLocaleString() ?? 0} 封 · {fmtSize(result?.total_size ?? 0)}
            {folderMailsTotal > 0 && (
              <>
                {' · '}当前文件夹 {folderMailsDone}/{folderMailsTotal} 封
              </>
            )}
          </div>
          {result && result.folders.length > 0 && (
            <div className="mt-3">
              <ProbeFolderTable
                folders={result.folders}
                avgBps={result.avg_bps || 0}
                interactive={false}
                selected={selected}
                onToggle={toggle}
              />
            </div>
          )}
        </Card>
      )}

      {state?.status === 'fail' && (
        <Card
          title={
            <span>
              预检失败 · <span className="font-mono">{state.mailbox}</span>
            </span>
          }
          extra={
            <div className="flex items-center gap-2">
              <Badge tone="red">失败</Badge>
              <Button
                size="sm"
                variant="softDanger"
                disabled={clearMut.isPending}
                onClick={() => clearMut.mutate()}
              >
                {clearMut.isPending ? '删除中…' : '删除预检'}
              </Button>
            </div>
          }
        >
          <div className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs leading-relaxed text-red-700 dark:border-red-800 dark:bg-red-950/40 dark:text-red-300">
            {state.error || '预检失败'}
          </div>
          {result && result.folders.length > 0 && (
            <div className="mt-3">
              <ProbeFolderTable
                folders={result.folders}
                avgBps={result.avg_bps || 0}
                interactive={false}
                selected={selected}
                onToggle={toggle}
              />
            </div>
          )}
        </Card>
      )}

      {state?.status === 'success' && result && (
        <Card
          title={
            <span>
              预检结果 · <span className="font-mono">{result.mailbox}</span>
            </span>
          }
          extra={
            <div className="flex flex-wrap items-center justify-end gap-2">
              <Badge tone="blue">{result.total_mails} 封</Badge>
              <Badge tone="slate">{fmtSize(result.total_size)}</Badge>
              <Badge tone="purple">{result.workers} 条连接并行</Badge>
              <Button
                size="sm"
                variant="softDanger"
                disabled={clearMut.isPending}
                onClick={() => clearMut.mutate()}
              >
                {clearMut.isPending ? '删除中…' : '删除预检'}
              </Button>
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
                  <b className="font-semibold">
                    {fmtDuration(
                      result.est_seconds > 0 && picked.size === result.total_size
                        ? result.est_seconds
                        : picked.size / (result.avg_bps || 1.2 * 1024 * 1024)
                    )}
                  </b>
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

          <ProbeFolderTable
            folders={result.folders}
            avgBps={result.avg_bps || 0}
            interactive
            selected={selected}
            onToggle={toggle}
          />
          <p className="mt-3 text-xs leading-relaxed text-fg-muted">
            提示：系统告警邮件又多又小，真正耗时的大头往往是带大附件的邮件——想省时间先看体积，再看封数。点右上角「按所选开始归档」后，
            邮箱、密码与勾选会自动带到「归档任务」页，确认后点「开始归档」。
          </p>
        </Card>
      )}

      {(!state || state.status === 'idle') && !mutation.isPending && (
        <Empty text="填写邮箱与密码后点击「开始预检」，先看清每个文件夹再决定归档哪些" />
      )}
    </div>
  );
}
