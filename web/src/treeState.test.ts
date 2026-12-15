import { describe, expect, it } from 'vitest';
import { makeAgent, makeAssignment, makeNode } from './test/fixtures';
import { patchNodeInTree, sameIDSet } from './treeState';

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

  it('compares ID sets ignoring order and duplicates', () => {
    expect(sameIDSet(['a', 'b'], ['b', 'a'])).toBe(true);
    expect(sameIDSet(['a', 'a'], ['a'])).toBe(true);
    expect(sameIDSet(['a', 'b'], ['a'])).toBe(false);
  });
});
