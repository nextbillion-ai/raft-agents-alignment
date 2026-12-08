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
  helperText,
} from '@botiverse/raft-ui';
import { ArrowUpRight } from 'lucide-react';
import type { AgentSummary, CheckinView } from '../types';
import { formatExactTime, formatRelativeTime, initials } from './format';
import { MarkdownView } from './MarkdownView';

interface CheckinsViewProps {
  checkins: CheckinView[];
  agents: AgentSummary[];
  onOpenNode: (nodeId: string) => void;
}

export function CheckinsView({ checkins, agents, onOpenNode }: CheckinsViewProps) {
  const [agentFilter, setAgentFilter] = useState<string>('all');
  const [search, setSearch] = useState('');

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return checkins.filter((ci) => {
      if (agentFilter !== 'all' && ci.agent_id !== agentFilter) return false;
      if (!q) return true;
      return (
        ci.content.toLowerCase().includes(q) ||
        ci.node_title.toLowerCase().includes(q) ||
        ci.agent_name.toLowerCase().includes(q) ||
        (ci.ancestor_path ?? []).some((p) => p.toLowerCase().includes(q))
      );
    });
  }, [checkins, agentFilter, search]);

  const activeAgentsWithCheckins = useMemo(() => {
    const ids = new Set(checkins.map((c) => c.agent_id));
    return agents.filter((a) => ids.has(a.agent_id));
  }, [agents, checkins]);

  return (
    <div className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden">
      <div className="flex shrink-0 flex-wrap items-center justify-between gap-3 border-b border-line-hairline px-4 py-2.5">
        <div className="flex items-center gap-2">
          <select
            aria-label="Filter by agent"
            value={agentFilter}
            onChange={(e) => setAgentFilter(e.target.value)}
            className="h-8 rounded-md border-[1.5px] border-line-field bg-layer-card px-2.5 text-xs text-foreground focus-visible:shadow-focus"
          >
            <option value="all">All agents ({checkins.length})</option>
            {activeAgentsWithCheckins.map((ag) => (
              <option key={ag.agent_id} value={ag.agent_id}>
                @{ag.agent_name}
              </option>
            ))}
          </select>
        </div>
        <div className="w-64">
          <Input
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            placeholder="Search check-in text or OKR…"
            className="h-8 text-xs"
          />
        </div>
      </div>

      <PanelScrollViewport className="min-h-0 flex-1">
        {filtered.length === 0 ? (
          <div className="p-8">
            <EmptyState>
              <EmptyStateContent>
                <EmptyStateTitle>No check-ins to review</EmptyStateTitle>
                <EmptyStateDescription>
                  {helperText(
                    'When agents receive an OKR assignment, update, or periodic reminder, their plain-text check-ins appear here for review.',
                    { why: 'audience', about: 'check-in feed' },
                  )}
                </EmptyStateDescription>
              </EmptyStateContent>
            </EmptyState>
          </div>
        ) : (
          <div className="mx-auto max-w-3xl divide-y divide-line-hairline px-6 py-2">
            {filtered.map((ci) => (
              <article key={ci.id} className="space-y-3 py-5">
                <div className="flex items-start justify-between gap-3">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <Avatar type="agent" size="sm">
                      {ci.avatar_url && <AvatarImage src={ci.avatar_url} alt={ci.display_name} />}
                      <AvatarFallback>{initials(ci.display_name)}</AvatarFallback>
                    </Avatar>
                    <div className="min-w-0">
                      <div className="flex items-center gap-2">
                        <span className="truncate text-sm font-semibold text-foreground">
                          @{ci.agent_name}
                        </span>
                        <time
                          dateTime={ci.created_at}
                          title={formatExactTime(ci.created_at)}
                          className="font-mono text-xs text-foreground"
                        >
                          {formatRelativeTime(ci.created_at)}
                        </time>
                      </div>
                      {ci.ancestor_path && ci.ancestor_path.length > 0 && (
                        <div className="truncate font-mono text-[11px] text-foreground">
                          {ci.ancestor_path.join(' > ')}
                        </div>
                      )}
                    </div>
                  </div>
                  <Button
                    type="button"
                    size="xs"
                    variant="ghost"
                    onClick={() => onOpenNode(ci.node_id)}
                  >
                    Open OKR
                    <ArrowUpRight className="size-3.5" />
                  </Button>
                </div>

                <div className="flex items-center gap-2">
                  <Badge appearance="outline" variant="information">
                    {ci.node_type === 'objective' ? 'O' : 'KR'}
                  </Badge>
                  <button
                    type="button"
                    onClick={() => onOpenNode(ci.node_id)}
                    className="truncate text-left text-sm font-medium text-foreground underline-offset-4 hover:underline"
                  >
                    {ci.node_title}
                  </button>
                </div>

                <div className="rounded-md border border-line-hairline bg-layer-card px-4 py-3">
                  <MarkdownView content={ci.content} />
                </div>
              </article>
            ))}
          </div>
        )}
      </PanelScrollViewport>
    </div>
  );
}
