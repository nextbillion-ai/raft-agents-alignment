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
  Badge,
  Button,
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
  Textarea,
  helperText,
  toast,
} from '@botiverse/raft-ui';
import { api } from '../api';
import { rebaseIDSet, sameIDSet } from '../treeState';
import type { AgentSummary, NodeType, OKRNode } from '../types';
import { AgentPicker } from './AgentPicker';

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
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (target) {
      setTitle('');
      setDescription('');
      setAssigneeIds([]);
    }
  }, [target]);

  const parentOwnerIds = useMemo(
    () => new Set((target?.parentNode?.assignments ?? []).map((a) => a.agent_id)),
    [target?.parentNode?.assignments],
  );

  if (!target) return null;

  const isInsertParent = target.mode === 'insert-parent';

  const toggleAgent = (id: string) => {
    if (submitting) return;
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
                <AgentPicker
                  key={`${target.mode}:${target.nodeType}:${target.parentNode?.id ?? 'root'}`}
                  agents={agents}
                  selectedIds={assigneeIds}
                  onToggle={toggleAgent}
                  focusOwnerIds={parentOwnerIds}
                  showFocusBadge={target.nodeType === 'kr'}
                  disabled={submitting}
                  maxHeightClassName="max-h-44"
                />
              </Field>
            )}
          </DialogBody>

          <DialogFooter>
            <DialogClose render={<Button type="button" variant="outline" size="sm">Cancel</Button>} />
            <Button type="submit" variant="primary" size="sm" loading={submitting} disabled={!title.trim()}>
              {isInsertParent ? 'Insert Parent' : 'Create'}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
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

export interface AssignDialogTarget {
  openId?: number;
  node: OKRNode;
  parentOwnerIds: ReadonlySet<string>;
  triggerEl?: HTMLElement | null;
}

interface AssignAgentsDialogProps {
  target: AssignDialogTarget | null;
  agents: AgentSummary[];
  saving?: boolean;
  onUpdateNode?: (id: string, payload: Record<string, unknown>) => Promise<OKRNode>;
  onClose: () => void;
  onSuccess: () => void;
}

function dedupeAssignmentIds(node: OKRNode): string[] {
  const seen = new Set<string>();
  const ids: string[] = [];
  for (const a of node.assignments ?? []) {
    if (!seen.has(a.agent_id)) {
      seen.add(a.agent_id);
      ids.push(a.agent_id);
    }
  }
  return ids;
}

export function AssignAgentsDialog({
  target,
  agents,
  saving = false,
  onUpdateNode,
  onClose,
  onSuccess,
}: AssignAgentsDialogProps) {
  const [prevTarget, setPrevTarget] = useState<AssignDialogTarget | null>(target);
  const [activeTarget, setActiveTarget] = useState<AssignDialogTarget | null>(target);
  const [openSeq, setOpenSeq] = useState(0);
  const [prevServerIds, setPrevServerIds] = useState<string[]>(() =>
    target ? dedupeAssignmentIds(target.node) : [],
  );
  const [prioritizeIds, setPrioritizeIds] = useState<string[]>(() =>
    target ? dedupeAssignmentIds(target.node) : [],
  );
  const [assigneeIds, setAssigneeIds] = useState<string[]>(() =>
    target ? dedupeAssignmentIds(target.node) : [],
  );
  const [localSubmitting, setLocalSubmitting] = useState(false);

  const returnFocusRef = useRef<HTMLElement | null>(null);
  const submittingRef = useRef(false);
  const mountedRef = useRef(true);

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  useEffect(() => {
    if (target) {
      returnFocusRef.current = target.triggerEl ?? null;
    }
  }, [target]);

  if (target !== prevTarget) {
    setPrevTarget(target);
    if (target) {
      const nextServerIds = dedupeAssignmentIds(target.node);
      const isNewSession =
        !prevTarget ||
        target.node.id !== prevTarget.node.id ||
        (target.openId !== undefined && target.openId !== prevTarget.openId);
      setActiveTarget(target);
      setPrevServerIds(nextServerIds);
      if (isNewSession) {
        setOpenSeq((s) => s + 1);
        setPrioritizeIds(nextServerIds);
        setAssigneeIds(nextServerIds);
      } else {
        setAssigneeIds(rebaseIDSet(assigneeIds, prevServerIds, nextServerIds));
      }
    }
  }

  const displayTarget = target ?? activeTarget;
  const serverIds = useMemo(
    () => (displayTarget ? dedupeAssignmentIds(displayTarget.node) : []),
    [displayTarget],
  );
  const isDirty = useMemo(() => !sameIDSet(assigneeIds, serverIds), [assigneeIds, serverIds]);
  const submitting = localSubmitting || saving;

  const toggleAgent = (id: string) => {
    if (submitting) return;
    setAssigneeIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!target || submitting || submittingRef.current || !isDirty) return;
    const node = target.node;
    submittingRef.current = true;
    setLocalSubmitting(true);
    try {
      if (onUpdateNode) {
        await onUpdateNode(node.id, { assignee_ids: assigneeIds });
      } else {
        await api.updateNode(node.id, { assignee_ids: assigneeIds });
        onSuccess();
      }
      toast.success(`Updated aligned agents for "${node.title}"`);
      if (mountedRef.current) {
        onClose();
      }
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to update assignments');
    } finally {
      submittingRef.current = false;
      if (mountedRef.current) {
        setLocalSubmitting(false);
      }
    }
  };

  const node = displayTarget?.node;
  const isKR = node?.node_type === 'kr';

  return (
    <Dialog
      open={!!target}
      onOpenChange={(open) => {
        if (!open && !submitting) onClose();
      }}
    >
      <DialogContent
        size="md"
        finalFocus={() => (returnFocusRef.current?.isConnected ? returnFocusRef.current : undefined)}
      >
        {node && (
          <form onSubmit={handleSubmit} className="flex min-h-0 flex-1 flex-col">
            <DialogHeader>
              <DialogTitle>Assign Agents</DialogTitle>
              <DialogClose disabled={submitting} />
            </DialogHeader>

            <DialogBody className="space-y-4">
              <div className="flex items-center gap-2 rounded-md border border-line-hairline bg-layer-card px-3 py-2">
                <Badge
                  appearance="outline"
                  variant="information"
                  className="min-w-7 shrink-0 justify-center"
                >
                  {isKR ? 'KR' : 'O'}
                </Badge>
                <span className="truncate text-sm font-medium text-foreground" title={node.title}>
                  {node.title}
                </span>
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
                <AgentPicker
                  key={`${node.id}:${openSeq}`}
                  agents={agents}
                  extraAgents={node.assignments}
                  selectedIds={assigneeIds}
                  prioritizeIds={prioritizeIds}
                  onToggle={toggleAgent}
                  focusOwnerIds={displayTarget.parentOwnerIds}
                  showFocusBadge={isKR}
                  disabled={submitting}
                  autoFocusSearch
                  maxHeightClassName="max-h-64"
                />
              </Field>
            </DialogBody>

            <DialogFooter>
              <DialogClose
                disabled={submitting}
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
                disabled={!isDirty || submitting}
              >
                Save Assignments
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
