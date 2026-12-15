import { useCallback, useEffect, useRef, useState } from 'react';
import {
  Avatar,
  AvatarFallback,
  AvatarImage,
  Badge,
  Banner,
  BannerAction,
  BannerDescription,
  BannerTitle,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Panel,
  PanelActions,
  PanelHeader,
  PanelHeaderContent,
  PanelHeading,
  SidebarBody,
  SidebarContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarHeaderTitle,
  SidebarItem,
  SidebarItemCount,
  SidebarItemIcon,
  SidebarItemTitle,
  SidebarRoot,
  Spinner,
  helperText,
  toast,
  useTheme,
} from '@botiverse/raft-ui';
import {
  Bot,
  Clock,
  FolderTree,
  LogOut,
  MessageSquareText,
  Moon,
  RefreshCw,
  Settings,
  Sun,
} from 'lucide-react';
import { APP_NAME, api, isAbortError } from './api';
import { patchNodeInTree } from './treeState';
import { AgentsView } from './components/AgentsView';
import { CheckinsView } from './components/CheckinsView';
import { initials } from './components/format';
import type { CreateDialogTarget } from './components/NodeDialogs';
import { OkrTreeView } from './components/OkrTreeView';
import { SettingsView } from './components/SettingsView';
import type {
  AgentSummary,
  AppSettings,
  DashboardResponse,
  DispatchLog,
  OKRNode,
  PendingNotifications,
  Principal,
} from './types';

type NavTab = 'tree' | 'checkins' | 'agents' | 'settings';

