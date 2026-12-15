import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from '../api';
import { DeleteNodeAlert, NodeCreateDialog } from './NodeDialogs';
import { makeAgent, makeAssignment, makeNode } from '../test/fixtures';
import { renderWithProviders } from '../test/render';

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
});
