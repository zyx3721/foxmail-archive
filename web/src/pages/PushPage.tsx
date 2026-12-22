import { useEffect, useRef, useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, fmtSize, PushState } from '../api';
import { Badge, Button, Card, Empty, Field, Input, useToast } from '../ui';

export default function PushPage() {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [port, setPort] = useState(143);
  const [password, setPassword] = useState('foxmail');
  const logRef = useRef<HTMLPreElement>(null);

  const { data: state } = useQuery({
    queryKey: ['pushState'],
    queryFn: () => api<PushState>('/push/state'),
    refetchInterval: 2000,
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

  if (!state) return <Empty text="加载中…" />;
  const running = state.running;
  const showPort = running ? state.port : Number(port) || 143;
  const showPwd = running ? state.password : password || 'foxmail';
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
            </div>
          </div>
        </div>
      </Card>

      <div className="grid gap-4 lg:grid-cols-2">
        <Card
          title={`可以灌进去的账号（${state.accounts?.length ?? 0}）`}
          extra={<span className="text-xs text-fg-muted">账号名就是备份库目录名</span>}
        >
          {(state.accounts?.length ?? 0) === 0 ? (
            <Empty text="备份库里还没有含 messages.db + Mail/ 的账号目录。先在「备份库采集」或「Foxmail 账号 → 存档」准备账号。" />
          ) : (
            <div className="space-y-2">
              {state.accounts.map(a => (
                <div
                  key={a.name}
                  className="rounded-lg border border-slate-100 dark:border-slate-800 px-3 py-2"
                >
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="font-mono text-xs font-medium text-fg">{a.name}</span>
                    <div className="flex items-center gap-2">
                      <span className="text-xs text-fg-muted">
                        {a.folders} 个文件夹 · {a.mails} 封
                      </span>
                      <button
                        type="button"
                        onClick={() => copyText(a.name, '账号名已复制')}
                        className="text-[11px] font-medium text-blue-600 transition-colors hover:text-blue-700 hover:underline dark:text-blue-400 dark:hover:text-blue-300"
                      >
                        复制账号名
                      </button>
                    </div>
                  </div>
                  {a.folder_list && a.folder_list.length > 0 && (
                    <div className="mt-1.5 flex flex-wrap gap-1.5">
                      {a.folder_list.map((f, i) => (
                        <span
                          key={i}
                          className="rounded-full border border-slate-200 dark:border-slate-700 bg-slate-50 dark:bg-slate-800/60 px-2 py-0.5 text-[11px] text-fg-muted"
                        >
                          {f.name} {f.mails}
                        </span>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card
          title="服务日志"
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
        >
          <pre
            ref={logRef}
            className="h-72 overflow-auto rounded-lg border border-slate-200 bg-slate-50 p-3 font-mono text-[11px] leading-relaxed text-fg-secondary dark:border-slate-700 dark:bg-slate-950 dark:text-gray-200"
          >
            {(state.log || []).join('\n') || '暂无日志'}
          </pre>
        </Card>
      </div>
    </div>
  );
}
