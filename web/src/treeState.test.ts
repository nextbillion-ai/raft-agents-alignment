import { describe, expect, it } from 'vitest';
import { makeAgent, makeAssignment, makeNode } from './test/fixtures';
import { patchNodeInTree, rebaseIDSet, sameIDSet } from './treeState';

describe('treeState', () => {
  it('replaces cleared nullable and slice fields without reviving stale values and preserves children', () => {
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Child KR',
      parent_owner_ids: ['ag-geo'],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'Parent Objective',
      effective_until: '2026-12-31',
      drive_interval_hours: 24,
      assignments: [makeAssignment('obj-1', geo)],
      children: [kr],
    });

    const clearedServerNode = makeNode({
      id: 'obj-1',
      title: 'Parent Objective',
      effective_until: null,
      drive_interval_hours: null,
      assignments: [],
      parent_owner_ids: [],
    });

    const next = patchNodeInTree([obj], clearedServerNode);
    expect(next).toHaveLength(1);
    expect(next[0].effective_until).toBeNull();
    expect(next[0].drive_interval_hours).toBeNull();
    expect(next[0].assignments).toEqual([]);
    expect(next[0].children).toHaveLength(1);
    expect(next[0].children?.[0].parent_owner_ids).toEqual([]);
  });

  it('propagates sorted parent_owner_ids to direct children when parent assignments change', () => {
    const agB = makeAgent({ agent_id: 'ag-b', agent_name: 'b', display_name: 'B' });
    const agA = makeAgent({ agent_id: 'ag-a', agent_name: 'a', display_name: 'A' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Child KR',
      parent_owner_ids: [],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'Parent Objective',
      assignments: [],
      children: [kr],
    });

    const updatedObj = makeNode({
      id: 'obj-1',
      title: 'Parent Objective',
      assignments: [makeAssignment('obj-1', agB), makeAssignment('obj-1', agA)],
    });

    const next = patchNodeInTree([obj], updatedObj);
    expect(next[0].children?.[0].parent_owner_ids).toEqual(['ag-a', 'ag-b']);
  });

  it('moves a reparented KR under its new parent Objective', () => {
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo', display_name: 'Geo' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-a',
      node_type: 'kr',
      title: 'Movable KR',
      parent_owner_ids: ['ag-geo'],
    });
    const objA = makeNode({
      id: 'obj-a',
      title: 'Objective A',
      assignments: [makeAssignment('obj-a', geo)],
      children: [kr],
    });
    const objB = makeNode({
      id: 'obj-b',
      title: 'Objective B',
      assignments: [],
      children: [],
    });

    const movedKR = makeNode({
      ...kr,
      parent_id: 'obj-b',
      parent_owner_ids: [],
    });

    const next = patchNodeInTree([objA, objB], movedKR, 'active');
    expect(next).toHaveLength(2);
    expect(next[0].id).toBe('obj-a');
    expect(next[0].children).toBeUndefined();
    expect(next[1].id).toBe('obj-b');
    expect(next[1].children?.map((c) => c.id)).toEqual(['kr-1']);
    expect(next[1].children?.[0].parent_owner_ids).toEqual([]);
  });

  it('filters out nodes that leave the displayed status filter and promotes matching children', () => {
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo', display_name: 'Geo' });
    const activeKR = makeNode({
      id: 'kr-active',
      parent_id: 'obj-1',
      node_type: 'kr',
      status: 'active',
      title: 'Still Active KR',
      parent_owner_ids: ['ag-geo'],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'Objective To Complete',
      status: 'active',
      assignments: [makeAssignment('obj-1', geo)],
      children: [activeKR],
    });

    const completedObj = makeNode({
      ...obj,
      status: 'completed',
      children: undefined,
    });

    const next = patchNodeInTree([obj], completedObj, 'active');
    expect(next).toHaveLength(1);
    expect(next[0].id).toBe('kr-active');
    expect(next[0].parent_owner_ids).toEqual(['ag-geo']);
  });

  it('compares ID sets ignoring order and duplicates', () => {
    expect(sameIDSet(['a', 'b'], ['b', 'a'])).toBe(true);
    expect(sameIDSet(['a', 'a'], ['a'])).toBe(true);
    expect(sameIDSet(['a', 'b'], ['a'])).toBe(false);
  });

  it('rebases local additions and removals onto a newer server ID list', () => {
    // Clean draft adopts server additions & removals
    expect(rebaseIDSet(['a'], ['a'], ['a', 'b'])).toEqual(['a', 'b']);
    expect(rebaseIDSet(['a', 'b'], ['a', 'b'], ['b'])).toEqual(['b']);
    // Local addition + server addition preserves both
    expect(rebaseIDSet(['a', 'c'], ['a'], ['a', 'b'])).toEqual(['a', 'b', 'c']);
    // Local removal + server addition preserves server addition while keeping local removal
    expect(rebaseIDSet([], ['a'], ['a', 'b'])).toEqual(['b']);
    // Local addition + server removal of untouched ID preserves both
    expect(rebaseIDSet(['a', 'c'], ['a'], ['b'])).toEqual(['b', 'c']);
    // Overlapping local and server additions stay deduplicated
    expect(rebaseIDSet(['a', 'b'], ['a'], ['a', 'b'])).toEqual(['a', 'b']);
  });
});
