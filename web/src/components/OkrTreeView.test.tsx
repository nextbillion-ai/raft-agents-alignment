import { describe, expect, it, vi } from 'vitest';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from '../api';
import { OkrTreeView } from './OkrTreeView';
import { makeAgent, makeAssignment, makeCheckin, makeNode } from '../test/fixtures';
import { renderWithProviders } from '../test/render';

describe('OkrTreeView', () => {
  it('renders Objective/KR hierarchy, FOCUS badge, and filters by query and check-in text', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });

    const focusKR = makeNode({
      id: 'kr-focus',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'CICD workflow includes Linter and Unit Tests',
      assignments: [makeAssignment('kr-focus', geo)],
      parent_owner_ids: ['ag-geo'],
    });
    const regularKR = makeNode({
      id: 'kr-regular',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Complete within 10 minutes',
      assignments: [makeAssignment('kr-regular', ncc)],
      parent_owner_ids: ['ag-geo'],
      latest_checkins: [
        makeCheckin({
          id: 'chk-ncc',
          node_id: 'kr-regular',
          agent_id: 'ag-ncc',
          agent_name: 'ncc-engineer',
          display_name: 'NCC Engineer',
          content: 'Parallelized matrix shards to 7m40s.',
        }),
      ],
      checkin_count: 1,
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'Ensure high quality CICD workflow',
      assignments: [makeAssignment('obj-1', geo)],
      children: [focusKR, regularKR],
    });

    renderWithProviders(
      <OkrTreeView
        tree={[obj]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[geo, ncc]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={vi.fn()}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    expect(screen.getByText('Ensure high quality CICD workflow')).toBeInTheDocument();
    const focusKRRow = screen
      .getByText('CICD workflow includes Linter and Unit Tests')
      .closest('[role="button"]') as HTMLElement;
    const regularKRRow = screen
      .getByText('Complete within 10 minutes')
      .closest('[role="button"]') as HTMLElement;
    expect(focusKRRow).not.toBeNull();
    expect(regularKRRow).not.toBeNull();
    expect(within(focusKRRow).getByText('★ FOCUS')).toBeInTheDocument();
    expect(within(regularKRRow).queryByText('★ FOCUS')).not.toBeInTheDocument();

    const filterInput = screen.getByPlaceholderText('Filter OKRs or @agent…');
    await user.type(filterInput, 'matrix shards');

    expect(screen.getByText('Complete within 10 minutes')).toBeInTheDocument();
    expect(screen.queryByText('CICD workflow includes Linter and Unit Tests')).not.toBeInTheDocument();
  });

  it('opens quick-add dropdown on Objective row and invokes onOpenCreate', async () => {
    const user = userEvent.setup();
    const onOpenCreate = vi.fn();
    const obj = makeNode({ id: 'obj-1', title: 'Platform Quality' });

    renderWithProviders(
      <OkrTreeView
        tree={[obj]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={vi.fn()}
        createTarget={null}
        onOpenCreate={onOpenCreate}
        onChanged={vi.fn()}
      />,
    );

    await user.click(screen.getByRole('button', { name: 'Add or Assign' }));
    await user.click(await screen.findByRole('menuitem', { name: /Add Key Result/i }));

    expect(onOpenCreate).toHaveBeenCalledWith({
      mode: 'create',
      nodeType: 'kr',
      parentNode: obj,
    });
  });

  it('shows loading spinner and error recovery retry action', async () => {
    const user = userEvent.setup();
    const onRetry = vi.fn();
    const { rerender } = renderWithProviders(
      <OkrTreeView
        tree={[]}
        loading
        statusFilter="completed"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={vi.fn()}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    expect(screen.getByText('Loading OKRs…')).toBeInTheDocument();

    rerender(
      <OkrTreeView
        tree={[]}
        loading={false}
        error="HTTP 503"
        onRetry={onRetry}
        statusFilter="completed"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={vi.fn()}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    expect(screen.getByText('Failed to load OKRs')).toBeInTheDocument();
    await user.click(screen.getByRole('button', { name: 'Retry' }));
    expect(onRetry).toHaveBeenCalledTimes(1);
  });

  it('defaults NodeInspector to Check-ins when check-ins exist and Details when none exist', async () => {
    const user = userEvent.setup();
    const checkin = makeCheckin({
      id: 'chk-1',
      node_id: 'obj-with-ci',
      content: 'Latest progress update from agent.',
    });
    vi.spyOn(api, 'nodeCheckins').mockImplementation((id) =>
      Promise.resolve({ checkins: id === 'obj-with-ci' ? [checkin] : [] }),
    );
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const objNoCheckin = makeNode({ id: 'obj-empty', title: 'Fresh Objective' });
    const objWithCheckin = makeNode({
      id: 'obj-with-ci',
      title: 'Active Objective With Checkin',
      latest_checkin: checkin,
      latest_checkins: [checkin],
      checkin_count: 1,
    });
    const onSelect = vi.fn();

    const { rerender } = renderWithProviders(
      <OkrTreeView
        tree={[objNoCheckin, objWithCheckin]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={onSelect}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    // Selecting a node without check-ins opens the Details tab
    await user.click(screen.getByText('Fresh Objective'));
    expect(onSelect).toHaveBeenCalledWith('obj-empty');

    rerender(
      <OkrTreeView
        tree={[objNoCheckin, objWithCheckin]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId="obj-empty"
        onSelectNodeId={onSelect}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByDisplayValue('Fresh Objective')).toBeInTheDocument();
    });

    // Closing and selecting a node with check-ins opens the Check-ins tab
    rerender(
      <OkrTreeView
        tree={[objNoCheckin, objWithCheckin]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={onSelect}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    await user.click(screen.getByText('Active Objective With Checkin'));
    expect(onSelect).toHaveBeenCalledWith('obj-with-ci');

    rerender(
      <OkrTreeView
        tree={[objNoCheckin, objWithCheckin]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId="obj-with-ci"
        onSelectNodeId={onSelect}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    await waitFor(() => {
      expect(screen.getByRole('tab', { name: /Check-ins/i })).toHaveAttribute(
        'aria-selected',
        'true',
      );
    });
  });

  it('disables row status actions while a save is pending for that node', async () => {
    const user = userEvent.setup();
    const obj = makeNode({ id: 'obj-saving', title: 'Saving Objective' });
    const onUpdateNode = vi.fn();

    renderWithProviders(
      <OkrTreeView
        tree={[obj]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={vi.fn()}
        createTarget={null}
        onOpenCreate={vi.fn()}
        pendingSaveNodeIds={new Set(['obj-saving'])}
        onUpdateNode={onUpdateNode}
        onChanged={vi.fn()}
      />,
    );

    await user.click(screen.getByRole('button', { name: 'More actions' }));
    const assignItem = await screen.findByRole('menuitem', { name: 'Assign Agents' });
    const markCompleted = screen.getByRole('menuitem', { name: 'Mark Completed' });
    const archiveItem = screen.getByRole('menuitem', { name: 'Archive' });

    expect(assignItem).toHaveAttribute('aria-disabled', 'true');
    expect(markCompleted).toHaveAttribute('aria-disabled', 'true');
    expect(archiveItem).toHaveAttribute('aria-disabled', 'true');

    await user.click(markCompleted);
    expect(onUpdateNode).not.toHaveBeenCalled();
  });

  it('opens Assign Agents from Objective + dropdown and from KR + button with FOCUS badges (including Completed tab)', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      status: 'completed',
      title: 'Zero flaky builds',
      assignments: [],
      parent_owner_ids: ['ag-geo'],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'Platform Reliability',
      assignments: [makeAssignment('obj-1', geo)],
    });
    const onSelectNodeId = vi.fn();
    const onUpdateNode = vi.fn().mockResolvedValue(
      makeNode({ ...obj, assignments: [makeAssignment('obj-1', geo), makeAssignment('obj-1', ncc)] }),
    );

    const { rerender } = renderWithProviders(
      <OkrTreeView
        tree={[obj]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[geo, ncc]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={onSelectNodeId}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onUpdateNode={onUpdateNode}
        onChanged={vi.fn()}
      />,
    );

    // Objective + dropdown -> Assign Agents
    await user.click(screen.getByRole('button', { name: 'Add or Assign' }));
    await user.click(await screen.findByRole('menuitem', { name: 'Assign Agents' }));

    const dialog = await screen.findByRole('dialog', { name: 'Assign Agents' });
    expect(within(dialog).getByText('Platform Reliability')).toBeInTheDocument();
    await user.click(within(dialog).getByText('NCC Engineer'));
    await user.click(within(dialog).getByRole('button', { name: 'Save Assignments' }));

    await waitFor(() => {
      expect(onUpdateNode).toHaveBeenCalledWith('obj-1', { assignee_ids: ['ag-geo', 'ag-ncc'] });
    });
    expect(onSelectNodeId).not.toHaveBeenCalled();

    // Switch to Completed view where only KR is present (parent Objective filtered out) -> uses parent_owner_ids
    rerender(
      <OkrTreeView
        tree={[kr]}
        statusFilter="completed"
        onStatusFilterChange={vi.fn()}
        agents={[geo, ncc]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={onSelectNodeId}
        createTarget={null}
        onOpenCreate={vi.fn()}
        onUpdateNode={onUpdateNode}
        onChanged={vi.fn()}
      />,
    );

    const krPlusBtn = screen.getByRole('button', { name: 'Assign Agents' });
    krPlusBtn.focus();
    await user.keyboard('{Enter}');

    const krDialog = await screen.findByRole('dialog', { name: 'Assign Agents' });
    expect(within(krDialog).getByText('Zero flaky builds')).toBeInTheDocument();
    const geoLabel = within(krDialog).getByText('Geo Engineer').closest('label') as HTMLElement;
    expect(within(geoLabel).getByText('★ FOCUS')).toBeInTheDocument();
    expect(onSelectNodeId).not.toHaveBeenCalled();

    // Pressing Escape closes the dialog and restores focus to the KR + trigger button
    await user.keyboard('{Escape}');
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Assign Agents' })).not.toBeInTheDocument();
    });
    await waitFor(() => {
      expect(krPlusBtn).toHaveFocus();
    });
  });

  it('disables KR + Assign Agents button while a save is pending for that KR', () => {
    const kr = makeNode({ id: 'kr-saving', parent_id: 'obj-1', node_type: 'kr', title: 'Saving KR' });

    renderWithProviders(
      <OkrTreeView
        tree={[kr]}
        statusFilter="active"
        onStatusFilterChange={vi.fn()}
        agents={[]}
        canEdit
        selectedNodeId={null}
        onSelectNodeId={vi.fn()}
        createTarget={null}
        onOpenCreate={vi.fn()}
        pendingSaveNodeIds={new Set(['kr-saving'])}
        onUpdateNode={vi.fn()}
        onChanged={vi.fn()}
      />,
    );

    expect(screen.getByRole('button', { name: 'Assign Agents' })).toBeDisabled();
  });
});
