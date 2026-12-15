import type { OKRNode } from './types';

function compareNodes(a: OKRNode, b: OKRNode): number {
  const typeA = a.node_type === 'objective' ? 0 : 1;
  const typeB = b.node_type === 'objective' ? 0 : 1;
  if (typeA !== typeB) return typeA - typeB;
  if (a.sort_order !== b.sort_order) return a.sort_order - b.sort_order;
  return a.created_at.localeCompare(b.created_at);
}

function flatten(nodes: OKRNode[]): OKRNode[] {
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

/**
 * Applies an updated node returned by PATCH /api/nodes/:id into the currently
 * displayed tree, matching server GetHumanTree semantics:
 * - Relies on the explicit HumanOKRNode contract (null/[]/0) so cleared fields
 *   are never resurrected from stale state.
 * - Filters out nodes whose status no longer matches `statusFilter` and promotes
 *   any remaining matching children to roots.
 * - Moves subtrees under their new parent (or to root) when `parent_id` changes
 *   and keeps `parent_owner_ids` in sync for direct children.
 */
export function patchNodeInTree(
  nodes: OKRNode[],
  updated: OKRNode,
  statusFilter = 'all',
): OKRNode[] {
  const updatedOwnerIds = Array.from(new Set(updated.assignments.map((a) => a.agent_id))).sort();
  const matchesFilter = statusFilter === 'all' || updated.status === statusFilter;

  const flat = flatten(nodes);
  const nextFlat: OKRNode[] = [];
  for (const n of flat) {
    if (n.id === updated.id) {
      if (!matchesFilter) {
        continue;
      }
      nextFlat.push({ ...updated, children: undefined });
      continue;
    }
    const base: OKRNode = { ...n, children: undefined };
    if (base.parent_id === updated.id) {
      base.parent_owner_ids = updatedOwnerIds;
    }
    nextFlat.push(base);
  }

  const byID = new Map<string, OKRNode>();
  for (const n of nextFlat) {
    byID.set(n.id, n);
  }

  const roots: OKRNode[] = [];
  for (const n of nextFlat) {
    if (n.parent_id) {
      const parent = byID.get(n.parent_id);
      if (parent) {
        if (!parent.children) {
          parent.children = [];
        }
        parent.children.push(n);
        continue;
      }
    }
    roots.push(n);
  }

  const sortRec = (list: OKRNode[]) => {
    list.sort(compareNodes);
    for (const n of list) {
      if (n.children && n.children.length > 0) {
        sortRec(n.children);
      }
    }
  };
  sortRec(roots);
  return roots;
}

export function sameIDSet(a: readonly string[], b: readonly string[]): boolean {
  const setA = new Set(a);
  const setB = new Set(b);
  if (setA.size !== setB.size) return false;
  for (const id of setA) {
    if (!setB.has(id)) return false;
  }
  return true;
}

/**
 * Rebases local checkbox edits (`curr` relative to `prev`) onto a newer server
 * ID list (`next`), preserving additions (`curr \ prev`) and removals
 * (`prev \ curr`) without overwriting concurrent server-side changes in `next`.
 */
export function rebaseIDSet(
  curr: readonly string[],
  prev: readonly string[],
  next: readonly string[],
): string[] {
  const currSet = new Set(curr);
  const prevSet = new Set(prev);
  const removed = new Set<string>();
  for (const id of prevSet) {
    if (!currSet.has(id)) {
      removed.add(id);
    }
  }

  const out: string[] = [];
  const seen = new Set<string>();
  for (const id of next) {
    if (!removed.has(id) && !seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  }
  for (const id of curr) {
    if (!prevSet.has(id) && !seen.has(id)) {
      seen.add(id);
      out.push(id);
    }
  }
  return out;
}
