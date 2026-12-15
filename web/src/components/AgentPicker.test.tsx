import { describe, expect, it, vi } from 'vitest';
import { screen, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { AgentPicker } from './AgentPicker';
import { makeAgent, makeAssignment } from '../test/fixtures';
import { renderWithProviders } from '../test/render';

describe('AgentPicker', () => {
  it('matches both display name and @handle queries and prevents Enter from submitting parent forms', async () => {
    const user = userEvent.setup();
    const geo = makeAgent({ agent_id: 'ag-geo', agent_name: 'geo-engineer', display_name: 'Geo Engineer' });
    const ncc = makeAgent({ agent_id: 'ag-ncc', agent_name: 'ncc-engineer', display_name: 'NCC Engineer' });
    const onSubmit = vi.fn((e: React.FormEvent) => e.preventDefault());

    renderWithProviders(
      <form onSubmit={onSubmit}>
        <AgentPicker
          agents={[geo, ncc]}
          selectedIds={[]}
          onToggle={vi.fn()}
        />
        <button type="submit">Submit</button>
      </form>,
    );

    const search = screen.getByPlaceholderText('Filter agents by name or @handle…');
    await user.type(search, '@geo-engineer{Enter}');

    expect(onSubmit).not.toHaveBeenCalled();
    expect(screen.getByText('Geo Engineer')).toBeInTheDocument();
    expect(screen.queryByText('NCC Engineer')).not.toBeInTheDocument();
  });

  it('sorts prioritized IDs first, includes unsynced extraAgents, scopes FOCUS badges, and locks when disabled', async () => {
    const user = userEvent.setup();
    const alpha = makeAgent({ agent_id: 'ag-a', agent_name: 'alpha', display_name: 'Alpha Agent' });
    const zebra = makeAgent({ agent_id: 'ag-z', agent_name: 'zebra', display_name: 'Zebra Agent' });
    const inactive = makeAssignment('obj-1', {
      agent_id: 'ag-old',
      agent_name: 'retired-bot',
      display_name: 'Retired Bot',
      avatar_url: null,
    });
    const onToggle = vi.fn();

    const { rerender } = renderWithProviders(
      <AgentPicker
        agents={[alpha, zebra]}
        extraAgents={[inactive]}
        selectedIds={['ag-z', 'ag-old']}
        prioritizeIds={['ag-z', 'ag-old']}
        focusOwnerIds={new Set(['ag-a'])}
        showFocusBadge
        onToggle={onToggle}
      />,
    );

    const labels = screen.getAllByRole('checkbox').map((cb) => cb.closest('label')!.textContent);
    expect(labels[0]).toContain('Retired Bot');
    expect(labels[1]).toContain('Zebra Agent');
    expect(labels[2]).toContain('Alpha Agent');

    const alphaLabel = screen.getByText('Alpha Agent').closest('label') as HTMLElement;
    const zebraLabel = screen.getByText('Zebra Agent').closest('label') as HTMLElement;
    expect(within(alphaLabel).getByText('★ FOCUS')).toBeInTheDocument();
    expect(within(zebraLabel).queryByText('★ FOCUS')).not.toBeInTheDocument();

    await user.click(alphaLabel);
    expect(onToggle).toHaveBeenCalledWith('ag-a');

    // Disabled state blocks toggles and disables search
    onToggle.mockClear();
    rerender(
      <AgentPicker
        agents={[alpha, zebra]}
        extraAgents={[inactive]}
        selectedIds={['ag-z', 'ag-old']}
        prioritizeIds={['ag-z', 'ag-old']}
        focusOwnerIds={new Set(['ag-a'])}
        showFocusBadge
        disabled
        onToggle={onToggle}
      />,
    );

    expect(screen.getByPlaceholderText('Filter agents by name or @handle…')).toBeDisabled();
    await user.click(screen.getByText('Alpha Agent'));
    expect(onToggle).not.toHaveBeenCalled();
  });
});
