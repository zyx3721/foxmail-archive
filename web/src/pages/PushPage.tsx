import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, fmtSize, IngestReport, PushState, VaultState } from '../api';
import { Badge, Button, Card, Empty, Field, FolderChips, Input, useToast } from '../ui';

export default function PushPage() {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [port, setPort] = useState(143);
  const [password, setPassword] = useState('foxmail');
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const logRef = useRef<HTMLPreElement>(null);

  const { data: state } = useQuery({
    queryKey: ['pushState'],
    queryFn: () => api<PushState>('/push/state'),
    refetchInterval: 2000,
  });
  const { data: vault } = useQuery({
    queryKey: ['vaultState'],
    queryFn: () => api<VaultState>('/vault/state'),
    refetchInterval: 15000,
  });

  useEffect(() => {
    if (state?.running) {
      setPort(state.port);
      setPassword(state.password);
    }
  }, [state?.running]); // eslint-disable-line react-hooks/exhaustive-deps

  useEffect(() => {
    if (logRef.current) logRef.current.scrollTop = logRef.current.scrollHeight;
  }, [state?.log?.length]);

  const selectableAccountKey = (state?.accounts || [])
    .filter(a => !a.exists)
    .map(a => a.name)
    .join('\n');
  useEffect(() => {
    const names = new Set((state?.accounts || []).filter(a => !a.exists).map(a => a.name));
    setSelected(prev => {
      let changed = false;
      const next = new Set<string>();
      for (const name of prev) {
        if (names.has(name)) next.add(name);
        else changed = true;
      }
      return changed ? next : prev;
    });
  }, [selectableAccountKey]); // eslint-disable-line react-hooks/exhaustive-deps

  const accounts = state?.accounts || [];
  const selectableAccounts = accounts.filter(a => !a.exists);
  const selectedNames = selectableAccounts.filter(a => selected.has(a.name)).map(a => a.name);
  const allSelected =
    selectableAccounts.length > 0 && selectedNames.length === selectableAccounts.length;
  const ingestReport: IngestReport | null = state?.last_ingest ?? null;
  const isWin = vault?.is_win ?? true;
  const currentPort = state?.running ? state.port : Number(port) || 143;
  const currentPwd = state?.running ? state.password : password || 'foxmail';
  const winPwdOk = !isWin || currentPwd === 'foxmail';

  const startMut = useMutation({
    mutationFn: () =>
      api<{ port: number }>('/push/start', {
        body: { port: Number(port) || 143, password: password || 'foxmail' },
      }),
    onSuccess: () => {
      toast('本机只读 IMAP 服务已启动', 'ok');
      qc.invalidateQueries({ queryKey: ['pushState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const stopMut = useMutation({
    mutationFn: () => api('/push/stop', { method: 'POST', body: {} }),
    onSuccess: () => {
      toast('服务已停止', 'ok');
      qc.invalidateQueries({ queryKey: ['pushState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });
  const ingestMut = useMutation({
    mutationFn: () =>
      api<IngestReport>('/push/ingest', {
        body: {
          accounts: selectedNames,
          port: Number(currentPort) || 143,
          password: currentPwd,
        },
      }),
    onSuccess: res => {
      qc.setQueryData<PushState>(['pushState'], prev =>
        prev ? { ...prev, last_ingest: res } : prev
      );
      if (res.open_error) {
        toast(`已创建 ${res.created} 个账号，但${res.open_error}`, 'warn');
      } else if (res.failed > 0) {
        toast(`批量灌入完成：成功 ${res.created}，跳过 ${res.skipped}，失败 ${res.failed}`, 'warn');
      } else if (res.created === 0) {
        toast(
          res.skipped > 0
            ? `所选 ${res.skipped} 个账号已存在于 Foxmail，未重复创建`
            : '没有可灌入的账号',
          'info'
        );
      } else {
        toast(
          isWin
            ? `已自动灌入 ${res.created} 个账号，Foxmail 将自动收取`
            : `已自动导入 ${res.created} 个账号并打开 Foxmail`,
          'ok'
        );
      }
      setSelected(new Set());
      qc.invalidateQueries({ queryKey: ['pushState'] });
      qc.invalidateQueries({ queryKey: ['vaultState'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  if (!state) return <Empty text="加载中…" />;
  const running = state.running;
  const showPort = currentPort;
  const showPwd = currentPwd;
  const toggleAccount = (name: string) => {
    setSelected(prev => {
      const next = new Set(prev);
      if (next.has(name)) next.delete(name);
      else next.add(name);
      return next;
    });
  };
  const toggleAll = () => {
    setSelected(allSelected ? new Set() : new Set(selectableAccounts.map(a => a.name)));
  };
  const copyText = async (text: string, okMsg: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast(okMsg, 'ok');
    } catch {
      toast('复制失败，请手动选择复制', 'err');
    }
  };

  return (
    <div className="space-y-4">
      <Card
        title="灌入 Foxmail（本机只读邮箱服务）"
        extra={
          <div className="flex items-center gap-2">
            <Badge tone={running ? 'green' : 'slate'}>
              {running ? `运行中 · 127.0.0.1:${state.port}` : '未启动'}
            </Badge>
            {running && state.clients > 0 && (
              <Badge tone="blue">{state.clients} 个客户端连接</Badge>
            )}
          </div>
        }
      >
        <div className="grid gap-4 lg:grid-cols-3">
          <div className="space-y-3 lg:col-span-1">
            <div className="grid grid-cols-2 gap-3">
              <Field label="监听端口" hint="默认 143；被占用时可换 1143 等">
                <Input
                  type="number"
                  value={port}
                  disabled={running}
                  onChange={e => setPort(Number(e.target.value))}
                />
              </Field>
              <Field label="本机口令" hint="Foxmail 里填这个口令，与真实邮箱密码无关">
                <Input
                  value={password}
                  disabled={running}
                  onChange={e => setPassword(e.target.value)}
                />
              </Field>
            </div>
            <div className="flex items-center gap-2">
              {!running ? (
                <Button
                  variant="primary"
                  disabled={startMut.isPending}
                  onClick={() => startMut.mutate()}
                >
                  {startMut.isPending ? '启动中…' : '启动服务'}
                </Button>
              ) : (
                <Button
                  variant="softDanger"
                  disabled={stopMut.isPending}
                  onClick={() => stopMut.mutate()}
                >
                  停止服务
                </Button>
              )}
              <span className="text-xs text-fg-muted">
                只读：不改备份库，也不碰 Foxmail 的数据目录
              </span>
            </div>
            <div className="grid grid-cols-2 gap-2 text-xs">
              <div className="rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50 dark:bg-slate-800/60 px-3 py-2">
                <div className="text-fg-muted">登录次数</div>
                <div className="mt-0.5 text-base font-semibold text-fg">
                  {state.stats?.logins ?? 0}
                </div>
              </div>
              <div className="rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50 dark:bg-slate-800/60 px-3 py-2">
                <div className="text-fg-muted">取信封数</div>
                <div className="mt-0.5 text-base font-semibold text-fg">
                  {state.stats?.fetched ?? 0}
                </div>
              </div>
              <div className="rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50 dark:bg-slate-800/60 px-3 py-2">
                <div className="text-fg-muted">传输字节</div>
                <div className="mt-0.5 text-base font-semibold text-fg">
                  {fmtSize(state.stats?.bytes ?? 0)}
                </div>
              </div>
              <div className="rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50 dark:bg-slate-800/60 px-3 py-2">
                <div className="text-fg-muted">错误次数</div>
                <div className="mt-0.5 text-base font-semibold text-fg">
                  {state.stats?.errors ?? 0}
                </div>
              </div>
            </div>
          </div>

          <div className="lg:col-span-2">
            <div className="rounded-lg border border-blue-100 dark:border-blue-900 bg-blue-50/60 dark:bg-blue-950/40 p-3">
              <div className="mb-2 text-sm font-medium text-fg">在 Foxmail 里这样填</div>
              <div className="grid gap-2 text-xs text-fg sm:grid-cols-2">
                <div className="rounded-md border border-white dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2">
                  <div className="text-fg-muted">接收服务器 / 端口</div>
                  <div className="mt-0.5 font-mono text-sm text-fg">127.0.0.1 / {showPort}</div>
                </div>
                <div className="rounded-md border border-white dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2">
                  <div className="text-fg-muted">SSL</div>
                  <div className="mt-0.5 font-medium text-red-600 dark:text-red-400">
                    不勾（本机明文连接，勾了连不上）
                  </div>
                </div>
                <div className="rounded-md border border-white dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2">
                  <div className="text-fg-muted">账号</div>
                  <div className="mt-0.5">
                    「可以灌进去的账号」表里的目录名，例如 zhangsan@sunline.cn
                  </div>
                </div>
                <div className="rounded-md border border-white dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2">
                  <div className="text-fg-muted">密码</div>
                  <div className="mt-0.5 font-mono text-sm text-fg">{showPwd}</div>
                </div>
                <div className="rounded-md border border-white dark:border-slate-700 bg-white dark:bg-slate-900 px-3 py-2 sm:col-span-2">
                  <div className="text-fg-muted">操作步骤</div>
                  <ol className="mt-1 list-decimal space-y-0.5 pl-4 leading-relaxed">
                    <li>Foxmail 左下角「+」→ 新建账号 → 手动设置 → IMAP，按上表填写并保存。</li>
                    <li>
                      右键这个账号 → 收取。文件夹结构、邮件、收信时间全部由 Foxmail 自己生成。
                    </li>
                    <li>一个服务能同时提供所有账号，接着新建下一个账号继续收，不用重启服务。</li>
                  </ol>
                </div>
              </div>
              <p className="mt-2 text-[11px] leading-relaxed text-fg-muted">
                灌进去之后是新下载的一批邮件，不会合并进 Foxmail
                里原来的同名账号；大账号第一次收会比较久，中途断了重收会自动续。
              </p>
              <p className="mt-1 text-[11px] leading-relaxed text-fg-muted">
                腾讯企业邮账号若无法取消勾选 SSL，可把 Foxmail 「邮件帐号」改为占位地址（例如
                wanhoujun@local.test ）；本机服务会按 @ 前名称回退匹配备份目录。
              </p>
            </div>
          </div>
        </div>
      </Card>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card
          title={`可以灌进去的账号（${accounts.length}）`}
          className="flex h-[36rem] flex-col"
          extra={
            <div className="flex flex-wrap items-center justify-end gap-2">
              <label className="flex cursor-pointer items-center gap-1.5 text-xs text-fg-secondary">
                <input
                  type="checkbox"
                  className="h-4 w-4 accent-blue-600"
                  checked={allSelected}
                  disabled={selectableAccounts.length === 0}
                  onChange={toggleAll}
                />
                全选
              </label>
              <Button
                size="sm"
                variant="softSuccess"
                disabled={!vault || selectedNames.length === 0 || ingestMut.isPending || !winPwdOk}
                onClick={() => ingestMut.mutate()}
              >
                {ingestMut.isPending ? '灌入中…' : `自动批量灌入（${selectedNames.length}）`}
              </Button>
            </div>
          }
          bodyClassName="flex min-h-0 flex-1 flex-col pb-8"
        >
          <div className="mb-3 shrink-0 rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-800/40 px-3 py-2 text-xs leading-relaxed text-fg-muted">
            {!vault
              ? '正在检测平台…'
              : isWin
                ? 'Windows：自动批量灌入会使用程序内置模板在 Foxmail 创建本地 IMAP 账号，并启动本机只读服务让 Foxmail 自动收取；账号在 Foxmail 中显示为原始邮箱名。'
                : 'macOS：自动批量灌入会直接把所选账号目录复制到 Foxmail Profiles 并重新打开 Foxmail，不需要启动只读 IMAP 服务。'}
            {isWin && !winPwdOk && (
              <div className="mt-1 text-red-600 dark:text-red-400">
                Windows 自动批量灌入仅支持默认本机口令 foxmail；当前口令已修改，请改回 foxmail
                或使用手动灌入。
              </div>
            )}
          </div>
          {accounts.length === 0 ? (
            <div className="min-h-0 flex-1 overflow-y-auto">
              <Empty text="备份库里还没有含 messages.db + Mail/ 的账号目录。先在「备份库采集」或「Foxmail 账号 → 存档」准备账号。" />
            </div>
          ) : (
            <div className="min-h-0 flex-1 space-y-2 overflow-y-auto pr-1">
              {accounts.map(a => (
                <label
                  key={a.name}
                  className={
                    'block rounded-lg border px-3 py-2 transition-colors ' +
                    (a.exists
                      ? 'cursor-not-allowed border-slate-100 bg-slate-50/60 dark:border-slate-800 dark:bg-slate-800/30'
                      : 'cursor-pointer border-slate-200 bg-slate-50/70 hover:border-emerald-300 dark:border-slate-700 dark:bg-slate-800/50 dark:hover:border-emerald-700/70')
                  }
                >
                  <div className="flex items-start gap-2.5">
                    <input
                      type="checkbox"
                      className="mt-0.5 h-4 w-4 shrink-0 accent-blue-600 disabled:cursor-not-allowed disabled:opacity-40"
                      checked={selected.has(a.name)}
                      disabled={!!a.exists}
                      onChange={() => toggleAccount(a.name)}
                      aria-label={a.exists ? `${a.name} 已存在` : `选择 ${a.name}`}
                    />
                    <div className="min-w-0 flex-1">
                      <div className="flex flex-wrap items-center justify-between gap-2">
                        <span className="flex flex-wrap items-center gap-1.5">
                          <span className="font-mono text-xs font-medium text-fg">{a.name}</span>
                          {a.exists && <Badge tone="slate">该账号已存在</Badge>}
                        </span>
                        <div className="flex items-center gap-2">
                          <span className="text-xs text-fg-muted">
                            {a.folders} 个文件夹 · {a.mails} 封
                          </span>
                          <button
                            type="button"
                            onClick={e => {
                              e.preventDefault();
                              e.stopPropagation();
                              copyText(a.name, '账号名已复制');
                            }}
                            className="text-[11px] font-medium text-blue-600 transition-colors hover:text-blue-700 hover:underline dark:text-blue-400 dark:hover:text-blue-300"
                          >
                            复制账号名
                          </button>
                        </div>
                      </div>
                      {a.folder_list && a.folder_list.length > 0 && (
                        <FolderChips items={a.folder_list} className="mt-1.5" />
                      )}
                    </div>
                  </div>
                </label>
              ))}
            </div>
          )}
          {ingestReport && (
            <div className="mt-3 max-h-48 shrink-0 overflow-y-auto rounded-lg border border-slate-200 p-3 dark:border-slate-700">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-xs font-medium text-fg">批量灌入结果</span>
                <span className="text-xs text-fg-muted">
                  成功 {ingestReport.created} · 跳过 {ingestReport.skipped} · 失败{' '}
                  {ingestReport.failed}
                </span>
              </div>
              {ingestReport.open_error && (
                <div className="mt-1 text-xs text-amber-600 dark:text-amber-400">
                  {ingestReport.open_error}
                </div>
              )}
              <div className="mt-2 space-y-1.5">
                {ingestReport.items.map(it => (
                  <div
                    key={it.name}
                    className="flex flex-wrap items-center justify-between gap-x-3 gap-y-1 text-xs"
                  >
                    <div className="min-w-0">
                      <span className="font-mono text-fg">{it.name}</span>
                    </div>
                    <div className="flex flex-wrap items-center gap-2">
                      <Badge
                        tone={
                          it.status === 'created'
                            ? 'green'
                            : it.status === 'skipped'
                              ? 'amber'
                              : 'red'
                        }
                      >
                        {it.status === 'created'
                          ? '已创建'
                          : it.status === 'skipped'
                            ? '已跳过'
                            : '失败'}
                      </Badge>
                      {it.message && <span className="text-fg-muted">{it.message}</span>}
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </Card>

        <Card
          title="服务日志"
          className="flex h-[36rem] flex-col"
          extra={
            <div className="flex items-center gap-3">
              <span className="text-xs text-fg-muted">最近 {state.log?.length ?? 0} 条</span>
              <button
                type="button"
                onClick={() => copyText((state.log || []).join('\n') || '暂无日志', '日志已复制')}
                className="text-xs font-medium text-blue-600 transition-colors hover:text-blue-700 hover:underline dark:text-blue-400 dark:hover:text-blue-300"
              >
                复制日志
              </button>
            </div>
          }
          bodyClassName="flex min-h-0 flex-1 flex-col pb-8"
        >
          <pre
            ref={logRef}
            className="min-h-0 flex-1 overflow-auto rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-[11px] leading-relaxed text-fg-secondary dark:border-slate-700 dark:bg-slate-950 dark:text-gray-200"
          >
            {(state.log || []).join('\n') || '暂无日志'}
          </pre>
        </Card>
      </div>
    </div>
  );
}
