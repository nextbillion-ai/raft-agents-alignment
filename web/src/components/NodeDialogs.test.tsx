import { describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from '../api';
import { AssignAgentsDialog, DeleteNodeAlert, NodeCreateDialog } from './NodeDialogs';
import { makeAgent, makeAssignment, makeNode } from '../test/fixtures';
import { renderWithProviders } from '../test/render';
import type { OKRNode } from '../types';

describe('NodeDialogs', () => {
  it('creates a Key Result with selected agents and highlights parent owners as FOCUS', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const parentObj = makeNode({
      id: 'obj-1',
      title: 'Ensure high quality CICD workflow',
      assignments: [makeAssignment('obj-1', geo)],
    });
    const createdKR = makeNode({
      id: 'kr-new',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Zero flaky tests',
    });

    const createSpy = vi.spyOn(api, 'createNode').mockResolvedValue(createdKR);
    const onSuccess = vi.fn();
    const onClose = vi.fn();

    renderWithProviders(
      <NodeCreateDialog
        target={{ mode: 'create', nodeType: 'kr', parentNode: parentObj }}
        agents={[geo, ncc]}
        onClose={onClose}
        onSuccess={onSuccess}
      />,
    );

    expect(screen.getByText('New Key Result')).toBeInTheDocument();
    const geoOption = screen.getByText('Geo Engineer').closest('label') as HTMLElement;
    const nccOption = screen.getByText('NCC Engineer').closest('label') as HTMLElement;
    expect(geoOption).not.toBeNull();
    expect(nccOption).not.toBeNull();
    expect(within(geoOption).getByText('★ FOCUS')).toBeInTheDocument();
    expect(within(nccOption).queryByText('★ FOCUS')).not.toBeInTheDocument();

    await user.type(screen.getByPlaceholderText('e.g. Unit test coverage reaches 100%'), 'Zero flaky tests');
    await user.click(screen.getByText('Geo Engineer'));
    await user.click(screen.getByRole('button', { name: 'Create' }));

    await waitFor(() => {
      expect(createSpy).toHaveBeenCalledWith({
        parent_id: 'obj-1',
        node_type: 'kr',
        title: 'Zero flaky tests',
        description: '',
        assignee_ids: ['ag-geo'],
      });
    });
    expect(onSuccess).toHaveBeenCalledWith(createdKR);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('deletes a node when confirmed in DeleteNodeAlert', async () => {
    const user = userEvent.setup();
    const targetNode = makeNode({ id: 'obj-del', title: 'Obsolete Objective' });
    const deleteSpy = vi.spyOn(api, 'deleteNode').mockResolvedValue({ deleted: 'obj-del' });
    const onDeleted = vi.fn();
    const onClose = vi.fn();

    renderWithProviders(
      <DeleteNodeAlert node={targetNode} onClose={onClose} onDeleted={onDeleted} />,
    );

    expect(screen.getByText('Delete this Objective?')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Delete permanently' }));

    await waitFor(() => {
      expect(deleteSpy).toHaveBeenCalledWith('obj-del');
    });
    expect(onDeleted).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it('AssignAgentsDialog filters by @handle, shows FOCUS for KR parent owners, locks controls while saving, and patches assignee_ids', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'CICD runs under 10 minutes',
      assignments: [makeAssignment('kr-1', geo)],
      parent_owner_ids: ['ag-geo'],
    });

    let resolveSave!: (node: OKRNode) => void;
    const onUpdateNode = vi.fn(
      () =>
        new Promise<OKRNode>((res) => {
          resolveSave = res;
        }),
    );
    const onSuccess = vi.fn();
    const onClose = vi.fn();

    renderWithProviders(
      <AssignAgentsDialog
        target={{ node: kr, parentOwnerIds: new Set(['ag-geo']) }}
        agents={[geo, ncc]}
        onUpdateNode={onUpdateNode}
        onClose={onClose}
        onSuccess={onSuccess}
      />,
    );

    expect(screen.getByText('Assign Agents')).toBeInTheDocument();
    expect(screen.getByText('CICD runs under 10 minutes')).toBeInTheDocument();
    expect(screen.getByText('Aligned Agents (1 selected)')).toBeInTheDocument();

    const saveBtn = screen.getByRole('button', { name: 'Save Assignments' });
    expect(saveBtn).toBeDisabled();

    const geoLabel = screen.getByText('Geo Engineer').closest('label') as HTMLElement;
    const nccLabel = screen.getByText('NCC Engineer').closest('label') as HTMLElement;
    expect(within(geoLabel).getByText('★ FOCUS')).toBeInTheDocument();
    expect(within(nccLabel).queryByText('★ FOCUS')).not.toBeInTheDocument();

    // Filter by @handle
    const searchInput = screen.getByPlaceholderText('Filter agents by name or @handle…');
    await user.type(searchInput, '@ncc');
    expect(screen.getByText('NCC Engineer')).toBeInTheDocument();
    expect(screen.queryByText('Geo Engineer')).not.toBeInTheDocument();

    // Select NCC -> becomes dirty; unselect -> disabled again; select -> save
    await user.click(screen.getByText('NCC Engineer'));
    expect(screen.getByText('Aligned Agents (2 selected)')).toBeInTheDocument();
    expect(saveBtn).toBeEnabled();

    await user.click(screen.getByText('NCC Engineer'));
    expect(saveBtn).toBeDisabled();

    await user.click(screen.getByText('NCC Engineer'));
    await user.click(saveBtn);

    expect(onUpdateNode).toHaveBeenCalledWith('kr-1', { assignee_ids: ['ag-geo', 'ag-ncc'] });
    // Controls locked while request is in flight
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled();
    expect(searchInput).toBeDisabled();
    expect(screen.getByRole('checkbox')).toHaveAttribute('aria-disabled', 'true');

    await act(async () => {
      resolveSave(
        makeNode({
          ...kr,
          assignments: [makeAssignment('kr-1', geo), makeAssignment('kr-1', ncc)],
        }),
      );
      await Promise.resolve();
    });

    expect(onClose).toHaveBeenCalledTimes(1);
    expect(onSuccess).not.toHaveBeenCalled();
  });

  it('AssignAgentsDialog stays open on error and falls back to api.updateNode when onUpdateNode is omitted', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const obj = makeNode({ id: 'obj-1', title: 'Platform Quality', assignments: [] });
    const updateSpy = vi
      .spyOn(api, 'updateNode')
      .mockRejectedValueOnce(new Error('Network error'))
      .mockResolvedValueOnce(makeNode({ ...obj, assignments: [makeAssignment('obj-1', geo)] }));
    const onSuccess = vi.fn();
    const onClose = vi.fn();

    renderWithProviders(
      <AssignAgentsDialog
        target={{ node: obj, parentOwnerIds: new Set(['ag-geo']) }}
        agents={[geo]}
        onClose={onClose}
        onSuccess={onSuccess}
      />,
    );

    // Objective dialog should not show FOCUS badge
    expect(screen.queryByText('★ FOCUS')).not.toBeInTheDocument();

    await user.click(screen.getByText('Geo Engineer'));
    await user.click(screen.getByRole('button', { name: 'Save Assignments' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledTimes(1);
    });
    expect(onClose).not.toHaveBeenCalled();
    expect(screen.getByRole('button', { name: 'Save Assignments' })).toBeEnabled();

    // Retry succeeds
    await user.click(screen.getByRole('button', { name: 'Save Assignments' }));
    await waitFor(() => {
      expect(onClose).toHaveBeenCalledTimes(1);
    });
    expect(onSuccess).toHaveBeenCalledTimes(1);
  });

  it('AssignAgentsDialog rebases local edits onto assignments refreshed while the dialog is open', async () => {
    const user = userEvent.setup();
    const alpha = makeAgent({ agent_id: 'ag-alpha', agent_name: 'alpha', display_name: 'Alpha Agent' });
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const initialKR = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Fast CI',
      assignments: [makeAssignment('kr-1', alpha)],
    });
    const refreshedKR = makeNode({
      ...initialKR,
      assignments: [makeAssignment('kr-1', alpha), makeAssignment('kr-1', geo)],
    });

    const onUpdateNode = vi.fn().mockResolvedValue(
      makeNode({
        ...refreshedKR,
        assignments: [makeAssignment('kr-1', geo), makeAssignment('kr-1', ncc)],
      }),
    );
    const onClose = vi.fn();

    const { rerender } = renderWithProviders(
      <AssignAgentsDialog
        target={{ openId: 1, node: initialKR, parentOwnerIds: new Set() }}
        agents={[alpha, geo, ncc]}
        onUpdateNode={onUpdateNode}
        onClose={onClose}
        onSuccess={vi.fn()}
      />,
    );

    // Editor removes Alpha and adds NCC
    await user.click(screen.getByText('Alpha Agent'));
    await user.click(screen.getByText('NCC Engineer'));
    expect(screen.getByText('Aligned Agents (1 selected)')).toBeInTheDocument();

    // While dialog is open, a tree refresh brings in a teammate's addition of Geo
    rerender(
      <AssignAgentsDialog
        target={{ openId: 1, node: refreshedKR, parentOwnerIds: new Set() }}
        agents={[alpha, geo, ncc]}
        onUpdateNode={onUpdateNode}
        onClose={onClose}
        onSuccess={vi.fn()}
      />,
    );

    // Rebased selection must include Geo (refreshed) + NCC (added) and keep Alpha removed
    expect(screen.getByText('Aligned Agents (2 selected)')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Save Assignments' }));
    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenCalledWith('kr-1', { assignee_ids: ['ag-geo', 'ag-ncc'] });
    });
    expect(onClose).toHaveBeenCalledTimes(1);
  });
});
