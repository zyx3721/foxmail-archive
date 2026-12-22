import { useEffect, useMemo, useState } from 'react';
import { Badge, cn, Icon, Tooltip } from '../ui';

export interface BrowseFolder {
  path: string;
  name: string;
  count: number;
}

interface FolderNode {
  path: string;
  label: string;
  own: number;
  count: number;
  children: FolderNode[];
}

function buildFolderTree(folders: BrowseFolder[]): FolderNode[] {
  const nodes = new Map<string, FolderNode>();
  const roots: FolderNode[] = [];

  const ensure = (path: string, label?: string): FolderNode => {
    const existing = nodes.get(path);
    if (existing) {
      if (label) existing.label = label;
      return existing;
    }
    const parts = path.split('/').filter(Boolean);
    const node: FolderNode = {
      path,
      label: label || parts[parts.length - 1] || path,
      own: 0,
      count: 0,
      children: [],
    };
    nodes.set(path, node);
    if (parts.length <= 1) {
      roots.push(node);
    } else {
      const parent = ensure(parts.slice(0, -1).join('/'));
      parent.children.push(node);
    }
    return node;
  };

  for (const folder of folders) {
    const node = ensure(folder.path, folder.name);
    node.own += folder.count;
  }
  const sum = (node: FolderNode): number => {
    node.count = node.own;
    for (const child of node.children) node.count += sum(child);
    return node.count;
  };
  for (const root of roots) sum(root);
  return roots;
}

function ancestors(path: string): string[] {
  const parts = path.split('/').filter(Boolean);
  const out: string[] = [];
  for (let i = 1; i < parts.length; i++) out.push(parts.slice(0, i).join('/'));
  return out;
}

export default function FolderTree({
  folders,
  activePath,
  onSelect,
}: {
  folders: BrowseFolder[];
  activePath: string;
  onSelect: (path: string) => void;
}) {
  const tree = useMemo(() => buildFolderTree(folders), [folders]);
  const [open, setOpen] = useState<Set<string>>(new Set());

  useEffect(() => {
    if (!activePath) return;
    const paths = ancestors(activePath);
    if (paths.length === 0) return;
    setOpen(prev => {
      if (paths.every(p => prev.has(p))) return prev;
      const next = new Set(prev);
      paths.forEach(p => next.add(p));
      return next;
    });
  }, [activePath]);

  const toggle = (path: string) => {
    setOpen(prev => {
      const next = new Set(prev);
      if (next.has(path)) next.delete(path);
      else next.add(path);
      return next;
    });
  };

  const renderNode = (node: FolderNode, depth: number) => {
    const hasKids = node.children.length > 0;
    const expanded = open.has(node.path);
    const active = node.path === activePath;
    return (
      <div key={node.path}>
        <button
          type="button"
          onClick={() => {
            if (hasKids && node.own === 0) {
              toggle(node.path);
              return;
            }
            onSelect(node.path);
          }}
          className={cn(
            'flex w-full items-center gap-1.5 rounded-lg py-2 pr-3 text-left text-sm transition-colors',
            active
              ? 'bg-blue-50 font-medium text-blue-700 dark:bg-blue-950/50 dark:text-blue-300'
              : 'text-fg-secondary hover:bg-slate-50 dark:hover:bg-slate-800/50'
          )}
          style={{ paddingLeft: `${10 + depth * 16}px` }}
        >
          <span
            onClick={e => {
              if (!hasKids) return;
              e.stopPropagation();
              toggle(node.path);
            }}
            className={cn(
              'flex h-4 w-4 shrink-0 items-center justify-center',
              hasKids ? 'cursor-pointer text-fg-muted hover:text-fg' : 'pointer-events-none'
            )}
          >
            {hasKids && (
              <Icon name={expanded ? 'chevron-down' : 'chevron-right'} className="h-3.5 w-3.5" />
            )}
          </span>
          <Tooltip content={node.path} align="start" className="min-w-0 flex-1">
            <span className="block w-full min-w-0 truncate">{node.label}</span>
          </Tooltip>
          <Badge tone={active ? 'blue' : 'slate'}>{node.count}</Badge>
        </button>
        {hasKids && expanded && node.children.map(child => renderNode(child, depth + 1))}
      </div>
    );
  };

  if (tree.length === 0) {
    return <div className="p-2 text-xs text-fg-muted">没有文件夹</div>;
  }
  return <>{tree.map(node => renderNode(node, 0))}</>;
}
