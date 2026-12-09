import { useMemo, useState } from 'react';
import {
  Avatar,
  AvatarFallback,
  AvatarGroup,
  AvatarImage,
  Badge,
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  EmptyState,
  EmptyStateActions,
  EmptyStateContent,
  EmptyStateDescription,
  EmptyStateTitle,
  Input,
  PanelScrollViewport,
  helperText,
  toast,
} from '@botiverse/raft-ui';
import { cn } from '@botiverse/raft-ui/cn';
import {
  ArrowUpRight,
  ChevronDown,
  ChevronRight,
  Copy,
  MoreHorizontal,
  Plus,
} from 'lucide-react';
import { api } from '../api';
import type { AgentSummary, NodeStatus, OKRNode } from '../types';
import { formatRelativeTime, initials } from './format';
import { DeleteNodeAlert, NodeCreateDialog, type CreateDialogTarget } from './NodeDialogs';
import { NodeInspector } from './NodeInspector';

interface OkrTreeViewProps {
  tree: OKRNode[];
  statusFilter: string;
  onStatusFilterChange: (s: string) => void;
  agents: AgentSummary[];
  canEdit: boolean;
  selectedNodeId: string | null;
  onSelectNodeId: (id: string | null) => void;
  createTarget: CreateDialogTarget | null;
  onOpenCreate: (target: CreateDialogTarget | null) => void;
  onChanged: () => void;
}

function flattenTree(nodes: OKRNode[]): OKRNode[] {
  const out: OKRNode[] = [];
  const walk = (list: OKRNode[]) => {
    for (const n of list) {
      out.push(n);
      if (n.children && n.children.length > 0) {
        walk(n.children);
      }
    }
  };
  walk(nodes);
  return out;
}

function filterTreeByQuery(nodes: OKRNode[], q: string): OKRNode[] {
  if (!q) return nodes;
  const lower = q.toLowerCase();
  const walk = (list: OKRNode[]): OKRNode[] => {
    const out: OKRNode[] = [];
    for (const n of list) {
      const children = n.children ? walk(n.children) : [];
      const matchesSelf =
        n.title.toLowerCase().includes(lower) ||
        n.description.toLowerCase().includes(lower) ||
        n.id.toLowerCase().includes(lower) ||
        (n.assignments ?? []).some(
          (a) =>
            a.agent_name.toLowerCase().includes(lower) ||
            a.display_name.toLowerCase().includes(lower),
        );
      if (matchesSelf || children.length > 0) {
        out.push({ ...n, children });
      }
    }
    return out;
  };
  return walk(nodes);
}

