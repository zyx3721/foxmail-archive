import { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, CollectAccount, CollectJob, CollectStatus, fmtDuration, fmtSize } from '../api';
import {
  Badge,
  Button,
  Card,
  Confirm,
  Empty,
  Field,
  Input,
  Modal,
  ProgressBar,
  statusTone,
  Textarea,
  Tooltip,
  useToast,
} from '../ui';

const ACCOUNT_STATUS: Record<string, string> = {
  waiting: '排队中',
  running: '采集中',
  success: '已完成',
  partial: '部分完成',
  fail: '失败',
  cancelled: '已停止',
};

function accountPercent(a: CollectAccount): number {
  let done = 0;
  let total = 0;
  for (const f of a.folders || []) {
    done += f.done;
    total += f.total;
  }
  if (total > 0) return Math.min(100, (done / total) * 100);
  if (a.status === 'success') return 100;
  return 0;
}

function collectElapsedSeconds(job: CollectJob): number | null {
  if (!job.started || !job.finished) return null;
  const start = new Date(job.started.replace(' ', 'T')).getTime();
  const end = new Date(job.finished.replace(' ', 'T')).getTime();
  if (!Number.isFinite(start) || !Number.isFinite(end)) return null;
  return Math.max(0, Math.round((end - start) / 1000));
}

