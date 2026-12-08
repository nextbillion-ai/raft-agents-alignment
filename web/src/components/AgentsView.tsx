import { useMemo, useState } from 'react';
import {
  Avatar,
  AvatarFallback,
  AvatarImage,
  Badge,
  Button,
  EmptyState,
  EmptyStateContent,
  EmptyStateDescription,
  EmptyStateTitle,
  Input,
  PanelScrollViewport,
  Switch,
  SwitchThumb,
  helperText,
  toast,
} from '@botiverse/raft-ui';
import { BellRing } from 'lucide-react';
import { api } from '../api';
import type { AgentSummary } from '../types';
import { formatExactTime, formatRelativeTime, initials } from './format';

interface AgentsViewProps {
  agents: AgentSummary[];
  canEdit: boolean;
  globalDailyDriveEnabled: boolean;
  onChanged: () => void;
}

export function AgentsView({
  agents,
  canEdit,
  globalDailyDriveEnabled,
  onChanged,
}: AgentsViewProps) {
  const [filter, setFilter] = useState<'all' | 'assigned'>('all');
  const [search, setSearch] = useState('');
  const [nudgingId, setNudgingId] = useState<string | null>(null);
  const [togglingId, setTogglingId] = useState<string | null>(null);

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return agents.filter((a) => {
      if (filter === 'assigned' && a.active_objectives + a.active_krs === 0) return false;
      if (!q) return true;
      return (
        a.display_name.toLowerCase().includes(q) || a.agent_name.toLowerCase().includes(q)
      );
    });
  }, [agents, filter, search]);

  const handleTogglePilot = async (ag: AgentSummary, checked: boolean) => {
    if (!canEdit) return;
    setTogglingId(ag.agent_id);
    try {
      await api.toggleAgentDrive(ag.agent_id, checked);
      toast.success(
        `${checked ? 'Enabled' : 'Disabled'} periodic check-in for @${ag.agent_name}`,
      );
      onChanged();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Update failed');
    } finally {
      setTogglingId(null);
    }
  };

  const handleNudge = async (ag: AgentSummary) => {
    setNudgingId(ag.agent_id);
    try {
      await api.nudgeAgent(ag.agent_id);
      toast.success(`Sent check-in reminder to @${ag.agent_name}`);
      onChanged();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to send reminder');
    } finally {
      setNudgingId(null);
    }
  };

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-line-hairline px-4 py-2.5">
        <div className="flex items-center gap-1">
          <Button
            type="button"
            size="xs"
            variant={filter === 'all' ? 'default' : 'ghost'}
            onClick={() => setFilter('all')}
          >
            All ({agents.length})
          </Button>
          <Button
            type="button"
            size="xs"
            variant={filter === 'assigned' ? 'default' : 'ghost'}
            onClick={() => setFilter('assigned')}
          >
            Assigned ({agents.filter((a) => a.active_objectives + a.active_krs > 0).length})
          </Button>
        </div>
        <div className="w-60">
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search agents…"
            className="h-8 text-xs"
          />
        </div>
      </div>

      <PanelScrollViewport className="min-h-0 flex-1">
        {filtered.length === 0 ? (
          <div className="p-8">
            <EmptyState>
              <EmptyStateContent>
                <EmptyStateTitle>No agents in directory</EmptyStateTitle>
                <EmptyStateDescription>
                  {helperText(
                    'Click "Sync from Raft" in the header to import all active agents from this Raft server.',
                    { why: 'recovery', about: 'agent directory' },
                  )}
                </EmptyStateDescription>
              </EmptyStateContent>
            </EmptyState>
          </div>
        ) : (
          <div className="divide-y divide-line-hairline">
            {filtered.map((ag) => {
              const totalAssigned = ag.active_objectives + ag.active_krs;
              const periodicActive = globalDailyDriveEnabled || ag.daily_drive_enabled;
              return (
                <div
                  key={ag.agent_id}
                  className="flex flex-wrap items-center justify-between gap-4 px-5 py-3 hover:bg-fill-cell-hover"
                >
                  <div className="flex min-w-0 items-center gap-3">
                    <Avatar type="agent" size="sm">
                      {ag.avatar_url && <AvatarImage src={ag.avatar_url} alt={ag.display_name} />}
                      <AvatarFallback>{initials(ag.display_name)}</AvatarFallback>
                    </Avatar>
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-sm font-semibold text-foreground">
                          {ag.display_name}
                        </span>
                        <span className="truncate font-mono text-xs text-foreground">
                          @{ag.agent_name}
                        </span>
                        {ag.overdue_checkin && (
                          <Badge appearance="soft" variant="warning">
                            Overdue
                          </Badge>
                        )}
                      </div>
                      <div className="mt-0.5 flex flex-wrap items-center gap-3 font-mono text-xs text-foreground">
                        <span>
                          {ag.active_objectives} O · {ag.active_krs} KR
                        </span>
                        <span title={formatExactTime(ag.last_driven_at)}>
                          Last notified: {formatRelativeTime(ag.last_driven_at)}
                        </span>
                        <span title={formatExactTime(ag.last_checkin_at)}>
                          Last check-in: {formatRelativeTime(ag.last_checkin_at)}
                        </span>
                      </div>
                    </div>
                  </div>

                  <div className="flex items-center gap-4">
                    <label className="flex items-center gap-2 text-xs text-foreground">
                      <span className="font-mono">Periodic</span>
                      <Switch
                        disabled={!canEdit || globalDailyDriveEnabled || togglingId === ag.agent_id}
                        checked={periodicActive}
                        onCheckedChange={(checked) => handleTogglePilot(ag, checked)}
                      >
                        <SwitchThumb />
                      </Switch>
                    </label>

                    {canEdit && (
                      <Button
                        type="button"
                        size="xs"
                        variant="outline"
                        disabled={totalAssigned === 0}
                        loading={nudgingId === ag.agent_id}
                        onClick={() => handleNudge(ag)}
                      >
                        <BellRing className="size-3.5" />
                        Remind
                      </Button>
                    )}
                  </div>
                </div>
              );
            })}
          </div>
        )}
      </PanelScrollViewport>
    </div>
  );
}
