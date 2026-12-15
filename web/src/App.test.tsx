import { describe, expect, it, vi } from 'vitest';
import { act, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from './api';
import App from './App';
import { makeAgent, makeAssignment, makeDashboard, makeNode, makePrincipal, makeSettings } from './test/fixtures';
import { renderWithProviders } from './test/render';
import type { OKRNode } from './types';

function createDeferred<T>() {
  let resolve!: (value: T) => void;
  let reject!: (reason?: unknown) => void;
  const promise = new Promise<T>((res, rej) => {
    resolve = res;
    reject = rej;
  });
  return { promise, resolve, reject };
}

describe('App status filter switching', () => {
  it('aborts stale tree requests when switching status tabs rapidly', async () => {
    const user = userEvent.setup();
    const activeNode = makeNode({ id: 'obj-active', title: 'Active Objective', status: 'active' });
    const completedNode = makeNode({ id: 'obj-completed', title: 'Completed Objective', status: 'completed' });
    const archivedNode = makeNode({ id: 'obj-archived', title: 'Archived Objective', status: 'archived' });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [activeNode] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });

    const completedDeferred = createDeferred<{ tree: OKRNode[] }>();
    let completedSignal: AbortSignal | undefined;

    vi.spyOn(api, 'tree').mockImplementation((status = 'active', signal?: AbortSignal) => {
      if (status === 'active') return Promise.resolve({ tree: [activeNode] });
      if (status === 'completed') {
        completedSignal = signal;
        return completedDeferred.promise;
      }
      if (status === 'archived') return Promise.resolve({ tree: [archivedNode] });
      return Promise.resolve({ tree: [] });
    });

    renderWithProviders(<App />);

    expect(await screen.findByText('Active Objective')).toBeInTheDocument();

    // Switch to Completed (pending) -> immediately switch to Archived
    await user.click(screen.getByRole('button', { name: 'Completed' }));
    expect(screen.getByText('Loading OKRs…')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Archived' }));
    expect(completedSignal?.aborted).toBe(true);
    expect(await screen.findByText('Archived Objective')).toBeInTheDocument();

    // Late resolution of the aborted Completed request must NOT overwrite Archived view
    await act(async () => {
      completedDeferred.resolve({ tree: [completedNode] });
      await Promise.resolve();
    });
    expect(screen.getByText('Archived Objective')).toBeInTheDocument();
    expect(screen.queryByText('Completed Objective')).not.toBeInTheDocument();
  });

  it('shows recovery error state and reloads when Retry is clicked after a failed status switch', async () => {
    const user = userEvent.setup();
    const activeNode = makeNode({ id: 'obj-active', title: 'Active Objective', status: 'active' });
    const completedNode = makeNode({ id: 'obj-completed', title: 'Completed Objective', status: 'completed' });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [activeNode] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });

    let completedAttempts = 0;
    vi.spyOn(api, 'tree').mockImplementation((status = 'active') => {
      if (status === 'active') return Promise.resolve({ tree: [activeNode] });
      if (status === 'completed') {
        completedAttempts++;
        if (completedAttempts === 1) {
          return Promise.reject(new Error('HTTP 503'));
        }
        return Promise.resolve({ tree: [completedNode] });
      }
      return Promise.resolve({ tree: [] });
    });

    renderWithProviders(<App />);

    expect(await screen.findByText('Active Objective')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Completed' }));
    expect(await screen.findByText('Failed to load OKRs')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Retry' }));
    expect(await screen.findByText('Completed Objective')).toBeInTheDocument();
  });

  it('isolates form state across node switches and keeps pending saves locked per node', async () => {
    const user = userEvent.setup();
    const objA = makeNode({ id: 'obj-a', title: 'Objective A', description: 'Desc A' });
    const objB = makeNode({ id: 'obj-b', title: 'Objective B', description: 'Desc B' });

    let currentObjA = objA;
    let currentObjB = objB;
    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockImplementation(() =>
      Promise.resolve(makeDashboard({ tree: [currentObjA, currentObjB] })),
    );
    vi.spyOn(api, 'tree').mockImplementation(() =>
      Promise.resolve({ tree: [currentObjA, currentObjB] }),
    );
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    const saveADeferred = createDeferred<OKRNode>();
    const saveBDeferred = createDeferred<OKRNode>();
    const updateSpy = vi.spyOn(api, 'updateNode').mockImplementation((id) => {
      if (id === 'obj-a') return saveADeferred.promise;
      return saveBDeferred.promise;
    });

    renderWithProviders(<App />);
    expect(await screen.findByText('Objective A')).toBeInTheDocument();

    // Edit and start saving Objective A
    await user.click(screen.getByText('Objective A'));
    const titleA = await screen.findByDisplayValue('Objective A');
    await user.clear(titleA);
    await user.type(titleA, 'Objective A Saved');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    expect(updateSpy).toHaveBeenCalledWith('obj-a', { title: 'Objective A Saved' });

    // Switch to Objective B while A is pending, start saving B too
    await user.click(screen.getByText('Objective B'));
    const titleB = await screen.findByDisplayValue('Objective B');
    await user.clear(titleB);
    await user.type(titleB, 'Objective B Saved');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    expect(updateSpy).toHaveBeenCalledWith('obj-b', { title: 'Objective B Saved' });

    // Resolve A while viewing B -> B's form must stay intact!
    await act(async () => {
      currentObjA = makeNode({ ...objA, title: 'Objective A Saved' });
      saveADeferred.resolve(currentObjA);
      await Promise.resolve();
    });
    expect(screen.getByDisplayValue('Objective B Saved')).toBeInTheDocument();

    // Switch back to A -> reflects saved title immediately, while B remains locked when revisited
    await user.click(await screen.findByText('Objective A Saved'));
    expect(await screen.findByDisplayValue('Objective A Saved')).toBeInTheDocument();

    await user.click(screen.getByText('Objective B'));
    const descB = await screen.findByDisplayValue('Desc B');
    await user.type(descB, ' extra');
    // Even with a dirty edit, B stays locked while its prior save is still pending
    const saveBBtn = screen.getByRole('button', { name: /Save changes/i });
    expect(saveBBtn).toHaveAttribute('data-loading', 'true');
    await user.click(saveBBtn);
    expect(updateSpy).toHaveBeenCalledTimes(2);

    await act(async () => {
      currentObjB = makeNode({ ...objB, title: 'Objective B Saved' });
      saveBDeferred.resolve(currentObjB);
      await Promise.resolve();
    });
  });

  it('keeps cleared check-in interval empty across immediate follow-up edits before tree refresh returns', async () => {
    const user = userEvent.setup();
    const obj = makeNode({
      id: 'obj-1',
      title: 'CICD Objective',
      description: 'Initial desc',
      drive_interval_hours: 24,
    });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [obj] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    let treeCall = 0;
    const delayedRefresh = createDeferred<{ tree: OKRNode[] }>();
    vi.spyOn(api, 'tree').mockImplementation(() => {
      treeCall++;
      if (treeCall === 1) return Promise.resolve({ tree: [obj] });
      return delayedRefresh.promise;
    });

    const clearedNode = makeNode({ ...obj, drive_interval_hours: null });
    const updateSpy = vi
      .spyOn(api, 'updateNode')
      .mockResolvedValueOnce(clearedNode)
      .mockResolvedValueOnce(makeNode({ ...clearedNode, description: 'New desc' }));

    renderWithProviders(<App />);
    await user.click(await screen.findByText('CICD Objective'));

    const intervalInput = await screen.findByDisplayValue('24');
    await user.clear(intervalInput);
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(1, 'obj-1', { clear_drive_interval: true });
    });

    // Before the delayed GET /api/tree returns, edit description and save again
    const descInput = screen.getByDisplayValue('Initial desc');
    await user.clear(descInput);
    await user.type(descInput, 'New desc');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(2, 'obj-1', { description: 'New desc' });
    });
  });

  it('preserves FOCUS badge on Completed tab when active parent Objective is filtered out', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const activeObj = makeNode({ id: 'obj-1', title: 'Active Parent', assignments: [makeAssignment('obj-1', geo)] });
    const completedKR = makeNode({
      id: 'kr-done',
      parent_id: 'obj-1',
      node_type: 'kr',
      status: 'completed',
      title: 'Completed Focus KR',
      assignments: [makeAssignment('kr-done', geo)],
      parent_owner_ids: ['ag-geo'],
    });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [activeObj], agents: [geo] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'tree').mockImplementation((status = 'active') =>
      Promise.resolve({ tree: status === 'completed' ? [completedKR] : [activeObj] }),
    );

    renderWithProviders(<App />);
    expect(await screen.findByText('Active Parent')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: 'Completed' }));
    const krRow = (await screen.findByText('Completed Focus KR')).closest('[role="button"]') as HTMLElement;
    expect(within(krRow).getByText('★ FOCUS')).toBeInTheDocument();
  });

  it('adopts a teammate rename returned by the follow-up tree refresh right after a title PATCH', async () => {
    const user = userEvent.setup();
    const initialObj = makeNode({ id: 'obj-1', title: 'Original Title', description: 'Old desc' });
    const savedByMe = makeNode({ ...initialObj, title: 'My Saved Title' });
    const renamedByTeammate = makeNode({ ...initialObj, title: 'Teammate Newer Title' });

    let treeCalls = 0;
    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [initialObj] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });
    vi.spyOn(api, 'tree').mockImplementation(() => {
      treeCalls++;
      if (treeCalls === 1) return Promise.resolve({ tree: [initialObj] });
      return Promise.resolve({ tree: [renamedByTeammate] });
    });

    const updateSpy = vi
      .spyOn(api, 'updateNode')
      .mockResolvedValueOnce(savedByMe)
      .mockResolvedValueOnce(makeNode({ ...renamedByTeammate, description: 'New desc' }));

    renderWithProviders(<App />);
    await user.click(await screen.findByText('Original Title'));

    const titleInput = await screen.findByDisplayValue('Original Title');
    await user.clear(titleInput);
    await user.type(titleInput, 'My Saved Title');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(screen.getByDisplayValue('Teammate Newer Title')).toBeInTheDocument();
    });

    const descInput = screen.getByDisplayValue('Old desc');
    await user.clear(descInput);
    await user.type(descInput, 'New desc');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(2, 'obj-1', { description: 'New desc' });
    });
  });

  it('reflects quick-assigned agents on immediate reopen before delayed tree refresh and preserves unsaved inspector drafts on another node', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Keep build under 10m',
      assignments: [],
      parent_owner_ids: ['ag-geo'],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'CICD Reliability',
      assignments: [makeAssignment('obj-1', geo)],
      children: [kr],
    });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [obj], agents: [geo, ncc] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    let treeCalls = 0;
    const delayedRefresh = createDeferred<{ tree: OKRNode[] }>();
    vi.spyOn(api, 'tree').mockImplementation(() => {
      treeCalls++;
      if (treeCalls === 1) return Promise.resolve({ tree: [obj] });
      return delayedRefresh.promise;
    });

    const krWithGeo = makeNode({ ...kr, assignments: [makeAssignment('kr-1', geo)] });
    const krWithBoth = makeNode({
      ...kr,
      assignments: [makeAssignment('kr-1', geo), makeAssignment('kr-1', ncc)],
    });
    const updateSpy = vi
      .spyOn(api, 'updateNode')
      .mockResolvedValueOnce(krWithGeo)
      .mockResolvedValueOnce(krWithBoth);

    renderWithProviders(<App />);
    expect(await screen.findByText('CICD Reliability')).toBeInTheDocument();

    // Open Objective Details inspector and type an unsaved title draft
    await user.click(screen.getByText('CICD Reliability'));
    const objTitleInput = await screen.findByDisplayValue('CICD Reliability');
    await user.clear(objTitleInput);
    await user.type(objTitleInput, 'CICD Reliability Draft');

    // Quick-assign Geo to child KR via KR + button
    await user.click(screen.getByRole('button', { name: 'Assign Agents' }));
    const dialog1 = await screen.findByRole('dialog', { name: 'Assign Agents' });
    await user.click(within(dialog1).getByText('Geo Engineer'));
    await user.click(within(dialog1).getByRole('button', { name: 'Save Assignments' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(1, 'kr-1', { assignee_ids: ['ag-geo'] });
    });
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Assign Agents' })).not.toBeInTheDocument();
    });

    // Unsaved Objective title in inspector must remain intact
    expect(screen.getByDisplayValue('CICD Reliability Draft')).toBeInTheDocument();

    // Immediately reopen Assign Agents before delayed GET /api/tree resolves: Geo must already be checked
    await user.click(screen.getByRole('button', { name: 'Assign Agents' }));
    const dialog2 = await screen.findByRole('dialog', { name: 'Assign Agents' });
    expect(within(dialog2).getByText('Aligned Agents (1 selected)')).toBeInTheDocument();

    await user.click(within(dialog2).getByText('NCC Engineer'));
    await user.click(within(dialog2).getByRole('button', { name: 'Save Assignments' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(2, 'kr-1', { assignee_ids: ['ag-geo', 'ag-ncc'] });
    });
    expect(screen.getByDisplayValue('CICD Reliability Draft')).toBeInTheDocument();
  });

  it('preserves same-node quick assignment when saving an unsaved Details assignee draft', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Zero flaky CI',
      assignments: [],
      parent_owner_ids: [],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'CICD Reliability',
      assignments: [],
      children: [kr],
    });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [obj], agents: [geo, ncc] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    let currentKR = kr;
    vi.spyOn(api, 'tree').mockImplementation(() =>
      Promise.resolve({ tree: [makeNode({ ...obj, children: [currentKR] })] }),
    );

    const krWithNcc = makeNode({ ...kr, assignments: [makeAssignment('kr-1', ncc)] });
    const krWithNccAndGeo = makeNode({
      ...kr,
      assignments: [makeAssignment('kr-1', ncc), makeAssignment('kr-1', geo)],
    });

    const updateSpy = vi.spyOn(api, 'updateNode').mockImplementation(async (_id, payload) => {
      const ids = (payload.assignee_ids as string[]) ?? [];
      currentKR = ids.length === 1 ? krWithNcc : krWithNccAndGeo;
      return currentKR;
    });

    renderWithProviders(<App />);
    expect(await screen.findByText('Zero flaky CI')).toBeInTheDocument();

    // 1. Open KR Details inspector and check Geo (unsaved draft)
    await user.click(screen.getByText('Zero flaky CI'));
    await screen.findByDisplayValue('Zero flaky CI');
    await user.click(screen.getByText('Geo Engineer'));

    // 2. Use Quick Assign Agents on the SAME KR row to add NCC and save
    await user.click(screen.getByRole('button', { name: 'Assign Agents' }));
    const dialog = await screen.findByRole('dialog', { name: 'Assign Agents' });
    await user.click(within(dialog).getByText('NCC Engineer'));
    await user.click(within(dialog).getByRole('button', { name: 'Save Assignments' }));

    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(1, 'kr-1', { assignee_ids: ['ag-ncc'] });
    });
    await waitFor(() => {
      expect(screen.queryByRole('dialog', { name: 'Assign Agents' })).not.toBeInTheDocument();
    });

    // 3. Click Save changes in Details -> must preserve NCC from quick assign AND Geo from draft
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(2, 'kr-1', { assignee_ids: ['ag-ncc', 'ag-geo'] });
    });
  });

  it('reconciles teammate assignments arriving from an in-flight tree refresh while Assign Agents is open', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const kr = makeNode({
      id: 'kr-1',
      parent_id: 'obj-1',
      node_type: 'kr',
      title: 'Fast builds',
      assignments: [],
      parent_owner_ids: [],
    });
    const obj = makeNode({
      id: 'obj-1',
      title: 'CICD Reliability',
      assignments: [],
      children: [kr],
    });

    vi.spyOn(api, 'me').mockResolvedValue({ principal: makePrincipal(), can_edit: true });
    vi.spyOn(api, 'dashboard').mockResolvedValue(makeDashboard({ tree: [obj], agents: [geo, ncc] }));
    vi.spyOn(api, 'settings').mockResolvedValue(makeSettings());
    vi.spyOn(api, 'dispatchLogs').mockResolvedValue({ logs: [] });
    vi.spyOn(api, 'pendingNotifications').mockResolvedValue({
      pending_agents: 0,
      pending_changes: 0,
      seconds_remaining: 0,
    });
    vi.spyOn(api, 'nodeCheckins').mockResolvedValue({ checkins: [] });
    vi.spyOn(api, 'nodeEvents').mockResolvedValue({ events: [], dispatches: [], pending: [] });

    let treeCalls = 0;
    const inflightRefresh = createDeferred<{ tree: OKRNode[] }>();
    vi.spyOn(api, 'tree').mockImplementation(() => {
      treeCalls++;
      if (treeCalls === 1) return Promise.resolve({ tree: [obj] });
      if (treeCalls === 2) return inflightRefresh.promise;
      return Promise.resolve({
        tree: [
          makeNode({
            ...obj,
            title: 'CICD Reliability v2',
            children: [
              makeNode({
                ...kr,
                assignments: [makeAssignment('kr-1', geo), makeAssignment('kr-1', ncc)],
              }),
            ],
          }),
        ],
      });
    });

    const updatedObj = makeNode({ ...obj, title: 'CICD Reliability v2', children: undefined });
    const krWithBoth = makeNode({
      ...kr,
      assignments: [makeAssignment('kr-1', geo), makeAssignment('kr-1', ncc)],
    });
    const updateSpy = vi
      .spyOn(api, 'updateNode')
      .mockResolvedValueOnce(updatedObj)
      .mockResolvedValueOnce(krWithBoth);

    renderWithProviders(<App />);
    expect(await screen.findByText('CICD Reliability')).toBeInTheDocument();

    // Save Objective title to start an in-flight GET /api/tree refresh (treeCalls === 2)
    await user.click(screen.getByText('CICD Reliability'));
    const titleInput = await screen.findByDisplayValue('CICD Reliability');
    await user.clear(titleInput);
    await user.type(titleInput, 'CICD Reliability v2');
    await user.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => {
      expect(updateSpy).toHaveBeenCalledTimes(1);
    });

    // While that GET /api/tree refresh is still in-flight, open Assign Agents on the KR and check NCC
    await user.click(screen.getByRole('button', { name: 'Assign Agents' }));
    const dialog = await screen.findByRole('dialog', { name: 'Assign Agents' });
    await user.click(within(dialog).getByText('NCC Engineer'));
    expect(within(dialog).getByText('Aligned Agents (1 selected)')).toBeInTheDocument();

    // In-flight refresh resolves bringing in a teammate's assignment of Geo on kr-1
    await act(async () => {
      inflightRefresh.resolve({
        tree: [
          makeNode({
            ...obj,
            title: 'CICD Reliability v2',
            children: [makeNode({ ...kr, assignments: [makeAssignment('kr-1', geo)] })],
          }),
        ],
      });
      await Promise.resolve();
    });

    // Dialog must now show both Geo (from refresh) and NCC (local selection)
    expect(within(dialog).getByText('Aligned Agents (2 selected)')).toBeInTheDocument();

    await user.click(within(dialog).getByRole('button', { name: 'Save Assignments' }));
    await waitFor(() => {
      expect(updateSpy).toHaveBeenNthCalledWith(2, 'kr-1', { assignee_ids: ['ag-geo', 'ag-ncc'] });
    });
  });
});
