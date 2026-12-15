import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from '../api';
import { NodeInspector } from './NodeInspector';
import { makeAgent, makeAssignment, makeNode } from '../test/fixtures';
import { renderWithProviders } from '../test/render';

describe('NodeInspector', () => {
  it('submits only dirty fields and disables Save when unchanged', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const node = makeNode({
      id: 'obj-1',
      title: 'Platform Reliability',
      description: 'Original description',
      effective_until: '2026-12-31',
      drive_interval_hours: 24,
    });
    const onUpdateNode = vi.fn().mockResolvedValue(
      makeNode({
        ...node,
        description: 'Updated description',
      }),
    );

    renderWithProviders(
      <NodeInspector
        node={node}
        allNodesFlat={[node]}
        agents={[]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    const saveBtn = screen.getByRole('button', { name: 'Save changes' });
    expect(saveBtn).toBeDisabled();

    const descInput = screen.getByDisplayValue('Original description');
    await user.clear(descInput);
    await user.type(descInput, 'Updated description');

    expect(saveBtn).toBeEnabled();
    await user.click(saveBtn);

    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenCalledWith('obj-1', {
        description: 'Updated description',
      });
    });
  });

  it('preserves unsaved title edits on same-node refresh while syncing clean assignments', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const node = makeNode({ id: 'obj-1', title: 'Initial Title', assignments: [] });

    const { rerender } = renderWithProviders(
      <NodeInspector
        node={node}
        allNodesFlat={[node]}
        agents={[geo]}
        canEdit
        activeTab="details"
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    const titleInput = screen.getByDisplayValue('Initial Title');
    await user.clear(titleInput);
    await user.type(titleInput, 'Unsaved Title Draft');

    const refreshedNode = makeNode({
      ...node,
      assignments: [makeAssignment('obj-1', geo)],
      updated_at: '2026-12-15T08:00:00Z',
    });

    rerender(
      <NodeInspector
        node={refreshedNode}
        allNodesFlat={[refreshedNode]}
        agents={[geo]}
        canEdit
        activeTab="details"
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    expect(screen.getByDisplayValue('Unsaved Title Draft')).toBeInTheDocument();
    expect(screen.getByText('Aligned Agents (1)')).toBeInTheDocument();
  });

  it('adopts a server rename when local title only has a trailing space so description save does not revert it', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const node = makeNode({ id: 'obj-1', title: 'Original Title', description: 'Old desc' });
    const onUpdateNode = vi
      .fn()
      .mockResolvedValue(makeNode({ ...node, title: 'Renamed By Teammate', description: 'New desc' }));

    const { rerender } = renderWithProviders(
      <NodeInspector
        node={node}
        allNodesFlat={[node]}
        agents={[]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    // Add only a trailing space to title (normalized value equals server title)
    const titleInput = screen.getByDisplayValue('Original Title');
    await user.type(titleInput, ' ');

    const renamedNode = makeNode({ ...node, title: 'Renamed By Teammate' });
    rerender(
      <NodeInspector
        node={renamedNode}
        allNodesFlat={[renamedNode]}
        agents={[]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    expect(screen.getByDisplayValue('Renamed By Teammate')).toBeInTheDocument();

    const descInput = screen.getByDisplayValue('Old desc');
    await user.clear(descInput);
    await user.type(descInput, 'New desc');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenCalledWith('obj-1', { description: 'New desc' });
    });
  });

  it('adopts a teammate rename arriving in the same render after a title PATCH commits', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const initialNode = makeNode({ id: 'obj-1', title: 'Initial', description: 'Old desc' });
    const savedByMe = makeNode({ ...initialNode, title: 'Saved By Me' });
    const renamedByTeammate = makeNode({ ...initialNode, title: 'Renamed By Teammate' });

    let rerenderInspector!: (nextNode: typeof initialNode) => void;
    const onUpdateNode = vi.fn().mockImplementation(async (_id, payload) => {
      if (payload.title) {
        // Simulate follow-up GET with teammate's newer title landing before React renders savedByMe
        rerenderInspector(renamedByTeammate);
        return savedByMe;
      }
      return makeNode({ ...renamedByTeammate, description: String(payload.description ?? '') });
    });

    const { rerender } = renderWithProviders(
      <NodeInspector
        node={initialNode}
        allNodesFlat={[initialNode]}
        agents={[]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );
    rerenderInspector = (nextNode) =>
      rerender(
        <NodeInspector
          node={nextNode}
          allNodesFlat={[nextNode]}
          agents={[]}
          canEdit
          activeTab="details"
          onUpdateNode={onUpdateNode}
          onClose={vi.fn()}
          onUpdated={vi.fn()}
          onOpenCreate={vi.fn()}
          onRequestDelete={vi.fn()}
        />,
      );

    const titleInput = screen.getByDisplayValue('Initial');
    await user.clear(titleInput);
    await user.type(titleInput, 'Saved By Me');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(screen.getByDisplayValue('Renamed By Teammate')).toBeInTheDocument();
    });

    const descInput = screen.getByDisplayValue('Old desc');
    await user.clear(descInput);
    await user.type(descInput, 'Fresh desc');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenNthCalledWith(2, 'obj-1', { description: 'Fresh desc' });
    });
  });

  it('normalizes stored descriptions with trailing whitespace so title saves do not overwrite teammate descriptions', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const node = makeNode({ id: 'obj-1', title: 'Initial Title', description: 'Stored desc\n' });
    const onUpdateNode = vi
      .fn()
      .mockResolvedValue(makeNode({ ...node, title: 'Updated Title', description: 'Teammate desc' }));

    const { rerender } = renderWithProviders(
      <NodeInspector
        node={node}
        allNodesFlat={[node]}
        agents={[]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    const refreshed = makeNode({ ...node, description: 'Teammate desc' });
    rerender(
      <NodeInspector
        node={refreshed}
        allNodesFlat={[refreshed]}
        agents={[]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    expect(screen.getByDisplayValue('Teammate desc')).toBeInTheDocument();

    const titleInput = screen.getByDisplayValue('Initial Title');
    await user.clear(titleInput);
    await user.type(titleInput, 'Updated Title');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenCalledWith('obj-1', { title: 'Updated Title' });
    });
  });

  it('shows FOCUS badge for a KR whose parent Objective is filtered out using parent_owner_ids', () => {
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const completedKR = makeNode({
      id: 'kr-done',
      parent_id: 'obj-active-hidden',
      node_type: 'kr',
      status: 'completed',
      title: 'Completed Focus KR',
      assignments: [makeAssignment('kr-done', geo)],
      parent_owner_ids: ['ag-geo'],
    });

    renderWithProviders(
      <NodeInspector
        node={completedKR}
        allNodesFlat={[completedKR]}
        agents={[geo, ncc]}
        canEdit
        activeTab="details"
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    const geoRow = screen.getByText('Geo Engineer').closest('label') as HTMLElement;
    const nccRow = screen.getByText('NCC Engineer').closest('label') as HTMLElement;
    expect(within(geoRow).getByText('★ FOCUS')).toBeInTheDocument();
    expect(within(nccRow).queryByText('★ FOCUS')).not.toBeInTheDocument();
  });

  it('preserves agent filter across Inspector tabs and refreshes prioritized agents after saving', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const alpha = makeAgent({ agent_id: 'ag-a', agent_name: 'alpha', display_name: 'Alpha Agent' });
    const zebra = makeAgent({ agent_id: 'ag-z', agent_name: 'zebra', display_name: 'Zebra Agent' });
    const initialNode = makeNode({
      id: 'obj-1',
      title: 'Quality Objective',
      assignments: [makeAssignment('obj-1', zebra)],
    });

    const { rerender } = renderWithProviders(
      <NodeInspector
        node={initialNode}
        allNodesFlat={[initialNode]}
        agents={[alpha, zebra]}
        canEdit
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    // Switch to Details, type a filter, switch to Check-ins and back -> filter survives
    await user.click(screen.getByRole('tab', { name: /Details/i }));
    const search = screen.getByPlaceholderText('Filter agents by name or @handle…');
    await user.type(search, '@zebra');
    expect(screen.queryByText('Alpha Agent')).not.toBeInTheDocument();

    await user.click(screen.getByRole('tab', { name: /Check-ins/i }));
    await user.click(screen.getByRole('tab', { name: /Details/i }));
    expect(screen.getByDisplayValue('@zebra')).toBeInTheDocument();
    expect(screen.queryByText('Alpha Agent')).not.toBeInTheDocument();

    // Clear filter: initially Zebra (saved assignee) is pinned above Alpha
    await user.clear(screen.getByDisplayValue('@zebra'));
    const beforeLabels = screen.getAllByRole('checkbox').map((cb) => cb.closest('label')!.textContent);
    expect(beforeLabels[0]).toContain('Zebra Agent');

    // After replacing Zebra with Alpha and saving, Alpha is pinned above Zebra
    const updatedNode = makeNode({
      ...initialNode,
      assignments: [makeAssignment('obj-1', alpha)],
    });
    rerender(
      <NodeInspector
        node={updatedNode}
        allNodesFlat={[updatedNode]}
        agents={[alpha, zebra]}
        canEdit
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    const afterLabels = screen.getAllByRole('checkbox').map((cb) => cb.closest('label')!.textContent);
    expect(afterLabels[0]).toContain('Alpha Agent');
    expect(afterLabels[1]).toContain('Zebra Agent');
  });

  it('rebases unsaved Details assignee edits onto assignments saved concurrently on the same node', async () => {
    const user = userEvent.setup();
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const alpha = makeAgent({ agent_id: 'ag-alpha', agent_name: 'alpha', display_name: 'Alpha Agent' });
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const initialNode = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Concurrent KR',
      assignments: [makeAssignment('kr-1', alpha)],
    });
    const afterQuickAssign = makeNode({
      ...initialNode,
      assignments: [makeAssignment('kr-1', alpha), makeAssignment('kr-1', ncc)],
    });
    const onUpdateNode = vi.fn().mockResolvedValue(
      makeNode({
        ...afterQuickAssign,
        assignments: [makeAssignment('kr-1', ncc), makeAssignment('kr-1', geo)],
      }),
    );

    const { rerender } = renderWithProviders(
      <NodeInspector
        node={initialNode}
        allNodesFlat={[initialNode]}
        agents={[alpha, geo, ncc]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    // Editor removes Alpha and adds Geo in Details (unsaved)
    await user.click(screen.getByText('Alpha Agent'));
    await user.click(screen.getByText('Geo Engineer'));

    // Quick Assign on the same node adds NCC and updates node prop
    rerender(
      <NodeInspector
        node={afterQuickAssign}
        allNodesFlat={[afterQuickAssign]}
        agents={[alpha, geo, ncc]}
        canEdit
        activeTab="details"
        onUpdateNode={onUpdateNode}
        onClose={vi.fn()}
        onUpdated={vi.fn()}
        onOpenCreate={vi.fn()}
        onRequestDelete={vi.fn()}
      />,
    );

    // Saving Details must keep NCC from quick assign + Geo from draft, while keeping Alpha removed
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenCalledWith('kr-1', { assignee_ids: ['ag-ncc', 'ag-geo'] });
    });
  });
});