export default function VaultCollectPage() {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [text, setText] = useState('');
  const [password, setPassword] = useState('');
  const [host, setHost] = useState('imap.exmail.qq.com');
  const [port, setPort] = useState(993);
  const [restart, setRestart] = useState(false);
  const [resumeTarget, setResumeTarget] = useState<{ job: CollectJob; emails: string[] } | null>(
    null
  );
  const [resumePassword, setResumePassword] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<{ job: CollectJob; email?: string } | null>(
    null
  );

  const statusQ = useQuery({
    queryKey: ['collectStatus'],
    queryFn: () => api<CollectStatus>('/vault/collect/status'),
    refetchInterval: 2000,
  });
  const jobs = statusQ.data?.recent || [];
  const runningCount = jobs.filter(j => j.status === 'running').length;
  const busyEmails = new Set<string>();
  for (const j of jobs) {
    if (j.status !== 'running') continue;
    for (const a of j.accounts || []) {
      if (a.status === 'waiting' || a.status === 'running') busyEmails.add(a.email.toLowerCase());
    }
  }

  const startMut = useMutation({
    mutationFn: () =>
      api('/vault/collect', {
        body: {
          text,
          password,
          host: host.trim(),
          port: Number(port) || 993,
          restart,
        },
      }),
    onSuccess: () => {
      toast('采集任务已启动，可在下方任务列表查看进度', 'ok');
      setPassword('');
      qc.invalidateQueries({ queryKey: ['collectStatus'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const cancelMut = useMutation({
    mutationFn: (id: string) => api('/vault/collect/cancel', { method: 'POST', body: { id } }),
    onSuccess: () => toast('已发送停止请求，已采部分会保留', 'ok'),
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const openResume = (target: { job: CollectJob; emails: string[] }) => {
    setResumePassword('');
    setResumeTarget(target);
  };
  const closeResume = () => {
    setResumeTarget(null);
    setResumePassword('');
  };
  const deleteMut = useMutation({
    mutationFn: () => {
      if (!deleteTarget) throw new Error('没有选择要删除的任务');
      return api('/vault/collect/delete', {
        method: 'POST',
        body: deleteTarget.email
          ? { id: deleteTarget.job.id, emails: [deleteTarget.email] }
          : { id: deleteTarget.job.id },
      });
    },
    onSuccess: () => {
      toast(deleteTarget?.email ? '已删除邮箱及临时目录' : '已删除任务及临时目录', 'ok');
      setDeleteTarget(null);
      qc.invalidateQueries({ queryKey: ['collectStatus'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const removeAccountMut = useMutation({
    mutationFn: (v: { id: string; email: string }) =>
      api('/vault/collect/delete', { method: 'POST', body: { id: v.id, emails: [v.email] } }),
    onSuccess: () => {
      toast('已删除邮箱', 'ok');
      qc.invalidateQueries({ queryKey: ['collectStatus'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  const resumeMut = useMutation({
    mutationFn: () => {
      if (!resumeTarget) throw new Error('没有可继续采集的邮箱');
      return api('/vault/collect/resume', {
        body: {
          id: resumeTarget.job.id,
          emails: resumeTarget.emails,
          password: resumePassword,
        },
      });
    },
    onSuccess: () => {
      toast('已提交继续采集，将在原任务中继续', 'ok');
      closeResume();
      qc.invalidateQueries({ queryKey: ['collectStatus'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  return (
    <div className="space-y-4">
      <Card
        title="备份库采集"
        extra={
          <span className="text-xs text-fg-muted">
            直连 IMAP 把整个邮箱抓成 Foxmail 账号目录；不登录 Foxmail、不写服务器
          </span>
        }
      >
        <div className="grid gap-4 lg:grid-cols-5">
          <Field
            className="lg:col-span-3"
            label="要采集的邮箱（一行一个，逗号/空格/分号分隔也可）"
            hint="同一批可用统一密码；某个账号密码不同，请拆成另一批或使用命令行。可连续提交多批任务，同一邮箱不会同时在两个运行中任务里采集。采集结果写入「备份库目录」，可在设置里查看当前目录。"
          >
            <Textarea
              rows={8}
              value={text}
              onChange={e => setText(e.target.value)}
              placeholder={'zhangsan@example.com\nlisi@example.com\nwangwu@example.com'}
              className="font-mono text-xs"
            />
          </Field>
          <div className="space-y-3 lg:col-span-2">
            <Field label="统一密码 / 客户端授权码" hint="仅内存使用，不落盘、不写日志">
              <Input
                type="password"
                value={password}
                onChange={e => setPassword(e.target.value)}
                autoComplete="off"
              />
            </Field>
            <div className="grid grid-cols-3 gap-2">
              <Field label="IMAP 服务器" className="col-span-2">
                <Input value={host} onChange={e => setHost(e.target.value)} />
              </Field>
              <Field label="端口">
                <Input type="number" value={port} onChange={e => setPort(Number(e.target.value))} />
              </Field>
            </div>
            <label className="flex cursor-pointer items-center gap-2 text-xs text-fg-secondary">
              <input
                type="checkbox"
                className="h-4 w-4 accent-blue-600"
                checked={restart}
                onChange={e => setRestart(e.target.checked)}
              />
              忽略之前中断的部分，重新采集
            </label>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="primary"
                disabled={startMut.isPending || !text.trim() || !password}
                onClick={() => startMut.mutate()}
              >
                {startMut.isPending ? '提交中…' : '开始采集'}
              </Button>
            </div>
            <div className="rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-800/50 p-2.5 text-xs leading-relaxed text-fg-muted">
              说明：采集生成的是 Foxmail for Mac 账号目录格式。Windows 上采到备份库后，请在「灌入
              Foxmail」启动本机只读 IMAP 服务， 让 Windows 版 Foxmail
              自己把邮件收进去。中断后再次采集默认从已采部分继续。
            </div>
          </div>
        </div>
      </Card>

      <Card
        title="任务进度"
        extra={
          runningCount > 0 ? (
            <span className="text-xs text-fg-muted">{runningCount} 个任务运行中</span>
          ) : null
        }
      >
        {jobs.length === 0 && <Empty text="还没有采集任务。粘贴邮箱名单、填写统一密码后开始。" />}
        {jobs.length > 0 && (
          <div className="space-y-4">
            {jobs.map(job => {
              const elapsed = collectElapsedSeconds(job);
              const canResumeJob = job.status !== 'running';
              const canDeleteJob = canResumeJob && !!job.deletable;
              const jobDeleteBusy =
                canDeleteJob &&
                (job.accounts || []).some(
                  a => a.resumable && busyEmails.has(a.email.toLowerCase())
                );
              const resumableEmails = canResumeJob
                ? (job.accounts || [])
                    .filter(a => a.resumable && !busyEmails.has(a.email.toLowerCase()))
                    .map(a => a.email)
                : [];
              return (
                <div
                  key={job.id}
                  className="rounded-lg border border-slate-200 dark:border-slate-700 bg-white dark:bg-slate-900 p-4"
                >
                  <div className="flex flex-wrap items-start justify-between gap-2">
                    <div className="min-w-0 space-y-1">
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge tone={statusTone(job.status)}>
                          {ACCOUNT_STATUS[job.status] || job.status}
                        </Badge>
                        <span className="text-xs text-fg-muted">
                          开始 {job.started}
                          {job.finished ? ` · 结束 ${job.finished}` : ''}
                          {elapsed !== null ? ` · 耗时 ${fmtDuration(elapsed)}` : ''} · {job.host}:
                          {job.port}
                        </span>
                      </div>
                      {job.current && (
                        <div className="text-xs text-fg-muted">当前：{job.current}</div>
                      )}
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      {resumableEmails.length > 0 && (
                        <Button
                          size="sm"
                          variant="primary"
                          onClick={() => openResume({ job, emails: resumableEmails })}
                        >
                          全部继续采集（{resumableEmails.length}）
                        </Button>
                      )}
                      {canDeleteJob &&
                        (jobDeleteBusy ? (
                          <Tooltip content="任务中有邮箱正在其他任务中采集，暂不能删除">
                            <span>
                              <Button size="sm" variant="softDanger" disabled>
                                全部删除
                              </Button>
                            </span>
                          </Tooltip>
                        ) : (
                          <Button
                            size="sm"
                            variant="softDanger"
                            onClick={() => setDeleteTarget({ job })}
                          >
                            全部删除
                          </Button>
                        ))}
                      {job.status === 'running' && (
                        <Button
                          size="sm"
                          variant="softDanger"
                          disabled={cancelMut.isPending}
                          onClick={() => cancelMut.mutate(job.id)}
                        >
                          停止
                        </Button>
                      )}
                    </div>
                  </div>
                  {job.error &&
                    job.status !== 'partial' &&
                    !(job.accounts || []).some(a => a.error) && (
                      <div className="mt-3 rounded-lg border border-red-200 dark:border-red-800 bg-red-50 dark:bg-red-950/40 px-3 py-2 text-xs leading-relaxed text-red-700 dark:text-red-300">
                        {job.error}
                      </div>
                    )}
                  <div className="mt-3 space-y-3">
                    {(job.accounts || []).map(a => {
                      const pct = accountPercent(a);
                      const isBusy = busyEmails.has(a.email.toLowerCase());
                      const showFailedDelete = canResumeJob && a.status === 'fail';
                      const showJobAccountDelete = canDeleteJob && a.resumable && !showFailedDelete;
                      return (
                        <div
                          key={a.email}
                          className="rounded-lg border border-slate-200 dark:border-slate-700 p-3"
                        >
                          <div className="flex flex-wrap items-center justify-between gap-2">
                            <div className="flex flex-wrap items-center gap-2">
                              <span className="font-mono text-sm font-medium text-fg">
                                {a.email}
                              </span>
                              <Badge tone={statusTone(a.status)}>
                                {ACCOUNT_STATUS[a.status] || a.status}
                              </Badge>
                              <span className="text-xs text-fg-muted">
                                {a.folders_done}/{a.folders_total} 文件夹 · {a.mails} 封 ·{' '}
                                {fmtSize(a.bytes)}
                              </span>
                              {a.failed > 0 && <Badge tone="amber">{a.failed} 封失败</Badge>}
                            </div>
                            <div className="flex items-center gap-2">
                              <span className="text-xs font-medium text-fg-muted">
                                {pct.toFixed(0)}%
                              </span>
                              {canResumeJob &&
                                a.resumable &&
                                (isBusy ? (
                                  <Tooltip content="该邮箱正在其他任务中采集">
                                    <span>
                                      <Button size="sm" variant="primary" disabled>
                                        继续采集
                                      </Button>
                                    </span>
                                  </Tooltip>
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="primary"
                                    onClick={() => openResume({ job, emails: [a.email] })}
                                  >
                                    继续采集
                                  </Button>
                                ))}
                              {showFailedDelete &&
                                (isBusy ? (
                                  <Tooltip content="该邮箱正在其他任务中采集，暂不能删除">
                                    <span>
                                      <Button size="sm" variant="softDanger" disabled>
                                        删除
                                      </Button>
                                    </span>
                                  </Tooltip>
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="softDanger"
                                    disabled={removeAccountMut.isPending}
                                    onClick={() =>
                                      removeAccountMut.mutate({ id: job.id, email: a.email })
                                    }
                                  >
                                    删除
                                  </Button>
                                ))}
                              {showJobAccountDelete &&
                                (isBusy ? (
                                  <Tooltip content="该邮箱正在其他任务中采集，暂不能删除">
                                    <span>
                                      <Button size="sm" variant="softDanger" disabled>
                                        删除
                                      </Button>
                                    </span>
                                  </Tooltip>
                                ) : (
                                  <Button
                                    size="sm"
                                    variant="softDanger"
                                    onClick={() => setDeleteTarget({ job, email: a.email })}
                                  >
                                    删除
                                  </Button>
                                ))}
                            </div>
                          </div>
                          <div className="mt-2">
                            <ProgressBar
                              value={pct}
                              tone={
                                a.status === 'success'
                                  ? 'green'
                                  : a.status === 'fail'
                                    ? 'red'
                                    : 'blue'
                              }
                            />
                          </div>
                          {a.error && (
                            <div
                              className={
                                'mt-2 rounded-md px-2.5 py-1.5 text-xs leading-relaxed ' +
                                (a.status === 'fail'
                                  ? 'bg-red-50 dark:bg-red-950/40 text-red-700 dark:text-red-300'
                                  : 'bg-amber-50 dark:bg-amber-950/40 text-amber-700 dark:text-amber-300')
                              }
                            >
                              {a.error}
                            </div>
                          )}
                          {a.folders && a.folders.length > 0 && (
                            <div className="mt-2 grid gap-1.5 sm:grid-cols-2 xl:grid-cols-3">
                              {a.folders.map((f, i) => {
                                const fp = f.total > 0 ? (f.done / f.total) * 100 : 0;
                                return (
                                  <div
                                    key={i}
                                    className="rounded-md border border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-800/50 px-2.5 py-1.5"
                                  >
                                    <div className="flex items-center justify-between gap-2 text-xs">
                                      <span className="truncate text-fg-secondary">{f.name}</span>
                                      <span className="whitespace-nowrap tabular-nums text-fg-muted">
                                        {f.done}/{f.total}
                                        {f.total === 0 ? ' 空' : ''}
                                      </span>
                                    </div>
                                    <ProgressBar
                                      value={fp}
                                      className="mt-1 h-1"
                                      tone={f.total > 0 && f.done >= f.total ? 'green' : 'blue'}
                                    />
                                  </div>
                                );
                              })}
                            </div>
                          )}
                        </div>
                      );
                    })}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </Card>

      <Confirm
        open={!!deleteTarget}
        danger
        title={deleteTarget?.email ? `删除邮箱 · ${deleteTarget.email}` : '删除采集任务'}
        message={
          deleteTarget?.email
            ? '将删除该邮箱在任务中的记录，并删除备份库目录下的 .collect-<邮箱>.partial 临时目录；已完成的备份账号不受影响。'
            : '将删除该采集任务及其中未完成邮箱的 .collect-<邮箱>.partial 临时目录；已完成的备份账号不受影响。'
        }
        confirmText={deleteMut.isPending ? '删除中…' : '确认删除'}
        confirmDisabled={deleteMut.isPending}
        onConfirm={() => deleteMut.mutate()}
        onCancel={() => {
          if (!deleteMut.isPending) setDeleteTarget(null);
        }}
      />

      <Modal
        open={!!resumeTarget}
        title={
          resumeTarget && resumeTarget.emails.length > 1
            ? `全部继续采集（${resumeTarget.emails.length} 个邮箱）`
            : `继续采集 · ${resumeTarget?.emails[0] || ''}`
        }
        onClose={closeResume}
        footer={
          <>
            <Button onClick={closeResume}>取消</Button>
            <Button
              variant="primary"
              disabled={!resumePassword || resumeMut.isPending}
              onClick={() => resumeMut.mutate()}
            >
              {resumeMut.isPending ? '提交中…' : '开始继续采集'}
            </Button>
          </>
        }
      >
        <p className="mb-3 text-sm leading-relaxed text-fg-secondary">
          出于安全考虑，邮箱密码不会保存。继续采集需要重新输入密码，将在原任务中继续；已采部分会自动跳过，从断点继续抓取。
        </p>
        {resumeTarget && resumeTarget.emails.length > 1 && (
          <div className="mb-3 rounded-lg border border-slate-200 dark:border-slate-700 bg-slate-50/70 dark:bg-slate-800/50 p-2.5 text-xs leading-relaxed text-fg-secondary">
            {resumeTarget.emails.join('、')}
          </div>
        )}
        {resumeTarget && (
          <div className="mb-3 text-xs text-fg-muted">
            服务器：{resumeTarget.job.host}:{resumeTarget.job.port}
          </div>
        )}
        <Field label="统一密码 / 客户端授权码">
          <Input
            type="password"
            value={resumePassword}
            onChange={e => setResumePassword(e.target.value)}
            onKeyDown={e => {
              if (e.key === 'Enter' && resumePassword && !resumeMut.isPending) resumeMut.mutate();
            }}
            autoComplete="off"
            autoFocus
          />
        </Field>
      </Modal>
    </div>
  );
}
