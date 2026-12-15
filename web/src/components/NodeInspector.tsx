import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Avatar,
  AvatarFallback,
  AvatarImage,
  Badge,
  Banner,
  BannerAction,
  BannerDescription,
  BannerTitle,
  Button,
  Checkbox,
  EmptyState,
  EmptyStateContent,
  EmptyStateDescription,
  EmptyStateTitle,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  Panel,
  PanelAction,
  PanelActions,
  PanelBody,
  PanelHeader,
  PanelHeaderContent,
  PanelHeading,
  PanelMeta,
  PanelScrollViewport,
  PanelTitle,
  ScrollArea,
  Separator,
  Tabs,
  TabsLabel,
  TabsList,
  TabsPanel,
  TabsTab,
  Textarea,
  Timeline,
  TimelineContent,
  TimelineItem,
  TimelineTitle,
  helperText,
  toast,
} from '@botiverse/raft-ui';
import type { TimelineItemVariant } from '@botiverse/raft-ui';
import { ArrowUpRight, Clock, Copy, Plus, Trash2, X } from 'lucide-react';
import { api } from '../api';
import type {
  AgentSummary,
  CheckinView,
  DispatchLog,
  NodeEvent,
  NodeEventType,
  NodePendingDispatch,
  NodeStatus,
  OKRNode,
} from '../types';
import { formatExactTime, formatRelativeTime, initials } from './format';
import { MarkdownView } from './MarkdownView';
import type { CreateDialogTarget } from './NodeDialogs';

export type InspectorTab = 'checkins' | 'details' | 'evolution';

interface NodeInspectorProps {
  node: OKRNode;
  allNodesFlat: OKRNode[];
  agents: AgentSummary[];
  canEdit: boolean;
  activeTab?: InspectorTab;
  onTabChange?: (tab: InspectorTab) => void;
  onClose: () => void;
  onNodeUpdated?: (updated: OKRNode) => void;
  onUpdated: () => void;
  onOpenCreate: (target: CreateDialogTarget) => void;
  onRequestDelete: (node: OKRNode) => void;
}

function eventVariant(t: NodeEventType): TimelineItemVariant {
  switch (t) {
    case 'created':
      return 'success';
    case 'parent_changed':
      return 'information';
    case 'child_added':
    case 'assignment_added':
      return 'accent';
    case 'child_removed':
    case 'assignment_removed':
    case 'status_changed':
      return 'warning';
    case 'deleted':
      return 'danger';
    default:
      return 'default';
  }
}

function sameIDSet(a: string[], b: string[]): boolean {
  const setA = new Set(a);
  const setB = new Set(b);
  if (setA.size !== setB.size) return false;
  for (const id of setA) {
    if (!setB.has(id)) return false;
  }
  return true;
}

function collectDescendantIds(root: OKRNode): Set<string> {
  const ids = new Set<string>();
  const walk = (n: OKRNode) => {
    ids.add(n.id);
    for (const c of n.children ?? []) {
      walk(c);
    }
  };
  walk(root);
  return ids;
}

