import { useEffect, useMemo, useRef, useState } from 'react';
import {
  AlertDialog,
  AlertDialogAction,
  AlertDialogBody,
  AlertDialogCancel,
  AlertDialogClose,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
  Avatar,
  AvatarFallback,
  AvatarImage,
  Badge,
  Button,
  Checkbox,
  Dialog,
  DialogBody,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  ScrollArea,
  Textarea,
  helperText,
  toast,
} from '@botiverse/raft-ui';
import { cn } from '@botiverse/raft-ui/cn';
import { api } from '../api';
import type { AgentSummary, NodeType, OKRNode } from '../types';
import { initials } from './format';

export interface CreateDialogTarget {
  mode: 'create' | 'insert-parent';
  nodeType: NodeType;
  parentNode?: OKRNode | null;
  targetChildNode?: OKRNode | null;
}

interface NodeCreateDialogProps {
  target: CreateDialogTarget | null;
  agents: AgentSummary[];
  onClose: () => void;
  onSuccess: (createdNode?: OKRNode) => void;
}

export function NodeCreateDialog({ target, agents, onClose, onSuccess }: NodeCreateDialogProps) {
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const [assigneeIds, setAssigneeIds] = useState<string[]>([]);
  const [agentQuery, setAgentQuery] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (target) {
      setTitle('');
      setDescription('');
      setAssigneeIds([]);
      setAgentQuery('');
    }
  }, [target]);

  if (!target) return null;

  const isInsertParent = target.mode === 'insert-parent';
  const parentOwnerIds = new Set((target.parentNode?.assignments ?? []).map((a) => a.agent_id));
  const filteredAgents = agents.filter((a) => {
    const q = agentQuery.trim().toLowerCase();
    if (!q) return true;
    return a.display_name.toLowerCase().includes(q) || a.agent_name.toLowerCase().includes(q);
  });

  const toggleAgent = (id: string) => {
    setAssigneeIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    setSubmitting(true);
    try {
      if (isInsertParent && target.targetChildNode) {
        const res = await api.insertParent(target.targetChildNode.id, {
          title: title.trim(),
          description: description.trim(),
        });
        toast.success(`Inserted parent Objective "${res.parent.title}"`);
        onSuccess(res.parent);
        onClose();
      } else {
        const created = await api.createNode({
          parent_id: target.parentNode?.id ?? null,
          node_type: target.nodeType,
          title: title.trim(),
          description: description.trim(),
          assignee_ids: assigneeIds,
        });
        toast.success(`Created ${target.nodeType === 'kr' ? 'Key Result' : 'Objective'}`);
        onSuccess(created);
        onClose();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Operation failed');
    } finally {
      setSubmitting(false);
    }
  };

  const dialogTitle = isInsertParent
    ? 'Insert Parent Objective'
    : target.nodeType === 'kr'
      ? 'New Key Result'
      : target.parentNode
        ? 'New Sub-Objective'
        : 'New Top-Level Objective';

  const descCopy = isInsertParent
    ? helperText(
        `"${target.targetChildNode?.title}" will become a child of this new Objective, and affected agents will be notified of the parent change.`,
        { why: 'consequence', about: 'OKR hierarchy' },
      )
    : target.parentNode
      ? helperText(
          `Created under "${target.parentNode.title}". Assigned agents (and parent Objective owners for KRs) are notified after the debounce window.`,
          { why: 'audience', about: 'OKR node' },
        )
      : helperText(
          'Assigned agents will receive an update event and align their work to this Objective.',
          { why: 'audience', about: 'OKR node' },
        );

  return (
    <Dialog open={!!target} onOpenChange={(open) => !open && onClose()}>
      <DialogContent size="md">
        <form onSubmit={handleSubmit} className="flex min-h-0 flex-1 flex-col">
          <DialogHeader>
            <DialogTitle>{dialogTitle}</DialogTitle>
            <DialogClose />
          </DialogHeader>

          <DialogBody className="space-y-4">
            <DialogDescription>{descCopy}</DialogDescription>

            <Field>
              <FieldLabel>Title</FieldLabel>
              <Input
                required
                autoFocus
                value={title}
                onChange={(e) => setTitle(e.target.value)}
                placeholder={
                  target.nodeType === 'kr'
                    ? 'e.g. Unit test coverage reaches 100%'
                    : 'e.g. Improve product engineering quality'
                }
              />
            </Field>

            <Field>
              <FieldLabel optional>Description &amp; context</FieldLabel>
              <Textarea
                rows={3}
                value={description}
                onChange={(e) => setDescription(e.target.value)}
                placeholder="Background, scope boundaries, or concrete standards..."
              />
            </Field>

            {!isInsertParent && (
              <Field>
                <FieldLabel optional>Align Agents ({assigneeIds.length} selected)</FieldLabel>
                <FieldDescription>
                  {helperText(
                    target.nodeType === 'kr'
                      ? 'Assigning a KR to an agent who already aligns to its parent Objective marks it as ★ FOCUS.'
                      : 'Agents assigned to an Objective automatically align to all active KRs under it.',
                    { why: 'consequence', about: 'agent alignment' },
                  )}
                </FieldDescription>
                <Input
                  value={agentQuery}
                  onChange={(e) => setAgentQuery(e.target.value)}
                  placeholder="Filter agents..."
                  className="mt-1"
                />
                <ScrollArea
                  className="mt-2 max-h-44 rounded-md border border-line-hairline bg-layer-card"
                  contentClassName="divide-y divide-line-hairline"
                >
                  {filteredAgents.length === 0 ? (
                    <div className="px-3 py-4 text-center font-mono text-xs text-foreground">
                      No matching agents. Sync agents first in the Agents tab.
                    </div>
                  ) : (
                    filteredAgents.map((ag) => {
                      const checked = assigneeIds.includes(ag.agent_id);
                      const isEmphasis = target.nodeType === 'kr' && parentOwnerIds.has(ag.agent_id);
                      return (
                        <label
                          key={ag.agent_id}
                          className="flex cursor-pointer items-center gap-2.5 px-3 py-2 hover:bg-fill-cell-hover"
                        >
                          <Checkbox
                            checked={checked}
                            onCheckedChange={() => toggleAgent(ag.agent_id)}
                          />
                          <Avatar type="agent" size="xs">
                            {ag.avatar_url && <AvatarImage src={ag.avatar_url} alt={ag.display_name} />}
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
            )}
          </DialogBody>

          <DialogFooter>
            <DialogClose
              render={
                <Button type="button" variant="outline" size="sm" disabled={submitting}>
                  Cancel
                </Button>
              }
            />
            <Button type="submit" variant="primary" size="sm" loading={submitting} disabled={!title.trim()}>
              {isInsertParent ? 'Insert Parent' : 'Create'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export interface AssignDialogTarget {
  node: OKRNode;
  parentOwnerIds: Set<string>;
  triggerEl?: HTMLElement | null;
}

interface AssignAgentsDialogProps {
  target: AssignDialogTarget | null;
  agents: AgentSummary[];
  onClose: () => void;
  onSuccess: (updated: OKRNode) => void;
}

export function AssignAgentsDialog({
  target,
  agents,
  onClose,
  onSuccess,
}: AssignAgentsDialogProps) {
  const [activeTarget, setActiveTarget] = useState<AssignDialogTarget | null>(target);
  const returnFocusRef = useRef<HTMLElement | null>(null);
  const [assigneeIds, setAssigneeIds] = useState<string[]>([]);
  const [initialIds, setInitialIds] = useState<string[]>([]);
  const [agentQuery, setAgentQuery] = useState('');
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (target) {
      setActiveTarget(target);
      returnFocusRef.current = target.triggerEl ?? null;
      const current = Array.from(new Set((target.node.assignments ?? []).map((a) => a.agent_id)));
      setAssigneeIds(current);
      setInitialIds(current);
      setAgentQuery('');
    }
  }, [target]);

  const initialSet = useMemo(() => new Set(initialIds), [initialIds]);

  const selectableAgents = useMemo(() => {
    const byId = new Map<string, { agent_id: string; agent_name: string; display_name: string; avatar_url?: string | null }>();
    for (const ag of agents) {
      byId.set(ag.agent_id, ag);
    }
    for (const assigned of activeTarget?.node.assignments ?? []) {
      if (!byId.has(assigned.agent_id)) {
        byId.set(assigned.agent_id, {
          agent_id: assigned.agent_id,
          agent_name: assigned.agent_name,
          display_name: assigned.display_name,
          avatar_url: assigned.avatar_url,
        });
      }
    }
    return Array.from(byId.values());
  }, [agents, activeTarget]);

  const filteredAgents = useMemo(() => {
    const q = agentQuery.trim().toLowerCase();
    const list = selectableAgents.filter((a) => {
      if (!q) return true;
      return (
        a.display_name.toLowerCase().includes(q) ||
        `@${a.agent_name}`.toLowerCase().includes(q)
      );
    });
    // Sort initially assigned agents first so current owners are immediately visible
    // without jumping rows when toggling checkboxes.
    return [...list].sort((a, b) => {
      const aAssigned = initialSet.has(a.agent_id) ? 0 : 1;
      const bAssigned = initialSet.has(b.agent_id) ? 0 : 1;
      if (aAssigned !== bAssigned) return aAssigned - bAssigned;
      return a.display_name.localeCompare(b.display_name);
    });
  }, [selectableAgents, agentQuery, initialSet]);

  const isDirty = useMemo(() => {
    if (assigneeIds.length !== initialIds.length) return true;
    const set = new Set(assigneeIds);
    return initialIds.some((id) => !set.has(id));
  }, [assigneeIds, initialIds]);

  const shownTarget = target ?? activeTarget;
  const node = shownTarget?.node ?? null;
  const parentOwnerIds = shownTarget?.parentOwnerIds ?? new Set<string>();
  const isKR = node?.node_type === 'kr';

  const toggleAgent = (id: string) => {
    if (submitting) return;
    setAssigneeIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!node || !isDirty || submitting) return;
    setSubmitting(true);
    try {
      const updated = await api.updateNode(node.id, { assignee_ids: assigneeIds });
      toast.success(`Updated assignments for "${node.title}"`);
      onSuccess(updated);
      onClose();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to update assignments');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Dialog open={!!target} onOpenChange={(open) => !open && !submitting && onClose()}>
      {node && (
        <DialogContent
          size="md"
          finalFocus={() =>
            returnFocusRef.current && returnFocusRef.current.isConnected
              ? returnFocusRef.current
              : undefined
          }
        >
          <form onSubmit={handleSubmit} className="flex min-h-0 flex-1 flex-col">
            <DialogHeader>
              <DialogTitle>Assign Agents</DialogTitle>
              <DialogClose disabled={submitting} />
            </DialogHeader>

            <DialogBody className="space-y-4">
              <div className="flex items-center gap-2 rounded-md border border-line-hairline bg-layer-subtle px-3 py-2">
                <Badge
                  appearance="outline"
                  variant="information"
                  className="min-w-7 shrink-0 justify-center"
                >
                  {isKR ? 'KR' : 'O'}
                </Badge>
                <span className="truncate text-sm font-medium text-foreground">{node.title}</span>
              </div>

              <Field>
                <FieldLabel>Aligned Agents ({assigneeIds.length} selected)</FieldLabel>
                <FieldDescription>
                  {helperText(
                    isKR
                      ? 'Assigning a KR to an agent who already aligns to its parent Objective marks it as ★ FOCUS.'
                      : 'Agents assigned to an Objective automatically align to all active KRs under it.',
                    { why: 'consequence', about: 'agent alignment' },
                  )}
                </FieldDescription>
                <Input
                  autoFocus
                  disabled={submitting}
                  value={agentQuery}
                  onChange={(e) => setAgentQuery(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter') e.preventDefault();
                  }}
                  placeholder="Filter agents by name or @handle…"
                  className="mt-1"
                />
                <ScrollArea
                  className="mt-2 max-h-64 rounded-md border border-line-hairline bg-layer-card"
                  contentClassName="divide-y divide-line-hairline"
                >
                  {filteredAgents.length === 0 ? (
                    <div className="px-3 py-4 text-center font-mono text-xs text-foreground">
                      {selectableAgents.length === 0
                        ? 'No agents synced yet. Sync agents first in the Agents tab.'
                        : 'No matching agents.'}
                    </div>
                  ) : (
                    filteredAgents.map((ag) => {
                      const checked = assigneeIds.includes(ag.agent_id);
                      const isEmphasis = isKR && parentOwnerIds.has(ag.agent_id);
                      return (
                        <label
                          key={ag.agent_id}
                          className={cn(
                            'flex items-center gap-2.5 px-3 py-2',
                            submitting
                              ? 'cursor-not-allowed opacity-60'
                              : 'cursor-pointer hover:bg-fill-cell-hover',
                          )}
                        >
                          <Checkbox
                            checked={checked}
                            disabled={submitting}
                            onCheckedChange={() => toggleAgent(ag.agent_id)}
                          />
                          <Avatar type="agent" size="xs">
                            {ag.avatar_url && <AvatarImage src={ag.avatar_url} alt={ag.display_name} />}
                            <AvatarFallback>{initials(ag.display_name)}</AvatarFallback>
                          </Avatar>
                          <div className="min-w-0 flex-1">
                            <div className="truncate text-sm text-foreground">{ag.display_name}</div>
                            {ag.display_name !== ag.agent_name && (
                              <div className="truncate font-mono text-[11px] text-foreground-muted">
                                @{ag.agent_name}
                              </div>
                            )}
                          </div>
                          {isEmphasis && (
                            <Badge appearance="soft" variant="you" className="shrink-0">
                              ★ FOCUS
                            </Badge>
                          )}
                        </label>
                      );
                    })
                  )}
                </ScrollArea>
              </Field>
            </DialogBody>

            <DialogFooter>
              <DialogClose
                render={
                  <Button type="button" variant="outline" size="sm" disabled={submitting}>
                    Cancel
                  </Button>
                }
              />
              <Button
                type="submit"
                variant="primary"
                size="sm"
                loading={submitting}
                disabled={!isDirty}
              >
                Save Assignments
              </Button>
            </DialogFooter>
          </form>
        </DialogContent>
      )}
    </Dialog>
  );
}

interface DeleteNodeAlertProps {
  node: OKRNode | null;
  onClose: () => void;
  onDeleted: () => void;
}

export function DeleteNodeAlert({ node, onClose, onDeleted }: DeleteNodeAlertProps) {
  const [deleting, setDeleting] = useState(false);

  const handleDelete = async () => {
    if (!node) return;
    setDeleting(true);
    try {
      await api.deleteNode(node.id);
      toast.success(`Deleted "${node.title}"`);
      onDeleted();
      onClose();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to delete node');
    } finally {
      setDeleting(false);
    }
  };

  return (
    <AlertDialog open={!!node} onOpenChange={(open) => !open && onClose()}>
      <AlertDialogContent>
        <AlertDialogHeader>
          <AlertDialogTitle>Delete this {node?.node_type === 'kr' ? 'Key Result' : 'Objective'}?</AlertDialogTitle>
          <AlertDialogClose />
        </AlertDialogHeader>
        <AlertDialogBody>
          <AlertDialogDescription>
            {helperText(
              `This permanently removes "${node?.title}" and its check-ins. Assigned agents will be notified. Use Archive instead if you want to preserve history.`,
              { why: 'consequence', about: 'OKR node' },
            )}
          </AlertDialogDescription>
        </AlertDialogBody>
        <AlertDialogFooter>
          <AlertDialogCancel variant="outline" size="sm">Cancel</AlertDialogCancel>
          <AlertDialogAction variant="danger" size="sm" disabled={deleting} onClick={handleDelete}>
            {deleting ? 'Deleting…' : 'Delete permanently'}
          </AlertDialogAction>
        </AlertDialogFooter>
      </AlertDialogContent>
    </AlertDialog>
  );
}
