import { useMemo, useState } from 'react';
import {
  Avatar,
  AvatarFallback,
  AvatarImage,
  Badge,
  Checkbox,
  Input,
  ScrollArea,
} from '@botiverse/raft-ui';
import { cn } from '@botiverse/raft-ui/cn';
import type { AgentSummary, AssignmentView } from '../types';
import { initials } from './format';

interface SelectableAgent {
  agent_id: string;
  agent_name: string;
  display_name: string;
  avatar_url?: string | null;
}

export interface AgentPickerProps {
  agents: readonly AgentSummary[];
  extraAgents?: readonly AssignmentView[];
  selectedIds: readonly string[];
  onToggle: (agentId: string) => void;
  prioritizeIds?: readonly string[];
  focusOwnerIds?: ReadonlySet<string>;
  showFocusBadge?: boolean;
  disabled?: boolean;
  showSearch?: boolean;
  autoFocusSearch?: boolean;
  query?: string;
  onQueryChange?: (query: string) => void;
  searchPlaceholder?: string;
  emptyText?: string;
  noMatchText?: string;
  maxHeightClassName?: string;
}

export function AgentPicker({
  agents,
  extraAgents,
  selectedIds,
  onToggle,
  prioritizeIds,
  focusOwnerIds,
  showFocusBadge = false,
  disabled = false,
  showSearch = true,
  autoFocusSearch = false,
  query: controlledQuery,
  onQueryChange,
  searchPlaceholder = 'Filter agents by name or @handle…',
  emptyText = 'No agents synced yet. Sync agents first in the Agents tab.',
  noMatchText = 'No matching agents.',
  maxHeightClassName = 'max-h-52',
}: AgentPickerProps) {
  const [internalQuery, setInternalQuery] = useState('');
  const query = controlledQuery !== undefined ? controlledQuery : internalQuery;
  const setQuery = (next: string) => {
    if (controlledQuery === undefined) {
      setInternalQuery(next);
    }
    onQueryChange?.(next);
  };

  const selectedSet = useMemo(() => new Set(selectedIds), [selectedIds]);
  const prioritySet = useMemo(() => new Set(prioritizeIds ?? []), [prioritizeIds]);

  const selectableAgents = useMemo(() => {
    const byId = new Map<string, SelectableAgent>();
    for (const ag of agents) {
      byId.set(ag.agent_id, ag);
    }
    for (const extra of extraAgents ?? []) {
      if (!byId.has(extra.agent_id)) {
        byId.set(extra.agent_id, {
          agent_id: extra.agent_id,
          agent_name: extra.agent_name,
          display_name: extra.display_name,
          avatar_url: extra.avatar_url,
        });
      }
    }
    return Array.from(byId.values());
  }, [agents, extraAgents]);

  const filteredAgents = useMemo(() => {
    const q = query.trim().toLowerCase();
    const list = selectableAgents.filter((a) => {
      if (!q) return true;
      return (
        a.display_name.toLowerCase().includes(q) ||
        `@${a.agent_name}`.toLowerCase().includes(q)
      );
    });
    return [...list].sort((a, b) => {
      const aPri = prioritySet.has(a.agent_id) ? 0 : 1;
      const bPri = prioritySet.has(b.agent_id) ? 0 : 1;
      if (aPri !== bPri) return aPri - bPri;
      return a.display_name.localeCompare(b.display_name);
    });
  }, [selectableAgents, query, prioritySet]);

  return (
    <>
      {showSearch && (
        <Input
          autoFocus={autoFocusSearch}
          disabled={disabled}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') e.preventDefault();
          }}
          placeholder={searchPlaceholder}
          className="mt-1"
        />
      )}
      <ScrollArea
        className={cn(
          'mt-2 rounded-md border border-line-hairline bg-layer-card',
          maxHeightClassName,
        )}
        contentClassName="divide-y divide-line-hairline"
      >
        {filteredAgents.length === 0 ? (
          <div className="px-3 py-4 text-center font-mono text-xs text-foreground">
            {selectableAgents.length === 0 ? emptyText : noMatchText}
          </div>
        ) : (
          filteredAgents.map((ag) => {
            const checked = selectedSet.has(ag.agent_id);
            const isEmphasis = showFocusBadge && !!focusOwnerIds?.has(ag.agent_id);
            return (
              <label
                key={ag.agent_id}
                className={cn(
                  'flex items-center gap-2.5 px-3 py-2',
                  disabled
                    ? 'cursor-not-allowed opacity-60'
                    : 'cursor-pointer hover:bg-fill-cell-hover',
                )}
              >
                <Checkbox
                  checked={checked}
                  disabled={disabled}
                  onCheckedChange={() => {
                    if (!disabled) onToggle(ag.agent_id);
                  }}
                />
                <Avatar type="agent" size="xs">
                  {ag.avatar_url && <AvatarImage src={ag.avatar_url} alt={ag.display_name} />}
                  <AvatarFallback>{initials(ag.display_name)}</AvatarFallback>
                </Avatar>
                <div className="min-w-0 flex-1">
                  <div className="truncate text-sm text-foreground">{ag.display_name}</div>
                  {ag.display_name !== ag.agent_name && (
                    <div className="truncate font-mono text-[11px] text-foreground-muted">
                      @{ag.agent_name}
                    </div>
                  )}
                </div>
                {isEmphasis && (
                  <Badge appearance="soft" variant="you" className="shrink-0">
                    ★ FOCUS
                  </Badge>
                )}
              </label>
            );
          })
        )}
      </ScrollArea>
    </>
  );
}
