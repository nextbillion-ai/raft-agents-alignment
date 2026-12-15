import { describe, expect, it, vi } from 'vitest';
import { act, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { api } from './api';
import App from './App';
import { makeDashboard, makeNode, makePrincipal, makeSettings } from './test/fixtures';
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
});
