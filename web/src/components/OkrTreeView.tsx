import { useMemo, useRef, useState } from 'react';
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
  Spinner,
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
  RefreshCw,
  UserPlus,
} from 'lucide-react';
import { api } from '../api';
import type { AgentSummary, CheckinView, NodeStatus, OKRNode } from '../types';
import { formatExactTime, formatRelativeTime, initials } from './format';
import { MarkdownView, formatCheckinPreview } from './MarkdownView';
import {
  AssignAgentsDialog,
  DeleteNodeAlert,
  NodeCreateDialog,
  type AssignDialogTarget,
  type CreateDialogTarget,
} from './NodeDialogs';
import { NodeInspector, type InspectorTab } from './NodeInspector';

interface OkrTreeViewProps {
  tree: OKRNode[];
  loading?: boolean;
  error?: string | null;
  onRetry?: () => void;
  statusFilter: string;
  onStatusFilterChange: (s: string) => void;
  agents: AgentSummary[];
  canEdit: boolean;
  selectedNodeId: string | null;
  onSelectNodeId: (id: string | null) => void;
  createTarget: CreateDialogTarget | null;
  onOpenCreate: (target: CreateDialogTarget | null) => void;
  pendingSaveNodeIds?: ReadonlySet<string>;
  onUpdateNode?: (id: string, payload: Record<string, unknown>) => Promise<OKRNode>;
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

function findLiveAssignContext(
  nodes: OKRNode[],
  nodeId: string,
  depth = 0,
  parentOwnerIds: Set<string> = new Set(),
): { node: OKRNode; parentOwnerIds: Set<string> } | null {
  for (const n of nodes) {
    const effectiveParentOwnerIds =
      depth > 0 ? parentOwnerIds : new Set(n.parent_owner_ids ?? []);
    if (n.id === nodeId) {
      return { node: n, parentOwnerIds: effectiveParentOwnerIds };
    }
    if (n.children && n.children.length > 0) {
      const ownOwnerIds = new Set((n.assignments ?? []).map((a) => a.agent_id));
      const found = findLiveAssignContext(n.children, nodeId, depth + 1, ownOwnerIds);
      if (found) return found;
    }
  }
  return null;
}

interface AssignDialogState {
  openId: number;
  nodeId: string;
  fallbackNode: OKRNode;
  fallbackParentOwnerIds: ReadonlySet<string>;
  triggerEl: HTMLElement | null;
}

function getNodeLatestCheckins(node: OKRNode): CheckinView[] {
  if (node.latest_checkins && node.latest_checkins.length > 0) {
    return node.latest_checkins;
  }
  return node.latest_checkin ? [node.latest_checkin] : [];
}

function filterTreeByQuery(nodes: OKRNode[], q: string): OKRNode[] {
  if (!q) return nodes;
  const lower = q.toLowerCase();
  const walk = (list: OKRNode[]): OKRNode[] => {
    const out: OKRNode[] = [];
    for (const n of list) {
      const children = n.children ? walk(n.children) : [];
      const checkins = getNodeLatestCheckins(n);
      const matchesSelf =
        n.title.toLowerCase().includes(lower) ||
        n.description.toLowerCase().includes(lower) ||
        n.id.toLowerCase().includes(lower) ||
        (n.assignments ?? []).some(
          (a) =>
            a.agent_name.toLowerCase().includes(lower) ||
            a.display_name.toLowerCase().includes(lower),
        ) ||
        checkins.some(
          (ci) =>
            ci.content.toLowerCase().includes(lower) ||
            ci.agent_name.toLowerCase().includes(lower) ||
            ci.display_name.toLowerCase().includes(lower),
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
  loading = false,
  error = null,
  onRetry,
  statusFilter,
  onStatusFilterChange,
  agents,
  canEdit,
  selectedNodeId,
  onSelectNodeId,
  createTarget,
  onOpenCreate,
  pendingSaveNodeIds,
  onUpdateNode,
  onChanged,
}: OkrTreeViewProps) {
  const [search, setSearch] = useState('');
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [expandedCheckins, setExpandedCheckins] = useState<Record<string, boolean>>({});
  const [inspectorTab, setInspectorTab] = useState<InspectorTab>('checkins');
  const [deleteTarget, setDeleteTarget] = useState<OKRNode | null>(null);
  const [assignState, setAssignState] = useState<AssignDialogState | null>(null);
  const assignOpenIdRef = useRef(0);
  const plusTriggerRefs = useRef<Map<string, HTMLButtonElement>>(new Map());
  const moreTriggerRefs = useRef<Map<string, HTMLButtonElement>>(new Map());

  const openAssignDialog = (
    node: OKRNode,
    parentOwnerIds: ReadonlySet<string>,
    triggerEl: HTMLElement | null,
  ) => {
    assignOpenIdRef.current += 1;
    setAssignState({
      openId: assignOpenIdRef.current,
      nodeId: node.id,
      fallbackNode: node,
      fallbackParentOwnerIds: parentOwnerIds,
      triggerEl,
    });
  };

  const assignTarget = useMemo<AssignDialogTarget | null>(() => {
    if (!assignState) return null;
    const live = findLiveAssignContext(tree, assignState.nodeId);
    return {
      openId: assignState.openId,
      node: live?.node ?? assignState.fallbackNode,
      parentOwnerIds: live?.parentOwnerIds ?? assignState.fallbackParentOwnerIds,
      triggerEl: assignState.triggerEl,
    };
  }, [assignState, tree]);

  const flatNodes = useMemo(() => flattenTree(tree), [tree]);
  const agentAvatarById = useMemo(() => {
    const map = new Map<string, string>();
    for (const ag of agents) {
      if (ag.avatar_url) map.set(ag.agent_id, ag.avatar_url);
    }
    return map;
  }, [agents]);
  const selectedNode = useMemo(
    () => (selectedNodeId ? flatNodes.find((n) => n.id === selectedNodeId) ?? null : null),
    [flatNodes, selectedNodeId],
  );
  const filteredTree = useMemo(() => filterTreeByQuery(tree, search.trim()), [tree, search]);

  const toggleCollapse = (id: string) => {
    setCollapsed((prev) => ({ ...prev, [id]: !prev[id] }));
  };

  const toggleCheckinExpand = (checkinId: string) => {
    setExpandedCheckins((prev) => ({ ...prev, [checkinId]: !prev[checkinId] }));
  };

  const handleSelectRow = (node: OKRNode) => {
    const hasCheckins = getNodeLatestCheckins(node).length > 0;
    if (!selectedNodeId) {
      setInspectorTab(hasCheckins ? 'checkins' : 'details');
    }
    onSelectNodeId(node.id);
  };

  const handleOpenNodeCheckins = (nodeId: string) => {
    setInspectorTab('checkins');
    onSelectNodeId(nodeId);
  };

  const quickStatus = async (node: OKRNode, nextStatus: NodeStatus) => {
    if (pendingSaveNodeIds?.has(node.id)) return;
    try {
      if (onUpdateNode) {
        await onUpdateNode(node.id, { status: nextStatus });
      } else {
        await api.updateNode(node.id, { status: nextStatus });
        onChanged();
      }
      toast.success(`Marked "${node.title}" as ${nextStatus}`);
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
    const isNodeSaving = !!pendingSaveNodeIds?.has(node.id);
    const assignees = node.assignments ?? [];
    const ownOwnerIds = new Set(assignees.map((a) => a.agent_id));
    const effectiveParentOwnerIds =
      depth > 0 ? parentOwnerIds : new Set(node.parent_owner_ids ?? []);
    const isFocusKR =
      node.node_type === 'kr' && assignees.some((a) => effectiveParentOwnerIds.has(a.agent_id));
    const latestCheckins = getNodeLatestCheckins(node);
    const visibleCheckins = latestCheckins.slice(0, 3);
    const hiddenAgentCheckins = Math.max(0, latestCheckins.length - visibleCheckins.length);
    const totalCheckins = node.checkin_count ?? latestCheckins.length;

    return (
      <div key={node.id}>
        <div
          role="button"
          tabIndex={0}
          onClick={() => handleSelectRow(node)}
          onKeyDown={(e) => {
            if (e.key === 'Enter' || e.key === ' ') {
              e.preventDefault();
              handleSelectRow(node);
            }
          }}
          style={{ paddingLeft: `${16 + depth * 22}px` }}
          className={cn(
            'group cursor-pointer border-b border-line-hairline pr-4 py-2.5 transition-colors focus-visible:shadow-focus',
            isSelected ? 'bg-fill-cell-selected' : 'hover:bg-fill-cell-hover',
          )}
        >
          <div className="flex min-h-7 items-center gap-2.5">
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
            </div>

            {/* Assigned Agents */}
            {assignees.length > 0 && (
              <div
                className="hidden shrink-0 items-center gap-1.5 sm:flex"
                title={assignees.map((a) => `@${a.agent_name}`).join(', ')}
              >
                <AvatarGroup>
                  {assignees.slice(0, 3).map((a) => {
                    const avatarUrl = a.avatar_url || agentAvatarById.get(a.agent_id);
                    return (
                      <Avatar key={a.agent_id} type="agent" size="2xs" title={`@${a.agent_name}`}>
                        {avatarUrl && <AvatarImage src={avatarUrl} alt={a.display_name} />}
                        <AvatarFallback>{initials(a.display_name)}</AvatarFallback>
                      </Avatar>
                    );
                  })}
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
                onKeyDown={(e) => e.stopPropagation()}
              >
              {node.node_type === 'objective' ? (
                <DropdownMenu>
                  <DropdownMenuTrigger
                    render={
                      <Button
                        ref={(el) => {
                          if (el) plusTriggerRefs.current.set(node.id, el);
                          else plusTriggerRefs.current.delete(node.id);
                        }}
                        type="button"
                        size="icon-xs"
                        variant="ghost"
                        aria-label="Add or Assign"
                        title="Add Sub-Objective, Key Result, or Assign Agents"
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
                    <DropdownMenuSeparator />
                    <DropdownMenuItem
                      disabled={isNodeSaving}
                      onClick={() =>
                        openAssignDialog(
                          node,
                          effectiveParentOwnerIds,
                          plusTriggerRefs.current.get(node.id) ?? null,
                        )
                      }
                    >
                      <span className="flex min-w-7 shrink-0 items-center justify-center">
                        <UserPlus className="size-3.5" />
                      </span>
                      Assign Agents
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              ) : (
                <Button
                  type="button"
                  size="icon-xs"
                  variant="ghost"
                  aria-label="Assign Agents"
                  title="Assign Agents"
                  disabled={isNodeSaving}
                  onClick={(e) =>
                    openAssignDialog(node, effectiveParentOwnerIds, e.currentTarget)
                  }
                >
                  <Plus className="size-3.5" />
                </Button>
              )}
              <DropdownMenu>
                <DropdownMenuTrigger
                  render={
                    <Button
                      ref={(el) => {
                        if (el) moreTriggerRefs.current.set(node.id, el);
                        else moreTriggerRefs.current.delete(node.id);
                      }}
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
                  <DropdownMenuItem
                    disabled={isNodeSaving}
                    onClick={() =>
                      openAssignDialog(
                        node,
                        effectiveParentOwnerIds,
                        moreTriggerRefs.current.get(node.id) ?? null,
                      )
                    }
                  >
                    <UserPlus className="size-3.5" />
                    Assign Agents
                  </DropdownMenuItem>
                  <DropdownMenuSeparator />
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
                      <DropdownMenuItem
                        disabled={isNodeSaving}
                        onClick={() => quickStatus(node, 'completed')}
                      >
                        Mark Completed
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        disabled={isNodeSaving}
                        onClick={() => quickStatus(node, 'archived')}
                      >
                        Archive
                      </DropdownMenuItem>
                    </>
                  ) : (
                    <DropdownMenuItem
                      disabled={isNodeSaving}
                      onClick={() => quickStatus(node, 'active')}
                    >
                      Restore Active
                    </DropdownMenuItem>
                  )}
                </DropdownMenuContent>
              </DropdownMenu>
            </div>
          )}
          </div>

          {/* Inline latest check-ins per agent */}
          {visibleCheckins.length > 0 && (
            <div className="mt-2 space-y-1.5 pl-[68px]">
              {visibleCheckins.map((ci) => {
                const isExpanded = !!expandedCheckins[ci.id];
                const preview = formatCheckinPreview(ci.content);
                const nonEmptyLines = preview.split('\n').filter(Boolean).length;
                const canExpand = preview.length > 140 || nonEmptyLines > 3;
                const avatarUrl = ci.avatar_url || agentAvatarById.get(ci.agent_id);

                return (
                  <div
                    key={ci.id}
                    onClick={(e) => {
                      e.stopPropagation();
                      handleOpenNodeCheckins(node.id);
                    }}
                    className="rounded-md border border-line-hairline bg-layer-card px-3 py-2 transition-colors hover:border-line-strong"
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-1.5">
                        <Avatar type="agent" size="2xs" title={`@${ci.agent_name}`}>
                          {avatarUrl && (
                            <AvatarImage src={avatarUrl} alt={ci.display_name} />
                          )}
                          <AvatarFallback>{initials(ci.display_name)}</AvatarFallback>
                        </Avatar>
                        <span className="truncate font-mono text-xs font-semibold text-foreground">
                          @{ci.agent_name}
                        </span>
                        <time
                          dateTime={ci.created_at}
                          title={formatExactTime(ci.created_at)}
                          className="shrink-0 font-mono text-[11px] text-foreground-muted"
                        >
                          · {formatRelativeTime(ci.created_at)}
                        </time>
                      </div>
                      {canExpand && (
                        <button
                          type="button"
                          onClick={(e) => {
                            e.stopPropagation();
                            toggleCheckinExpand(ci.id);
                          }}
                          className="shrink-0 text-[11px] font-medium text-foreground-muted underline-offset-2 hover:text-foreground hover:underline"
                        >
                          {isExpanded ? 'Collapse' : 'Expand'}
                        </button>
                      )}
                    </div>
                    {isExpanded ? (
                      <div className="mt-1.5">
                        <MarkdownView
                          content={ci.content}
                          className="space-y-1.5 [&_h3]:text-xs [&_h4]:text-xs [&_li]:text-xs [&_p]:text-xs"
                        />
                      </div>
                    ) : (
                      <p className="mt-1 line-clamp-3 whitespace-pre-line text-xs leading-relaxed text-foreground">
                        {preview}
                      </p>
                    )}
                  </div>
                );
              })}

              {totalCheckins > visibleCheckins.length && (
                <button
                  type="button"
                  onClick={(e) => {
                    e.stopPropagation();
                    handleOpenNodeCheckins(node.id);
                  }}
                  className="font-mono text-[11px] text-foreground-muted underline-offset-2 hover:text-foreground hover:underline"
                >
                  {hiddenAgentCheckins > 0
                    ? `+${hiddenAgentCheckins} more agent check-in(s) · View all ${totalCheckins} check-ins`
                    : `View all ${totalCheckins} check-ins`}
                </button>
              )}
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
                aria-pressed={statusFilter === s}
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
          {loading ? (
            <div
              role="status"
              aria-live="polite"
              className="flex h-full min-h-48 items-center justify-center gap-2.5 text-sm text-foreground-muted"
            >
              <Spinner size="sm" />
              <span>Loading OKRs…</span>
            </div>
          ) : error ? (
            <div className="p-8" role="alert">
              <EmptyState>
                <EmptyStateContent>
                  <EmptyStateTitle>Failed to load OKRs</EmptyStateTitle>
                  <EmptyStateDescription>
                    {helperText(error, { why: 'recovery', about: 'OKR tree' })}
                  </EmptyStateDescription>
                </EmptyStateContent>
                {onRetry && (
                  <EmptyStateActions>
                    <Button type="button" variant="outline" size="sm" onClick={onRetry}>
                      <RefreshCw className="size-3.5" />
                      Retry
                    </Button>
                  </EmptyStateActions>
                )}
              </EmptyState>
            </div>
          ) : filteredTree.length === 0 ? (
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
          key={selectedNode.id}
          node={selectedNode}
          allNodesFlat={flatNodes}
          agents={agents}
          canEdit={canEdit}
          activeTab={inspectorTab}
          onTabChange={setInspectorTab}
          saving={pendingSaveNodeIds?.has(selectedNode.id)}
          onUpdateNode={onUpdateNode}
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
          if (created) {
            setInspectorTab('details');
            onSelectNodeId(created.id);
          }
        }}
      />

      <AssignAgentsDialog
        target={assignTarget}
        agents={agents}
        saving={assignTarget ? pendingSaveNodeIds?.has(assignTarget.node.id) : false}
        onUpdateNode={onUpdateNode}
        onClose={() => setAssignState(null)}
        onSuccess={onChanged}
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
