import { useMemo, useState } from 'react';
import { useMutation, useQueryClient } from '@tanstack/react-query';
import { api } from '../api';
import { Badge, Button, Card, Field, Input, Textarea, useToast } from '../ui';

interface BatchResult {
  line: string;
  email: string;
  ok: boolean;
  error?: string;
  task_id?: string;
}

const EMAIL_RE = /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/;

function parseBatchCount(text: string) {
  const seen = new Set<string>();
  let dup = 0;
  let invalid = 0;
  const normalized = text.replace(/，/g, ',').replace(/；/g, ';').replace(/\t/g, ' ');
  for (const raw of normalized.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    const token = line.split(/[\s,;]/)[0] || '';
    const email = token.replace(/^[<()[\]"']+|[<()[\]"']+$/g, '').trim();
    if (!EMAIL_RE.test(email)) {
      invalid++;
      continue;
    }
    const key = email.toLowerCase();
    if (seen.has(key)) dup++;
    else seen.add(key);
  }
  return { unique: seen.size, dup, invalid };
}

export default function BatchPage() {
  const { toast } = useToast();
  const qc = useQueryClient();
  const [text, setText] = useState('');
  const [password, setPassword] = useState('');
  const [host, setHost] = useState('imap.exmail.qq.com');
  const [port, setPort] = useState(993);
  const [results, setResults] = useState<BatchResult[] | null>(null);

  const count = useMemo(() => parseBatchCount(text), [text]);

  const mutation = useMutation({
    mutationFn: () =>
      api<{ items: BatchResult[] }>('/archive/tasks/batch', {
        body: { text, password, host: host.trim(), port: Number(port) || 993 },
      }),
    onSuccess: r => {
      setResults(r.items || []);
      const okCount = (r.items || []).filter(x => x.ok).length;
      toast(`已提交 ${okCount} 个邮箱任务，按顺序排队执行`, 'ok');
      setPassword('');
      qc.invalidateQueries({ queryKey: ['tasks'] });
      qc.invalidateQueries({ queryKey: ['overview'] });
    },
    onError: (e: Error) => toast(e.message, 'err'),
  });

  return (
    <div className="space-y-4">
      <Card
        title="批量归档"
        extra={
          <span className="text-xs text-fg-muted">
            识别到 {count.unique} 个邮箱{count.dup > 0 ? `（已去掉 ${count.dup} 个重复）` : ''}
            {count.invalid > 0 ? ` · ${count.invalid} 行格式不正确` : ''}
          </span>
        }
      >
        <div className="grid gap-4 lg:grid-cols-5">
          <Field
            className="lg:col-span-3"
            label="邮箱名单（一行一个，可直接粘贴 Excel 一列）"
            hint="以 # 开头的行会忽略。个别密码不同可在行内写：zhangsan@xx.cn OldPass123（空格、英文逗号、中文逗号都认）"
          >
            <Textarea
              rows={12}
              value={text}
              onChange={e => setText(e.target.value)}
              placeholder={'zhangsan@example.com\nlisi@example.com\nwangwu@example.com OldPass123'}
              className="font-mono text-xs"
              style={{ lineHeight: '19px' }}
            />
          </Field>
          <div className="space-y-3 lg:col-span-2">
            <Field label="统一密码 / 客户端授权码" hint="仅在本次请求与任务内存中使用，不落盘">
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
            <div className="rounded-lg border border-slate-100 dark:border-slate-800 bg-slate-50/70 dark:bg-slate-800/50 p-3 text-xs leading-relaxed text-fg-muted">
              任务按顺序一个个跑：同一时间只处理一个邮箱（同一个邮箱并发跑会互相抢带宽），但每个任务内部仍然是默认
              4
              条连接并行。所以多个邮箱是排队执行，关掉页面也会继续。批量归档不挑文件夹，归档全部文件夹；要挑文件夹请先「邮箱预检」再回「归档任务」单个提交；单个失败不影响整批。
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <Button
                variant="primary"
                disabled={mutation.isPending || count.unique === 0 || !password}
                onClick={() => mutation.mutate()}
              >
                {mutation.isPending ? '提交中…' : `全部提交（${count.unique}）`}
              </Button>
              <Button
                disabled={mutation.isPending}
                onClick={() => {
                  setText('');
                  setResults(null);
                }}
              >
                清空
              </Button>
            </div>
          </div>
        </div>
      </Card>

      {results && (
        <Card
          title="本次提交结果"
          extra={<Badge tone="green">{results.filter(r => r.ok).length} 成功</Badge>}
        >
          <div className="divide-y divide-slate-100 dark:divide-slate-800 rounded-lg border border-slate-200 dark:border-slate-700">
            {results.map((r, i) => (
              <div key={i} className="flex items-start gap-3 px-3 py-2 text-sm">
                <Badge tone={r.ok ? 'green' : 'red'}>{r.ok ? '已排队' : '跳过'}</Badge>
                <div className="min-w-0 flex-1">
                  <div className="font-mono text-xs text-fg">{r.email || r.line}</div>
                  {r.error && (
                    <div className="mt-0.5 text-xs text-red-600 dark:text-red-400">{r.error}</div>
                  )}
                  {r.ok && r.task_id && (
                    <div className="mt-0.5 font-mono text-[11px] text-fg-muted">
                      任务 {r.task_id}
                    </div>
                  )}
                </div>
              </div>
            ))}
          </div>
        </Card>
      )}
    </div>
  );
}