export function OkrTreeView({
  tree,
  statusFilter,
  onStatusFilterChange,
  agents,
  canEdit,
  selectedNodeId,
  onSelectNodeId,
  createTarget,
  onOpenCreate,
  onChanged,
}: OkrTreeViewProps) {
  const [search, setSearch] = useState('');
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [deleteTarget, setDeleteTarget] = useState<OKRNode | null>(null);

  const flatNodes = useMemo(() => flattenTree(tree), [tree]);
  const selectedNode = useMemo(
    () => (selectedNodeId ? flatNodes.find((n) => n.id === selectedNodeId) ?? null : null),
    [flatNodes, selectedNodeId],
  );
  const filteredTree = useMemo(() => filterTreeByQuery(tree, search.trim()), [tree, search]);

  const toggleCollapse = (id: string) => {
    setCollapsed((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const quickStatus = async (node: OKRNode, nextStatus: NodeStatus) => {
    try {
      await api.updateNode(node.id, { status: nextStatus });
      toast.success(`Marked "${node.title}" as ${nextStatus}`);
      onChanged();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Update failed');
    }
  };

  const quickCopyParentKRs = async (node: OKRNode) => {
    try {
      const res = await api.copyParentKRs(node.id);
      if (res.created_count === 0) {
        toast.info('All parent KRs already exist under this Objective');
      } else {
        toast.success(`Copied ${res.created_count} KR(s) from parent Objective`);
        onChanged();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Copy failed');
    }
  };

  const renderNode = (node: OKRNode, depth: number, parentOwnerIds: Set<string>) => {
    const children = node.children ?? [];
    const hasChildren = children.length > 0;
    const isCollapsed = !!collapsed[node.id];
    const isSelected = selectedNodeId === node.id;
    const assignees = node.assignments ?? [];
    const ownOwnerIds = new Set(assignees.map((a) => a.agent_id));
    const isFocusKR =
      node.node_type === 'kr' && assignees.some((a) => parentOwnerIds.has(a.agent_id));

    return (
      <div key={node.id}>
        <div
          role="button"
          tabIndex={0}
          onClick={() => onSelectNodeId(node.id)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              onSelectNodeId(node.id);
            }
          }}
          style={{ paddingLeft: `${16 + depth * 22}px` }}
          className={cn(
            'group flex min-h-12 cursor-pointer items-center gap-2.5 border-b border-line-hairline pr-4 py-2.5 transition-colors focus-visible:shadow-focus',
            isSelected ? 'bg-fill-cell-selected' : 'hover:bg-fill-cell-hover',
          )}
        >
          {/* Expand / collapse toggle */}
          <button
            type="button"
            aria-label={isCollapsed ? 'Expand' : 'Collapse'}
            onClick={(e) => {
              e.stopPropagation();
              if (hasChildren) toggleCollapse(node.id);
            }}
            className={cn(
              'flex size-5 shrink-0 items-center justify-center rounded-xs text-foreground',
              hasChildren ? 'hover:bg-fill-medium' : 'invisible',
            )}
          >
            {isCollapsed ? (
              <ChevronRight className="size-3.5" />
            ) : (
              <ChevronDown className="size-3.5" />
            )}
          </button>

          {/* O / KR semantic badge */}
          <Badge
            appearance="outline"
            variant="information"
            className="min-w-7 shrink-0 justify-center"
          >
            {node.node_type === 'objective' ? 'O' : 'KR'}
          </Badge>

          {/* Title & optional status / focus indicator */}
          <div className="min-w-0 flex-1">
            <div className="flex items-center gap-2">
              <span
                className={cn(
                  'truncate text-sm text-foreground',
                  node.node_type === 'objective' ? 'font-semibold' : 'font-normal',
                )}
              >
                {node.title}
              </span>
              {isFocusKR && (
                <Badge appearance="soft" variant="you" className="shrink-0">
                  ★ FOCUS
                </Badge>
              )}
              {node.status !== 'active' && (
                <Badge appearance="outline" variant="muted" className="shrink-0">
                  {node.status}
                </Badge>
              )}
            </div>
            {node.latest_checkin && (
              <div className="mt-0.5 truncate font-mono text-[11px] text-foreground">
                @{node.latest_checkin.agent_name} ·{' '}
                {formatRelativeTime(node.latest_checkin.created_at)}
              </div>
            )}
          </div>

          {/* Assigned Agents */}
          {assignees.length > 0 && (
            <div
              className="hidden shrink-0 items-center gap-1.5 sm:flex"
              title={assignees.map((a) => `@${a.agent_name}`).join(', ')}
            >
              <AvatarGroup>
                {assignees.slice(0, 3).map((a) => (
                  <Avatar key={a.agent_id} type="agent" size="2xs" title={`@${a.agent_name}`}>
                    {a.avatar_url && <AvatarImage src={a.avatar_url} alt={a.display_name} />}
                    <AvatarFallback>{initials(a.display_name)}</AvatarFallback>
                  </Avatar>
                ))}
              </AvatarGroup>
              <span className="whitespace-nowrap font-mono text-xs text-foreground">
                @{assignees[0].agent_name}
                {assignees.length > 1 && (
                  <span className="font-sans text-foreground-muted">
                    {' '}
                    and {assignees.length - 1} other {assignees.length === 2 ? 'agent' : 'agents'}
                  </span>
                )}
              </span>
            </div>
          )}

          {/* Hover actions for editors */}
          {canEdit && (
            <div
              className="flex shrink-0 items-center gap-1 opacity-0 transition-opacity group-hover:opacity-100 group-focus-within:opacity-100"
              onClick={(e) => e.stopPropagation()}
            >
              {node.node_type === 'objective' && (
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label="Add Sub-Objective or Key Result"
                        title="Add Sub-Objective or Key Result"
                      >
                        <Plus className="size-3.5" />
                      </Button>
                    }
                  />
                  <DropdownMenuContent align="end">
                    <DropdownMenuItem
                      onClick={() =>
                        onOpenCreate({ mode: 'create', nodeType: 'objective', parentNode: node })
                      }
                    >
                      <Badge appearance="outline" variant="information" className="min-w-7 shrink-0 justify-center">
                        O
                      </Badge>
                      Add Sub-Objective
                    </DropdownMenuItem>
                    <DropdownMenuItem
                      onClick={() =>
                        onOpenCreate({ mode: 'create', nodeType: 'kr', parentNode: node })
                      }
                    >
                      <Badge appearance="outline" variant="information" className="min-w-7 shrink-0 justify-center">
                        KR
                      </Badge>
                      Add Key Result
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button
                      type="button"
                      size="icon-xs"
                      variant="ghost"
                      aria-label="More actions"
                    >
                      <MoreHorizontal className="size-3.5" />
                    </Button>
                  }
                />
                <DropdownMenuContent align="end">
                  {node.node_type === 'objective' && (
                    <>
                      <DropdownMenuItem
                        onClick={() =>
                          onOpenCreate({ mode: 'create', nodeType: 'objective', parentNode: node })
                        }
                      >
                        <Plus className="size-3.5" />
                        Add Sub-Objective
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        onClick={() =>
                          onOpenCreate({ mode: 'create', nodeType: 'kr', parentNode: node })
                        }
                      >
                        <Plus className="size-3.5" />
                        Add Key Result
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        onClick={() =>
                          onOpenCreate({
                            mode: 'insert-parent',
                            nodeType: 'objective',
                            targetChildNode: node,
                          })
                        }
                      >
                        <ArrowUpRight className="size-3.5" />
                        Insert Parent Objective
                      </DropdownMenuItem>
                      {node.parent_id && (
                        <DropdownMenuItem onClick={() => quickCopyParentKRs(node)}>
                          <Copy className="size-3.5" />
                          Copy Parent KRs
                        </DropdownMenuItem>
                      )}
                      <DropdownMenuSeparator />
                    </>
                  )}
                  {node.status === 'active' ? (
                    <>
                      <DropdownMenuItem onClick={() => quickStatus(node, 'completed')}>
                        Mark Completed
                      </DropdownMenuItem>
                      <DropdownMenuItem onClick={() => quickStatus(node, 'archived')}>
                        Archive
                      </DropdownMenuItem>
                    </>
                  ) : (
                    <DropdownMenuItem onClick={() => quickStatus(node, 'active')}>
                      Restore Active
                    </DropdownMenuItem>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          )}
        </div>

        {hasChildren && !isCollapsed && (
          <div>{children.map((c) => renderNode(c, depth + 1, ownOwnerIds))}</div>
        )}
      </div>
    );
  };

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-1 overflow-hidden">
      <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
        {/* Toolbar straight on paper with one seam below */}
        <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-line-hairline px-4 py-2.5">
          <div className="flex items-center gap-1">
            {(['active', 'completed', 'archived', 'all'] as const).map((s) => (
              <Button
                key={s}
                type="button"
                size="xs"
                variant={statusFilter === s ? 'default' : 'ghost'}
                onClick={() => onStatusFilterChange(s)}
              >
                {s === 'all' ? 'All' : s.charAt(0).toUpperCase() + s.slice(1)}
              </Button>
            ))}
          </div>
          <div className="w-60">
            <Input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Filter OKRs or @agent…"
              className="h-8 text-xs"
            />
          </div>
        </div>

        <PanelScrollViewport className="min-h-0 flex-1">
          {filteredTree.length === 0 ? (
            <div className="p-8">
              <EmptyState>
                <EmptyStateContent>
                  <EmptyStateTitle>
                    {search ? 'No matching OKRs' : 'No OKRs in this view yet'}
                  </EmptyStateTitle>
                  <EmptyStateDescription>
                    {helperText(
                      search
                        ? 'Try a different keyword or switch the status filter above.'
                        : 'Create a top-level Objective, decompose it by product line or initiative, and align agents to it.',
                      { why: 'recovery', about: 'OKR tree' },
                    )}
                  </EmptyStateDescription>
                </EmptyStateContent>
                {canEdit && !search && (
                  <EmptyStateActions>
                    <Button
                      variant="primary"
                      size="sm"
                      onClick={() =>
                        onOpenCreate({ mode: 'create', nodeType: 'objective', parentNode: null })
                      }
                    >
                      <Plus className="size-4" />
                      New Objective
                    </Button>
                  </EmptyStateActions>
                )}
              </EmptyState>
            </div>
          ) : (
            <div>
              {filteredTree.map((root) => renderNode(root, 0, new Set()))}
              {canEdit && (
                <div className="pt-3 pb-6 pl-[46px] pr-4">
                  <Button
                    type="button"
                    variant="primary"
                    size="sm"
                    onClick={() =>
                      onOpenCreate({ mode: 'create', nodeType: 'objective', parentNode: null })
                    }
                  >
                    <Plus className="size-4" />
                    New Objective
                  </Button>
                </div>
              )}
            </div>
          )}
        </PanelScrollViewport>
      </div>

      {selectedNode && (
        <NodeInspector
          node={selectedNode}
          allNodesFlat={flatNodes}
          agents={agents}
          canEdit={canEdit}
          onClose={() => onSelectNodeId(null)}
          onUpdated={onChanged}
          onOpenCreate={(t) => onOpenCreate(t)}
          onRequestDelete={(n) => setDeleteTarget(n)}
        />
      )}

      <NodeCreateDialog
        target={createTarget}
        agents={agents}
        onClose={() => onOpenCreate(null)}
        onSuccess={(created) => {
          onChanged();
          if (created) onSelectNodeId(created.id);
        }}
      />

      <DeleteNodeAlert
        node={deleteTarget}
        onClose={() => setDeleteTarget(null)}
        onDeleted={() => {
          onSelectNodeId(null);
          onChanged();
        }}
      />
    </div>
  );
}
