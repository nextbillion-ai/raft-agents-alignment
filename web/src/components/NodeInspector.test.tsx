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
});
