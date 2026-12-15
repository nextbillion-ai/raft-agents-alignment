import type { OKRNode } from './types';

/**
 * Applies an updated node returned by PATCH /api/nodes/:id into the current tree
 * while preserving existing child subtrees and propagating updated owner IDs to
 * direct children. Relies on the explicit HumanOKRNode contract (nullable fields
 * serialize as null and collections as []) so cleared fields are never resurrected.
 */
export function patchNodeInTree(nodes: OKRNode[], updated: OKRNode): OKRNode[] {
  const updatedOwnerIds = Array.from(new Set(updated.assignments.map((a) => a.agent_id))).sort();
  return nodes.map((n) => {
    const nextChildren = n.children ? patchNodeInTree(n.children, updated) : undefined;
    if (n.id === updated.id) {
      return {
        ...updated,
        ...(nextChildren !== undefined
          ? {
              children: nextChildren.map((c) =>
                c.parent_id === updated.id ? { ...c, parent_owner_ids: updatedOwnerIds } : c,
              ),
            }
          : {}),
      };
    }
    const nextNode =
      n.parent_id === updated.id ? { ...n, parent_owner_ids: updatedOwnerIds } : n;
    if (nextChildren !== n.children) {
      return { ...nextNode, children: nextChildren };
    }
    return nextNode;
  });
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