export function NodeInspector({
  node,
  allNodesFlat,
  agents,
  canEdit,
  activeTab,
  onTabChange,
  onClose,
  onNodeUpdated,
  onUpdated,
  onOpenCreate,
  onRequestDelete,
}: NodeInspectorProps) {
  const [internalTab, setInternalTab] = useState<InspectorTab>('checkins');
  const tab = activeTab ?? internalTab;
  const setTab = (next: InspectorTab) => {
    setInternalTab(next);
    onTabChange?.(next);
  };

  const [title, setTitle] = useState(node.title);
  const agentAvatarById = useMemo(() => {
    const map = new Map<string, string>();
    for (const ag of agents) {
      if (ag.avatar_url) map.set(ag.agent_id, ag.avatar_url);
    }
    return map;
  }, [agents]);
  const [description, setDescription] = useState(node.description);
  const [status, setStatus] = useState<NodeStatus>(node.status);
  const [parentId, setParentId] = useState<string>(node.parent_id ?? '');
  const [effectiveUntil, setEffectiveUntil] = useState<string>(node.effective_until ?? '');
  const [driveInterval, setDriveInterval] = useState<string>(
    node.drive_interval_hours ? String(node.drive_interval_hours) : '',
  );
  const [assigneeIds, setAssigneeIds] = useState<string[]>(
    (node.assignments ?? []).map((a) => a.agent_id),
  );
  const [agentQuery, setAgentQuery] = useState('');
  const [savingNodeIds, setSavingNodeIds] = useState<Set<string>>(() => new Set());
  const savingNodeIdsRef = useRef<Set<string>>(new Set());
  const saving = savingNodeIds.has(node.id);
  const [copyingKRs, setCopyingKRs] = useState(false);

  const [checkins, setCheckins] = useState<CheckinView[]>([]);
  const [events, setEvents] = useState<NodeEvent[]>([]);
  const [dispatches, setDispatches] = useState<DispatchLog[]>([]);
  const [pendingDispatches, setPendingDispatches] = useState<NodePendingDispatch[]>([]);
  const [flushingPending, setFlushingPending] = useState(false);
  const [loadingSub, setLoadingSub] = useState(false);
  const prevNodeRef = useRef<OKRNode>(node);
  const currentNodeIdRef = useRef<string>(node.id);
  currentNodeIdRef.current = node.id;

  useEffect(() => {
    const prev = prevNodeRef.current;
    prevNodeRef.current = node;

    const nextParentId = node.parent_id ?? '';
    const nextEffectiveUntil = node.effective_until ?? '';
    const nextDriveInterval = node.drive_interval_hours ? String(node.drive_interval_hours) : '';
    const nextAssigneeIds = (node.assignments ?? []).map((a) => a.agent_id);

    if (prev.id !== node.id) {
      setTitle(node.title);
      setDescription(node.description);
      setStatus(node.status);
      setParentId(nextParentId);
      setEffectiveUntil(nextEffectiveUntil);
      setDriveInterval(nextDriveInterval);
      setAssigneeIds(nextAssigneeIds);
      setAgentQuery('');
      return;
    }

    const prevParentId = prev.parent_id ?? '';
    const prevEffectiveUntil = prev.effective_until ?? '';
    const prevDriveInterval = prev.drive_interval_hours ? String(prev.drive_interval_hours) : '';
    const prevAssigneeIds = (prev.assignments ?? []).map((a) => a.agent_id);

    setTitle((curr) => (curr === prev.title ? node.title : curr));
    setDescription((curr) => (curr === prev.description ? node.description : curr));
    setStatus((curr) => (curr === prev.status ? node.status : curr));
    setParentId((curr) => (curr === prevParentId ? nextParentId : curr));
    setEffectiveUntil((curr) => (curr === prevEffectiveUntil ? nextEffectiveUntil : curr));
    setDriveInterval((curr) => (curr === prevDriveInterval ? nextDriveInterval : curr));
    setAssigneeIds((curr) => (sameIDSet(curr, prevAssigneeIds) ? nextAssigneeIds : curr));
  }, [node]);

  useEffect(() => {
    let active = true;
    setLoadingSub(true);
    Promise.all([api.nodeCheckins(node.id), api.nodeEvents(node.id)])
      .then(([ciRes, evRes]) => {
        if (!active) return;
        setCheckins(ciRes.checkins ?? []);
        setEvents(evRes.events ?? []);
        setDispatches(evRes.dispatches ?? []);
        setPendingDispatches(evRes.pending ?? []);
      })
      .catch(() => {
        if (!active) return;
        setCheckins([]);
        setEvents([]);
        setDispatches([]);
        setPendingDispatches([]);
      })
      .finally(() => {
        if (active) setLoadingSub(false);
      });
    return () => {
      active = false;
    };
  }, [node.id, node.updated_at]);

  // Keep Evolution fresh while a notification for this node is queued in the debounce window
  useEffect(() => {
    if (pendingDispatches.length === 0) return;
    let active = true;
    const timer = window.setInterval(() => {
      api
        .nodeEvents(node.id)
        .then((evRes) => {
          if (!active) return;
          setEvents(evRes.events ?? []);
          setDispatches(evRes.dispatches ?? []);
          setPendingDispatches(evRes.pending ?? []);
        })
        .catch(() => {});
    }, 3000);
    return () => {
      active = false;
      window.clearInterval(timer);
    };
  }, [node.id, pendingDispatches.length]);

  const handleFlushPending = async () => {
    setFlushingPending(true);
    try {
      const res = await api.flushNotifications();
      toast.success(`Sent updates to ${res.flushed_agents} agent(s)`);
      const evRes = await api.nodeEvents(node.id);
      setEvents(evRes.events ?? []);
      setDispatches(evRes.dispatches ?? []);
      setPendingDispatches(evRes.pending ?? []);
      onUpdated();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Send failed');
    } finally {
      setFlushingPending(false);
    }
  };

  const timelineEntries = useMemo(() => {
    type Entry =
      | { kind: 'event'; created_at: string; event: NodeEvent }
      | { kind: 'dispatch'; created_at: string; dispatch: DispatchLog };
    const merged: Entry[] = [
      ...events.map((event) => ({ kind: 'event' as const, created_at: event.created_at, event })),
      ...dispatches.map((dispatch) => ({
        kind: 'dispatch' as const,
        created_at: dispatch.created_at,
        dispatch,
      })),
    ];
    merged.sort((a, b) => (a.created_at < b.created_at ? 1 : a.created_at > b.created_at ? -1 : 0));
    return merged;
  }, [events, dispatches]);

  const forbiddenParentIds = useMemo(() => collectDescendantIds(node), [node]);

  const parentOptions = useMemo(() => {
    return allNodesFlat.filter(
      (n) => n.node_type === 'objective' && !forbiddenParentIds.has(n.id),
    );
  }, [allNodesFlat, forbiddenParentIds]);

  const parentNode = useMemo(
    () => (node.parent_id ? allNodesFlat.find((n) => n.id === node.parent_id) ?? null : null),
    [allNodesFlat, node.parent_id],
  );

  const parentOwnerIds = useMemo(
    () =>
      new Set(
        parentNode
          ? (parentNode.assignments ?? []).map((a) => a.agent_id)
          : (node.parent_owner_ids ?? []),
      ),
    [parentNode, node.parent_owner_ids],
  );

  const parentHasActiveKRs = useMemo(() => {
    if (!parentNode) return false;
    return allNodesFlat.some(
      (n) => n.parent_id === parentNode.id && n.node_type === 'kr' && n.status === 'active',
    );
  }, [allNodesFlat, parentNode]);

  const filteredAgents = useMemo(() => {
    const q = agentQuery.trim().toLowerCase();
    return agents.filter((a) => {
      if (!q) return true;
      return (
        a.display_name.toLowerCase().includes(q) || a.agent_name.toLowerCase().includes(q)
      );
    });
  }, [agents, agentQuery]);

  const toggleAgent = (id: string) => {
    if (!canEdit) return;
    setAssigneeIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    const targetNodeId = node.id;
    if (!canEdit || !title.trim() || savingNodeIdsRef.current.has(targetNodeId)) return;
    const submittedTitle = title;
    const submittedDescription = description;
    const submittedStatus = status;
    const submittedParentId = parentId;
    const submittedEffectiveUntil = effectiveUntil;
    const submittedDriveInterval = driveInterval;
    const submittedAssigneeIds = assigneeIds;

    savingNodeIdsRef.current.add(targetNodeId);
    setSavingNodeIds((prev) => {
      const next = new Set(prev);
      next.add(targetNodeId);
      return next;
    });
    try {
      const parsedInterval = submittedDriveInterval.trim()
        ? Number(submittedDriveInterval.trim())
        : null;
      const payload: Record<string, unknown> = {
        title: submittedTitle.trim(),
        description: submittedDescription.trim(),
        status: submittedStatus,
        assignee_ids: submittedAssigneeIds,
      };
      if (node.node_type === 'objective' && submittedParentId === '') {
        payload.clear_parent = true;
      } else if (submittedParentId !== (node.parent_id ?? '')) {
        payload.parent_id = submittedParentId;
      }
      if (submittedEffectiveUntil.trim() === '') {
        payload.clear_effective = true;
      } else {
        payload.effective_until = submittedEffectiveUntil.trim();
      }
      if (parsedInterval === null || Number.isNaN(parsedInterval) || parsedInterval <= 0) {
        payload.clear_drive_interval = true;
      } else {
        payload.drive_interval_hours = parsedInterval;
      }

      const updated = await api.updateNode(targetNodeId, payload);
      if (currentNodeIdRef.current === targetNodeId) {
        const prevBeforeSave = prevNodeRef.current;
        prevNodeRef.current = updated;
        const prevParentId = prevBeforeSave.parent_id ?? '';
        const prevEffectiveUntil = prevBeforeSave.effective_until ?? '';
        const prevDriveInterval = prevBeforeSave.drive_interval_hours
          ? String(prevBeforeSave.drive_interval_hours)
          : '';
        const prevAssigneeIds = (prevBeforeSave.assignments ?? []).map((a) => a.agent_id);
        const nextParentId = updated.parent_id ?? '';
        const nextEffectiveUntil = updated.effective_until ?? '';
        const nextDriveInterval = updated.drive_interval_hours
          ? String(updated.drive_interval_hours)
          : '';
        const nextAssigneeIds = (updated.assignments ?? []).map((a) => a.agent_id);

        setTitle((curr) =>
          curr === submittedTitle || curr === prevBeforeSave.title ? updated.title : curr,
        );
        setDescription((curr) =>
          curr === submittedDescription || curr === prevBeforeSave.description
            ? updated.description
            : curr,
        );
        setStatus((curr) =>
          curr === submittedStatus || curr === prevBeforeSave.status ? updated.status : curr,
        );
        setParentId((curr) =>
          curr === submittedParentId || curr === prevParentId ? nextParentId : curr,
        );
        setEffectiveUntil((curr) =>
          curr === submittedEffectiveUntil || curr === prevEffectiveUntil
            ? nextEffectiveUntil
            : curr,
        );
        setDriveInterval((curr) =>
          curr === submittedDriveInterval || curr === prevDriveInterval
            ? nextDriveInterval
            : curr,
        );
        setAssigneeIds((curr) =>
          sameIDSet(curr, submittedAssigneeIds) || sameIDSet(curr, prevAssigneeIds)
            ? nextAssigneeIds
            : curr,
        );
      }
      onNodeUpdated?.(updated);
      toast.success('Changes saved');
      onUpdated();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Save failed');
    } finally {
      savingNodeIdsRef.current.delete(targetNodeId);
      setSavingNodeIds((prev) => {
        if (!prev.has(targetNodeId)) return prev;
        const next = new Set(prev);
        next.delete(targetNodeId);
        return next;
      });
    }
  };

  const handleCopyParentKRs = async () => {
    setCopyingKRs(true);
    try {
      const res = await api.copyParentKRs(node.id);
      if (res.created_count === 0) {
        toast.info('All parent KRs already exist under this Objective');
      } else {
        toast.success(`Copied ${res.created_count} KR(s) from parent Objective`);
        onUpdated();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Copy failed');
    } finally {
      setCopyingKRs(false);
    }
  };

  const hasChildren = (node.children?.length ?? 0) > 0;

  return (
    <Panel className="flex h-full min-h-0 w-[440px] shrink-0 flex-col overflow-hidden border-l border-line-seam bg-layer-canvas">
      <PanelHeader className="shrink-0 border-b border-line-seam px-4">
        <PanelHeaderContent>
          <PanelHeading>
            <Badge
              appearance="outline"
              variant="information"
              className="shrink-0"
            >
              {node.node_type === 'objective' ? 'O' : 'KR'}
            </Badge>
            <PanelTitle className="text-sm">{node.title}</PanelTitle>
          </PanelHeading>
          <PanelMeta className="font-mono">{node.id}</PanelMeta>
        </PanelHeaderContent>
        <PanelActions>
          <PanelAction aria-label="Close inspector" onClick={onClose}>
            <X className="size-4" />
          </PanelAction>
        </PanelActions>
      </PanelHeader>

      <Tabs
        value={tab}
        onValueChange={(v) => setTab(v as InspectorTab)}
        className="flex min-h-0 flex-1 flex-col overflow-hidden"
      >
        <div className="shrink-0 border-b border-line-hairline px-4 py-2.5">
          <TabsList>
            <TabsTab value="checkins">
              <TabsLabel>Check-ins ({checkins.length})</TabsLabel>
            </TabsTab>
            <TabsTab value="details">
              <TabsLabel>Details</TabsLabel>
            </TabsTab>
            <TabsTab value="evolution">
              <TabsLabel>Evolution ({timelineEntries.length})</TabsLabel>
            </TabsTab>
          </TabsList>
        </div>

        <PanelBody className="min-h-0 flex-1">
          <TabsPanel value="details" className="h-full">
            <PanelScrollViewport contentClassName="space-y-5 p-4">
              {canEdit && node.node_type === 'objective' && (
                <div className="flex flex-wrap gap-1.5">
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() =>
                      onOpenCreate({ mode: 'create', nodeType: 'objective', parentNode: node })
                    }
                  >
                    <Plus className="size-3.5" />
                    Sub-O
                  </Button>
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() =>
                      onOpenCreate({ mode: 'create', nodeType: 'kr', parentNode: node })
                    }
                  >
                    <Plus className="size-3.5" />
                    KR
                  </Button>
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    onClick={() =>
                      onOpenCreate({
                        mode: 'insert-parent',
                        nodeType: 'objective',
                        targetChildNode: node,
                      })
                    }
                  >
                    <ArrowUpRight className="size-3.5" />
                    Insert Parent O
                  </Button>
                  {parentHasActiveKRs && (
                    <Button
                      type="button"
                      size="xs"
                      variant="outline"
                      loading={copyingKRs}
                      onClick={handleCopyParentKRs}
                    >
                      <Copy className="size-3.5" />
                      Copy Parent KRs
                    </Button>
                  )}
                </div>
              )}

              <form onSubmit={handleSave} className="space-y-4">
                <Field>
                  <FieldLabel>Title</FieldLabel>
                  <Input
                    required
                    disabled={!canEdit}
                    value={title}
                    onChange={(e) => setTitle(e.target.value)}
                  />
                </Field>

                <Field>
                  <FieldLabel optional>Description &amp; context</FieldLabel>
                  <Textarea
                    rows={3}
                    disabled={!canEdit}
                    value={description}
                    onChange={(e) => setDescription(e.target.value)}
                  />
                </Field>

                <Field>
                  <FieldLabel>Parent Objective</FieldLabel>
                  <select
                    disabled={!canEdit}
                    value={parentId}
                    onChange={(e) => setParentId(e.target.value)}
                    className="h-9 w-full rounded-md border-[1.5px] border-line-field bg-layer-card px-2.5 text-sm text-foreground focus-visible:shadow-focus disabled:opacity-60"
                  >
                    {node.node_type === 'objective' && (
                      <option value="">Top-level (no parent)</option>
                    )}
                    {parentOptions.map((opt) => (
                      <option key={opt.id} value={opt.id}>
                        {opt.title} ({opt.id})
                      </option>
                    ))}
                  </select>
                </Field>

                <Field>
                  <FieldLabel>Status</FieldLabel>
                  <select
                    disabled={!canEdit}
                    value={status}
                    onChange={(e) => setStatus(e.target.value as NodeStatus)}
                    className="h-9 w-full rounded-md border-[1.5px] border-line-field bg-layer-card px-2.5 text-sm text-foreground focus-visible:shadow-focus disabled:opacity-60"
                  >
                    <option value="active">Active</option>
                    <option value="completed">Completed</option>
                    <option value="archived">Archived</option>
                  </select>
                </Field>

                <div className="grid grid-cols-2 gap-3">
                  <Field>
                    <FieldLabel optional>Effective until</FieldLabel>
                    <Input
                      type="date"
                      disabled={!canEdit}
                      value={effectiveUntil}
                      onChange={(e) => setEffectiveUntil(e.target.value)}
                    />
                  </Field>

                  <Field>
                    <FieldLabel optional>Check-in interval (hrs)</FieldLabel>
                    <Input
                      type="number"
                      min={0}
                      disabled={!canEdit}
                      value={driveInterval}
                      onChange={(e) => setDriveInterval(e.target.value)}
                      placeholder="Default"
                    />
                  </Field>
                </div>

                <Separator />

                <Field>
                  <FieldLabel optional>Aligned Agents ({assigneeIds.length})</FieldLabel>
                  <FieldDescription>
                    {helperText(
                      node.node_type === 'kr'
                        ? 'If an agent also aligns to the parent Objective, selecting them here emphasizes this KR as ★ FOCUS.'
                        : 'Assigned agents receive this Objective and all active KRs under it.',
                      { why: 'audience', about: 'agent alignment' },
                    )}
                  </FieldDescription>
                  {canEdit && (
                    <Input
                      value={agentQuery}
                      onChange={(e) => setAgentQuery(e.target.value)}
                      placeholder="Filter agents..."
                      className="mt-1"
                    />
                  )}
                  <ScrollArea
                    className="mt-2 max-h-52 rounded-md border border-line-hairline bg-layer-card"
                    contentClassName="divide-y divide-line-hairline"
                  >
                    {filteredAgents.length === 0 ? (
                      <div className="px-3 py-4 text-center font-mono text-xs text-foreground">
                        No agents found.
                      </div>
                    ) : (
                      filteredAgents.map((ag) => {
                        const checked = assigneeIds.includes(ag.agent_id);
                        const isEmphasis =
                          node.node_type === 'kr' && parentOwnerIds.has(ag.agent_id);
                        return (
                          <label
                            key={ag.agent_id}
                            className="flex cursor-pointer items-center gap-2.5 px-3 py-2 hover:bg-fill-cell-hover"
                          >
                            <Checkbox
                              disabled={!canEdit}
                              checked={checked}
                              onCheckedChange={() => toggleAgent(ag.agent_id)}
                            />
                            <Avatar type="agent" size="xs">
                              {ag.avatar_url && (
                                <AvatarImage src={ag.avatar_url} alt={ag.display_name} />
                              )}
                              <AvatarFallback>{initials(ag.display_name)}</AvatarFallback>
                            </Avatar>
                            <div className="min-w-0 flex-1 truncate text-sm text-foreground">
                              {ag.display_name}
                            </div>
                            {isEmphasis && (
                              <Badge appearance="soft" variant="you">
                                ★ FOCUS
                              </Badge>
                            )}
                          </label>
                        );
                      })
                    )}
                  </ScrollArea>
                </Field>

                {canEdit && (
                  <div className="flex items-center justify-between pt-2">
                    <Button
                      type="button"
                      variant="danger-outline"
                      size="sm"
                      disabled={hasChildren}
                      onClick={() => onRequestDelete(node)}
                      title={
                        hasChildren
                          ? 'Archive or move children before deleting'
                          : 'Delete this leaf node'
                      }
                    >
                      <Trash2 className="size-3.5" />
                      Delete
                    </Button>
                    <Button type="submit" variant="primary" size="sm" loading={saving}>
                      Save changes
                    </Button>
                  </div>
                )}
              </form>
            </PanelScrollViewport>
          </TabsPanel>

          <TabsPanel value="checkins" className="h-full">
            <PanelScrollViewport contentClassName="p-4">
              {loadingSub ? (
                <div className="py-8 text-center font-mono text-xs text-foreground">
                  Loading check-ins…
                </div>
              ) : checkins.length === 0 ? (
                <EmptyState>
                  <EmptyStateContent>
                    <EmptyStateTitle>No check-ins yet</EmptyStateTitle>
                    <EmptyStateDescription>
                      {helperText(
                        'Aligned agents submit a plain-text check-in when assigned, when this OKR changes, or on periodic reminders.',
                        { why: 'audience', about: 'check-ins' },
                      )}
                    </EmptyStateDescription>
                  </EmptyStateContent>
                </EmptyState>
              ) : (
                <div className="divide-y divide-line-hairline">
                  {checkins.map((ci) => {
                    const avatarUrl = ci.avatar_url || agentAvatarById.get(ci.agent_id);
                    return (
                      <article key={ci.id} className="space-y-2 py-4 first:pt-0">
                        <div className="flex items-center justify-between gap-2">
                          <div className="flex min-w-0 items-center gap-2">
                            <Avatar type="agent" size="xs">
                              {avatarUrl && (
                                <AvatarImage src={avatarUrl} alt={ci.display_name} />
                              )}
                              <AvatarFallback>{initials(ci.display_name)}</AvatarFallback>
                            </Avatar>
                            <span className="truncate text-sm font-semibold text-foreground">
                              @{ci.agent_name}
                            </span>
                          </div>
                          <time
                            dateTime={ci.created_at}
                            title={formatExactTime(ci.created_at)}
                            className="shrink-0 font-mono text-xs text-foreground"
                          >
                            {formatRelativeTime(ci.created_at)}
                          </time>
                        </div>
                        <MarkdownView content={ci.content} />
                      </article>
                    );
                  })}
                </div>
              )}
            </PanelScrollViewport>
          </TabsPanel>

          <TabsPanel value="evolution" className="h-full">
            <PanelScrollViewport contentClassName="space-y-4 p-4">
              {pendingDispatches.length > 0 && (
                <Banner status="info" size="sm">
                  <Clock className="size-4 shrink-0" />
                  <BannerTitle>
                    Queued notification for{' '}
                    {pendingDispatches.map((p) => `@${p.agent_name}`).join(', ')}
                  </BannerTitle>
                  <BannerDescription>
                    {helperText(
                      `Sending automatically in ~${Math.max(...pendingDispatches.map((p) => p.seconds_remaining))}s.`,
                      { why: 'consequence', about: 'queued notification' },
                    )}
                  </BannerDescription>
                  {canEdit && (
                    <BannerAction>
                      <Button
                        type="button"
                        size="xs"
                        variant="outline"
                        loading={flushingPending}
                        onClick={handleFlushPending}
                      >
                        Send now
                      </Button>
                    </BannerAction>
                  )}
                </Banner>
              )}

              {loadingSub ? (
                <div className="py-8 text-center font-mono text-xs text-foreground">
                  Loading evolution history…
                </div>
              ) : timelineEntries.length === 0 ? (
                <EmptyState>
                  <EmptyStateContent>
                    <EmptyStateTitle>No evolution events recorded</EmptyStateTitle>
                    <EmptyStateDescription>
                      {helperText(
                        'Text edits, parent moves, child changes, assignment updates, and agent notification dispatches on this node are recorded here.',
                        { why: 'audience', about: 'node evolution' },
                      )}
                    </EmptyStateDescription>
                  </EmptyStateContent>
                </EmptyState>
              ) : (
                <Timeline size="sm">
                  {timelineEntries.map((entry) => {
                    if (entry.kind === 'event') {
                      const ev = entry.event;
                      return (
                        <TimelineItem key={ev.id} variant={eventVariant(ev.event_type)}>
                          <TimelineTitle style={{ gridColumn: '1 / -1' }}>
                            {ev.summary}
                          </TimelineTitle>
                          <TimelineContent className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
                            <Badge appearance="outline" variant="muted">
                              {ev.event_type}
                            </Badge>
                            <span>@{ev.actor_name}</span>
                            <span aria-hidden="true">·</span>
                            <time
                              dateTime={ev.created_at}
                              title={formatExactTime(ev.created_at)}
                            >
                              {formatExactTime(ev.created_at)}
                            </time>
                          </TimelineContent>
                        </TimelineItem>
                      );
                    }
                    const d = entry.dispatch;
                    const ok = d.status === 'sent';
                    const handle = d.agent_name || d.agent_id;
                    return (
                      <TimelineItem key={`dsp-${d.id}`} variant={ok ? 'success' : 'danger'}>
                        <TimelineTitle style={{ gridColumn: '1 / -1' }}>
                          {ok
                            ? `Notification delivered to @${handle}`
                            : `Notification failed for @${handle}${d.error_message ? `: ${d.error_message}` : ''}`}
                        </TimelineTitle>
                        <TimelineContent className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1">
                          <Badge appearance="soft" variant={ok ? 'success' : 'danger'}>
                            {ok ? 'notified' : 'notify_failed'}
                          </Badge>
                          <Badge appearance="outline" variant="muted">
                            {d.trigger_type}
                          </Badge>
                          <span aria-hidden="true">·</span>
                          <time dateTime={d.created_at} title={formatExactTime(d.created_at)}>
                            {formatExactTime(d.created_at)}
                          </time>
                        </TimelineContent>
                      </TimelineItem>
                    );
                  })}
                </Timeline>
              )}
            </PanelScrollViewport>
          </TabsPanel>
        </PanelBody>
      </Tabs>
    </Panel>
  );
}
