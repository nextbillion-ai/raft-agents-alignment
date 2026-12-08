import { useEffect, useState } from 'react';
import {
  Badge,
  Banner,
  BannerDescription,
  BannerTitle,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  EmptyState,
  EmptyStateContent,
  EmptyStateTitle,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  PanelScrollViewport,
  Separator,
  Switch,
  SwitchThumb,
  helperText,
  toast,
} from '@botiverse/raft-ui';
import { Download, Info } from 'lucide-react';
import { api } from '../api';
import type { AppSettings, DispatchLog } from '../types';
import { formatExactTime } from './format';

interface SettingsViewProps {
  settings: AppSettings | null;
  logs: DispatchLog[];
  canEdit: boolean;
  onSaved: () => void;
}

export function SettingsView({ settings, logs, canEdit, onSaved }: SettingsViewProps) {
  const [form, setForm] = useState<AppSettings | null>(settings);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    setForm(settings);
  }, [settings]);

  const handleSave = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!form || !canEdit) return;
    setSaving(true);
    try {
      await api.updateSettings(form);
      toast.success('Settings saved');
      onSaved();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed to save settings');
    } finally {
      setSaving(false);
    }
  };

  return (
    <PanelScrollViewport className="h-full min-h-0 min-w-0 flex-1">
      <div className="mx-auto max-w-3xl space-y-6 p-6">
        {form && (
          <Card>
            <CardHeader>
              <CardTitle>Periodic Check-in Schedule</CardTitle>
              <CardDescription>
                {helperText(
                  'Disabled by default so agents are never woken unexpectedly. You can also opt in individual pilot agents in the Agents view.',
                  { why: 'consequence', about: 'periodic check-ins' },
                )}
              </CardDescription>
            </CardHeader>
            <CardContent>
              <form onSubmit={handleSave} className="space-y-5">
                {!form.daily_drive_enabled && (
                  <Banner status="info" size="sm">
                    <Info className="size-4 shrink-0" />
                    <BannerTitle>Global periodic check-ins are OFF</BannerTitle>
                    <BannerDescription>
                      {helperText(
                        'Only real-time OKR change events, manual reminders, and individually opted-in pilot agents will receive events.',
                        { why: 'audience', about: 'event delivery' },
                      )}
                    </BannerDescription>
                  </Banner>
                )}

                <div className="flex items-center justify-between gap-4 rounded-md border border-line-hairline bg-layer-canvas px-4 py-3">
                  <div>
                    <div className="text-sm font-semibold text-foreground">
                      Enable global periodic check-in for all assigned agents
                    </div>
                  </div>
                  <Switch
                    disabled={!canEdit}
                    checked={form.daily_drive_enabled}
                    onCheckedChange={(checked) =>
                      setForm({ ...form, daily_drive_enabled: checked })
                    }
                  >
                    <SwitchThumb />
                  </Switch>
                </div>

                <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
                  <Field>
                    <FieldLabel>Daily trigger time (HH:MM)</FieldLabel>
                    <Input
                      disabled={!canEdit}
                      value={form.daily_drive_time}
                      onChange={(e) => setForm({ ...form, daily_drive_time: e.target.value })}
                      placeholder="09:30"
                    />
                  </Field>

                  <Field>
                    <FieldLabel>Timezone (IANA)</FieldLabel>
                    <Input
                      disabled={!canEdit}
                      value={form.timezone}
                      onChange={(e) => setForm({ ...form, timezone: e.target.value })}
                      placeholder="Asia/Singapore"
                    />
                  </Field>

                  <Field>
                    <FieldLabel optional>Quiet hours start</FieldLabel>
                    <Input
                      disabled={!canEdit}
                      value={form.quiet_hours_start}
                      onChange={(e) => setForm({ ...form, quiet_hours_start: e.target.value })}
                      placeholder="22:00"
                    />
                  </Field>

                  <Field>
                    <FieldLabel optional>Quiet hours end</FieldLabel>
                    <Input
                      disabled={!canEdit}
                      value={form.quiet_hours_end}
                      onChange={(e) => setForm({ ...form, quiet_hours_end: e.target.value })}
                      placeholder="08:00"
                    />
                  </Field>

                  <Field>
                    <FieldLabel>Change debounce (seconds)</FieldLabel>
                    <FieldDescription>
                      {helperText(
                        'Batches consecutive tree edits into one event per affected agent.',
                        { why: 'consequence', about: 'change notifications' },
                      )}
                    </FieldDescription>
                    <Input
                      type="number"
                      min={0}
                      disabled={!canEdit}
                      value={form.debounce_seconds}
                      onChange={(e) =>
                        setForm({ ...form, debounce_seconds: Number(e.target.value) || 0 })
                      }
                    />
                  </Field>

                  <Field>
                    <FieldLabel>Overdue threshold (hours)</FieldLabel>
                    <Input
                      type="number"
                      min={1}
                      disabled={!canEdit}
                      value={form.overdue_hours}
                      onChange={(e) =>
                        setForm({ ...form, overdue_hours: Number(e.target.value) || 4 })
                      }
                    />
                  </Field>
                </div>

                {canEdit && (
                  <div className="flex items-center justify-between pt-2">
                    <Button
                      type="button"
                      variant="outline"
                      size="sm"
                      render={<a href={api.exportUrl()} download="agent-alignment-export.json" />}
                    >
                      <Download className="size-3.5" />
                      Export JSON Backup
                    </Button>
                    <Button type="submit" variant="primary" size="sm" loading={saving}>
                      Save settings
                    </Button>
                  </div>
                )}
              </form>
            </CardContent>
          </Card>
        )}

        <Separator />

        <section className="space-y-3">
          <div className="flex items-center justify-between">
            <h2 className="text-base font-semibold text-foreground">
              Recent Event Dispatches ({logs.length})
            </h2>
          </div>

          {logs.length === 0 ? (
            <EmptyState>
              <EmptyStateContent>
                <EmptyStateTitle>No events dispatched yet</EmptyStateTitle>
              </EmptyStateContent>
            </EmptyState>
          ) : (
            <div className="divide-y divide-line-hairline rounded-md border border-line-hairline bg-layer-card">
              {logs.map((lg) => (
                <div key={lg.id} className="space-y-1.5 px-4 py-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                      <Badge
                        appearance="soft"
                        variant={lg.status === 'sent' ? 'success' : 'danger'}
                      >
                        {lg.status}
                      </Badge>
                      <Badge appearance="outline" variant="default">
                        {lg.trigger_type}
                      </Badge>
                      <span className="font-mono text-xs font-semibold text-foreground">
                        @{lg.agent_name || lg.agent_id}
                      </span>
                    </div>
                    <time className="font-mono text-xs text-foreground">
                      {formatExactTime(lg.created_at)}
                    </time>
                  </div>
                  <p className="font-mono text-xs leading-relaxed text-foreground">
                    {lg.summary_sent}
                  </p>
                  {lg.error_message && (
                    <p className="font-mono text-xs text-danger-strong">{lg.error_message}</p>
                  )}
                </div>
              ))}
            </div>
          )}
        </section>
      </div>
    </PanelScrollViewport>
  );
}