export default function App() {
  const { resolvedMode, setMode } = useTheme();

  const [loading, setLoading] = useState(true);
  const [principal, setPrincipal] = useState<Principal | null>(null);
  const [canEdit, setCanEdit] = useState(false);

  const [tab, setTab] = useState<NavTab>('tree');
  const [statusFilter, setStatusFilter] = useState<string>('active');
  const [treeLoading, setTreeLoading] = useState(false);
  const [treeError, setTreeError] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  const [createTarget, setCreateTarget] = useState<CreateDialogTarget | null>(null);

  const [dashboard, setDashboard] = useState<DashboardResponse | null>(null);
  const [tree, setTree] = useState<OKRNode[]>([]);
  const [agents, setAgents] = useState<AgentSummary[]>([]);
  const [settings, setSettings] = useState<AppSettings | null>(null);
  const [logs, setLogs] = useState<DispatchLog[]>([]);
  const [pending, setPending] = useState<PendingNotifications>({
    pending_agents: 0,
    pending_changes: 0,
    seconds_remaining: 0,
  });
  const [syncingAgents, setSyncingAgents] = useState(false);
  const [flushing, setFlushing] = useState(false);
  const [pendingSaveNodeIds, setPendingSaveNodeIds] = useState<ReadonlySet<string>>(
    () => new Set(),
  );
  const pendingSaveNodeIdsRef = useRef<Set<string>>(new Set());

  const statusFilterRef = useRef(statusFilter);
  statusFilterRef.current = statusFilter;
  const treeErrorRef = useRef(treeError);
  treeErrorRef.current = treeError;
  const treeLoadedStatusRef = useRef<string | null>(null);
  const treeAbortRef = useRef<AbortController | null>(null);
  const treeRequestSeqRef = useRef(0);

  const fetchTree = useCallback(
    async (
      treeStatus: string,
      options?: { showLoading?: boolean; parentSignal?: AbortSignal },
    ) => {
      const parentSignal = options?.parentSignal;
      if (parentSignal?.aborted) return;

      treeAbortRef.current?.abort();
      const controller = new AbortController();
      treeAbortRef.current = controller;
      const seq = ++treeRequestSeqRef.current;

      const onParentAbort = () => controller.abort();
      parentSignal?.addEventListener('abort', onParentAbort, { once: true });

      if (options?.showLoading) {
        setTreeError(null);
        setTreeLoading(true);
      }

      try {
        const treeRes = await api.tree(treeStatus, controller.signal);
        if (controller.signal.aborted || treeRequestSeqRef.current !== seq) return;
        treeLoadedStatusRef.current = treeStatus;
        setTree(treeRes.tree ?? []);
        setTreeError(null);
        setTreeLoading(false);
      } catch (err) {
        if (isAbortError(err) || controller.signal.aborted || treeRequestSeqRef.current !== seq) {
          return;
        }
        if (err instanceof Error && err.message === 'UNAUTHORIZED') {
          setPrincipal(null);
        } else {
          const message = err instanceof Error ? err.message : 'Failed to load OKRs';
          if (treeLoadedStatusRef.current !== treeStatus) {
            setTree([]);
            setTreeError(message);
          }
          toast.error(message);
        }
        setTreeLoading(false);
      } finally {
        parentSignal?.removeEventListener('abort', onParentAbort);
      }
    },
    [],
  );

  const loadData = useCallback(
    async (treeStatus: string, parentSignal?: AbortSignal) => {
      if (parentSignal?.aborted) return;

      const metaPromise = Promise.all([
        api.dashboard(parentSignal),
        api.settings(parentSignal),
        api.dispatchLogs(parentSignal),
        api.pendingNotifications(parentSignal),
      ])
        .then(([dash, stRes, logRes, pendRes]) => {
          if (parentSignal?.aborted) return;
          setDashboard(dash);
          setAgents(dash.agents ?? []);
          setSettings(stRes);
          setLogs(logRes.logs ?? []);
          setPending(pendRes);
        })
        .catch((err) => {
          if (isAbortError(err) || parentSignal?.aborted) return;
          if (err instanceof Error && err.message === 'UNAUTHORIZED') {
            setPrincipal(null);
          } else {
            toast.error(err instanceof Error ? err.message : 'Failed to load OKR data');
          }
        });

      await Promise.all([metaPromise, fetchTree(treeStatus, { parentSignal })]);
    },
    [fetchTree],
  );

  const handleStatusFilterChange = useCallback(
    (nextStatus: string) => {
      if (nextStatus === statusFilterRef.current && !treeErrorRef.current) {
        return;
      }
      statusFilterRef.current = nextStatus;
      setStatusFilter(nextStatus);
      void fetchTree(nextStatus, { showLoading: true });
    },
    [fetchTree],
  );

  const handleUpdateNode = useCallback(
    async (id: string, payload: Record<string, unknown>): Promise<OKRNode> => {
      if (pendingSaveNodeIdsRef.current.has(id)) {
        throw new Error('A save is already in progress for this node');
      }
      pendingSaveNodeIdsRef.current.add(id);
      setPendingSaveNodeIds(new Set(pendingSaveNodeIdsRef.current));
      try {
        const updated = await api.updateNode(id, payload);
        setTree((prev) => patchNodeInTree(prev, updated, statusFilterRef.current));
        void loadData(statusFilterRef.current);
        return updated;
      } finally {
        pendingSaveNodeIdsRef.current.delete(id);
        setPendingSaveNodeIds(new Set(pendingSaveNodeIdsRef.current));
      }
    },
    [loadData],
  );

  const handleRetryTree = useCallback(() => {
    void fetchTree(statusFilterRef.current, { showLoading: true });
  }, [fetchTree]);

  useEffect(() => {
    const controller = new AbortController();
    api
      .me(controller.signal)
      .then((res) => {
        if (controller.signal.aborted) return;
        setPrincipal(res.principal);
        setCanEdit(res.can_edit);
        return loadData(statusFilterRef.current, controller.signal);
      })
      .catch((err) => {
        if (isAbortError(err) || controller.signal.aborted) return;
        setPrincipal(null);
      })
      .finally(() => {
        if (!controller.signal.aborted) setLoading(false);
      });
    return () => {
      controller.abort();
      treeAbortRef.current?.abort();
    };
  }, [loadData]);

  // Poll pending debounce countdown while notifications are queued
  useEffect(() => {
    if (!principal || pending.pending_agents === 0) return;
    const timer = window.setInterval(() => {
      api
        .pendingNotifications()
        .then((p) => {
          setPending(p);
          if (p.pending_agents === 0) {
            void api.dispatchLogs().then((r) => setLogs(r.logs ?? []));
          }
        })
        .catch(() => {});
    }, 3000);
    return () => window.clearInterval(timer);
  }, [principal, pending.pending_agents]);

  const handleSyncAgents = async () => {
    setSyncingAgents(true);
    try {
      const res = await api.syncAgents();
      setAgents(res.agents ?? []);
      toast.success(`Synced ${res.synced_count} agents from Raft`);
      await loadData(statusFilterRef.current);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Sync failed');
    } finally {
      setSyncingAgents(false);
    }
  };

  const handleFlushNow = async () => {
    setFlushing(true);
    try {
      const res = await api.flushNotifications();
      toast.success(`Sent updates to ${res.flushed_agents} agent(s)`);
      await loadData(statusFilterRef.current);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Flush failed');
    } finally {
      setFlushing(false);
    }
  };

  const handleLogout = async () => {
    try {
      await api.logout();
      treeAbortRef.current?.abort();
      setPrincipal(null);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Sign out failed');
    }
  };

  const handleOpenNodeFromCheckin = (nodeId: string) => {
    setSelectedNodeId(nodeId);
    setTab('tree');
  };

  if (loading) {
    return (
      <div className="flex h-dvh w-full items-center justify-center bg-layer-canvas">
        <Spinner size="md" />
      </div>
    );
  }

  if (!principal) {
    return (
      <div className="flex h-dvh w-full items-center justify-center bg-layer-sidebar p-6">
        <Card className="w-full max-w-sm">
          <CardHeader>
            <CardTitle>{APP_NAME}</CardTitle>
            <CardDescription>
              {helperText(
                'Sign in with your Raft server account to manage OKRs and review agent check-ins.',
                { why: 'audience', about: APP_NAME },
              )}
            </CardDescription>
          </CardHeader>
          <CardContent className="space-y-4">
            <Button
              variant="primary"
              size="md"
              className="w-full"
              render={<a href={api.loginUrl()} />}
            >
              Sign in with Raft
            </Button>
          </CardContent>
        </Card>
      </div>
    );
  }

  const headerMeta: Record<NavTab, { title: string; count: string }> = {
    tree: {
      title: 'OKR Tree',
      count: `${dashboard?.counts.active_objectives ?? 0} objectives · ${dashboard?.counts.active_krs ?? 0} KRs`,
    },
    checkins: {
      title: 'Check-ins',
      count: `${dashboard?.counts.checkins_last_24h ?? 0} in last 24h · ${dashboard?.recent_checkins.length ?? 0} recent`,
    },
    agents: {
      title: 'Agents',
      count: `${dashboard?.counts.assigned_agents ?? 0} aligned · ${agents.length} total`,
    },
    settings: {
      title: 'Settings & Dispatches',
      count: settings?.daily_drive_enabled ? 'Periodic check-in ON' : 'Periodic check-in OFF',
    },
  };

  return (
    <div className="flex h-dvh w-full overflow-hidden bg-layer-canvas text-foreground">
      {/* Raft Cream Sidebar (dark obsidian in dark mode) */}
      <SidebarRoot className="h-full w-56 shrink-0 border-r border-line-seam bg-layer-sidebar">
        <SidebarHeader className="border-b border-line-seam px-3.5">
          <SidebarHeaderTitle className="font-semibold">{APP_NAME}</SidebarHeaderTitle>
        </SidebarHeader>

        <SidebarBody>
          <SidebarContent>
            <SidebarGroupLabel>Alignment</SidebarGroupLabel>

            <SidebarItem active={tab === 'tree'} onClick={() => setTab('tree')}>
              <SidebarItemIcon>
                <FolderTree className="size-4" />
              </SidebarItemIcon>
              <SidebarItemTitle>OKR Tree</SidebarItemTitle>
              <SidebarItemCount>{dashboard?.counts.active_objectives ?? 0}</SidebarItemCount>
            </SidebarItem>

            <SidebarItem active={tab === 'checkins'} onClick={() => setTab('checkins')}>
              <SidebarItemIcon>
                <MessageSquareText className="size-4" />
              </SidebarItemIcon>
              <SidebarItemTitle>Check-ins</SidebarItemTitle>
              <SidebarItemCount>{dashboard?.recent_checkins.length ?? 0}</SidebarItemCount>
            </SidebarItem>

            <SidebarItem active={tab === 'agents'} onClick={() => setTab('agents')}>
              <SidebarItemIcon>
                <Bot className="size-4" />
              </SidebarItemIcon>
              <SidebarItemTitle>Agents</SidebarItemTitle>
              <SidebarItemCount>{dashboard?.counts.assigned_agents ?? 0}</SidebarItemCount>
            </SidebarItem>

            <SidebarItem active={tab === 'settings'} onClick={() => setTab('settings')}>
              <SidebarItemIcon>
                <Settings className="size-4" />
              </SidebarItemIcon>
              <SidebarItemTitle>Settings</SidebarItemTitle>
            </SidebarItem>
          </SidebarContent>
        </SidebarBody>

        <div className="shrink-0 border-t border-line-hairline p-3">
          <div className="flex items-center gap-2.5">
            <Avatar type="human" size="sm">
              {principal.avatar_url && (
                <AvatarImage src={principal.avatar_url} alt={principal.display_name} />
              )}
              <AvatarFallback>{initials(principal.display_name || principal.name)}</AvatarFallback>
            </Avatar>
            <div className="min-w-0 flex-1">
              <div className="truncate text-xs font-semibold text-foreground">
                {principal.display_name || principal.name}
              </div>
              <Badge appearance="outline" variant="muted" className="mt-0.5">
                {principal.server_role}
              </Badge>
            </div>
            <Button
              type="button"
              size="icon-xs"
              variant="ghost"
              aria-label="Toggle color mode"
              title={resolvedMode === 'dark' ? 'Switch to light mode' : 'Switch to dark mode'}
              onClick={() => setMode(resolvedMode === 'dark' ? 'light' : 'dark')}
            >
              {resolvedMode === 'dark' ? <Sun className="size-3.5" /> : <Moon className="size-3.5" />}
            </Button>
            <Button
              type="button"
              size="icon-xs"
              variant="ghost"
              aria-label="Sign out"
              title="Sign out"
              onClick={handleLogout}
            >
              <LogOut className="size-3.5" />
            </Button>
          </div>
        </div>
      </SidebarRoot>

      {/* Main Paper Panel */}
      <Panel className="flex h-full min-h-0 min-w-0 flex-1 flex-col overflow-hidden bg-layer-canvas">
        <PanelHeader className="shrink-0 border-b border-line-seam px-5">
          <PanelHeaderContent>
            <PanelHeading>{headerMeta[tab].title}</PanelHeading>
            <span className="font-mono text-xs text-foreground">{headerMeta[tab].count}</span>
          </PanelHeaderContent>

          {tab !== 'tree' && (
            <PanelActions>
              {tab === 'agents' && canEdit && (
                <Button
                  type="button"
                  variant="primary"
                  size="sm"
                  loading={syncingAgents}
                  onClick={handleSyncAgents}
                >
                  <RefreshCw className="size-3.5" />
                  Sync from Raft
                </Button>
              )}
              {(tab === 'checkins' || tab === 'settings') && (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  onClick={() => void loadData(statusFilterRef.current)}
                >
                  <RefreshCw className="size-3.5" />
                  Refresh
                </Button>
              )}
            </PanelActions>
          )}
        </PanelHeader>

        {pending.pending_agents > 0 && (
          <div className="shrink-0 border-b border-line-hairline px-5 py-2">
            <Banner status="info" size="sm">
              <Clock className="size-4 shrink-0" />
              <BannerTitle>
                {pending.pending_changes} change(s) queued for {pending.pending_agents} agent(s)
              </BannerTitle>
              <BannerDescription>
                {helperText(
                  `Updates will be delivered automatically in ~${pending.seconds_remaining}s so rapid edits stay batched.`,
                  { why: 'consequence', about: 'agent notifications' },
                )}
              </BannerDescription>
              {canEdit && (
                <BannerAction>
                  <Button
                    type="button"
                    size="xs"
                    variant="outline"
                    loading={flushing}
                    onClick={handleFlushNow}
                  >
                    Send now
                  </Button>
                </BannerAction>
              )}
            </Banner>
          </div>
        )}

        <div className="flex min-h-0 flex-1 overflow-hidden">
          {tab === 'tree' && (
            <OkrTreeView
              tree={tree}
              loading={treeLoading}
              error={treeError}
              onRetry={handleRetryTree}
              statusFilter={statusFilter}
              onStatusFilterChange={handleStatusFilterChange}
              agents={agents}
              canEdit={canEdit}
              selectedNodeId={selectedNodeId}
              onSelectNodeId={setSelectedNodeId}
              createTarget={createTarget}
              onOpenCreate={setCreateTarget}
              pendingSaveNodeIds={pendingSaveNodeIds}
              onUpdateNode={handleUpdateNode}
              onChanged={() => void loadData(statusFilterRef.current)}
            />
          )}

          {tab === 'checkins' && (
            <CheckinsView
              checkins={dashboard?.recent_checkins ?? []}
              agents={agents}
              onOpenNode={handleOpenNodeFromCheckin}
            />
          )}

          {tab === 'agents' && (
            <AgentsView
              agents={agents}
              canEdit={canEdit}
              globalDailyDriveEnabled={settings?.daily_drive_enabled ?? false}
              onChanged={() => void loadData(statusFilterRef.current)}
            />
          )}

          {tab === 'settings' && (
            <SettingsView
              settings={settings}
              logs={logs}
              canEdit={canEdit}
              onSaved={() => void loadData(statusFilterRef.current)}
            />
          )}
        </div>
      </Panel>
    </div>
  );
}
