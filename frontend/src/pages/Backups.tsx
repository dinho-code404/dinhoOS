import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Archive,
  CalendarClock,
  CheckCircle2,
  Clock,
  DatabaseBackup,
  HardDriveDownload,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { bytes, dateTime, relativeTime } from "../lib/format";
import type { BackupRecord, BackupSchedule } from "../lib/types";
import {
  Badge,
  Button,
  EmptyState,
  ErrorBanner,
  Field,
  IconButton,
  Modal,
  PageHeader,
  Panel,
  Select,
  Spinner,
  StatusBadge,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

interface BackupList {
  backups: BackupRecord[];
  sources: string[];
  destinations: string[];
}

export default function Backups() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";
  const canOperate = user?.role === "admin" || user?.role === "operator";

  const [list, setList] = useState<BackupList | null>(null);
  const [schedules, setSchedules] = useState<BackupSchedule[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busy, setBusy] = useState("");
  const [verifyTarget, setVerifyTarget] = useState<BackupRecord | null>(null);
  const [restoreTarget, setRestoreTarget] = useState<BackupRecord | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<BackupRecord | null>(null);
  const [scheduleOpen, setScheduleOpen] = useState(false);
  const [deleteSchedule, setDeleteSchedule] = useState<BackupSchedule | null>(null);

  const load = useCallback(async () => {
    try {
      const [backupRes, scheduleRes] = await Promise.all([
        api.get<BackupList>("/api/v1/backups"),
        api.get<BackupSchedule[] | null>("/api/v1/backups/schedules").catch(() => [] as BackupSchedule[]),
      ]);
      setList(backupRes);
      setSchedules(scheduleRes ?? []);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  const stats = useMemo(() => {
    const backups = list?.backups ?? [];
    const successful = backups.filter((b) => b.status === "success");
    const totalBytes = successful.reduce((sum, b) => sum + b.sizeBytes, 0);
    const latest = successful[0];
    return { count: backups.length, successful: successful.length, totalBytes, latest };
  }, [list]);

  const createBackup = async () => {
    setBusy("create");
    setError("");
    setNotice("");
    try {
      const rec = await api.post<BackupRecord>("/api/v1/backups", {});
      setNotice(`Backup ${rec.id} created (${bytes(rec.sizeBytes)}).`);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy("");
    }
  };

  const verify = async () => {
    if (!verifyTarget) return;
    setBusy("verify");
    setError("");
    try {
      const rec = await api.post<BackupRecord>(`/api/v1/backups/${verifyTarget.id}/verify`, {});
      setNotice(`Backup ${rec.id} verified: SHA-256 matches.`);
      setVerifyTarget(null);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy("");
    }
  };

  const removeSchedule = async () => {
    if (!deleteSchedule) return;
    setBusy("schedule-delete");
    try {
      await api.del(`/api/v1/backups/schedules/${deleteSchedule.id}`);
      setNotice("Schedule removed.");
      setDeleteSchedule(null);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy("");
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Backups"
        description="Verified archives of DinhoOS configuration and application data, with optional scheduled retention."
        actions={
          <div className="flex items-center gap-2">
            <IconButton label="Refresh backups" onClick={() => void load()}>
              <RefreshCw className="h-4 w-4" />
            </IconButton>
            {canOperate && (
              <Button
                variant="primary"
                icon={<DatabaseBackup className="h-4 w-4" />}
                loading={busy === "create"}
                onClick={() => void createBackup()}
              >
                Create backup
              </Button>
            )}
          </div>
        }
      />

      <ErrorBanner error={error} onDismiss={() => setError("")} />
      {notice && (
        <div className="mb-4 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-200">
          {notice}
        </div>
      )}

      {loading ? (
        <Spinner label="Loading backup history" />
      ) : (
        <>
          <div className="mb-4 grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
            <Stat label="Archives" value={String(stats.count)} icon={<Archive className="h-4 w-4" />} />
            <Stat label="Verified" value={String((list?.backups ?? []).filter((b) => b.verified).length)} icon={<ShieldCheck className="h-4 w-4" />} />
            <Stat label="Stored bytes" value={bytes(stats.totalBytes)} icon={<HardDriveDownload className="h-4 w-4" />} />
            <Stat label="Last success" value={stats.latest ? relativeTime(stats.latest.finishedAt || stats.latest.createdAt) : "never"} icon={<Clock className="h-4 w-4" />} />
          </div>

          <Panel
            title="Backup history"
            description="Each archive stores a SHA-256 checksum; verification re-reads the archive and compares it."
            bodyClassName="p-0"
          >
            {(list?.backups ?? []).length === 0 ? (
              <EmptyState
                icon={<Archive className="h-5 w-5" />}
                title="No backups yet"
                description="Create a backup to protect the current configuration and application data."
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Created</th>
                      <th>Kind</th>
                      <th>Status</th>
                      <th>Size</th>
                      <th>Checksum</th>
                      <th>Sources</th>
                      <th className="text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(list?.backups ?? []).map((backup) => (
                      <tr key={backup.id}>
                        <td>
                          <p className="text-xs text-slate-200">{dateTime(backup.createdAt)}</p>
                          <p className="mono text-[10px] text-slate-600">{backup.id}</p>
                        </td>
                        <td>
                          <Badge tone={backup.kind === "manual" ? "info" : "neutral"}>{backup.kind}</Badge>
                        </td>
                        <td>
                          <StatusBadge status={backup.status} />
                          {backup.error && <p className="mt-1 max-w-[180px] truncate text-[10px] text-rose-300">{backup.error}</p>}
                        </td>
                        <td className="mono whitespace-nowrap text-xs text-slate-400">{bytes(backup.sizeBytes)}</td>
                        <td>
                          {backup.verified ? (
                            <Badge tone="good">
                              <CheckCircle2 className="h-3 w-3" /> verified
                            </Badge>
                          ) : (
                            <Badge tone="warn">unverified</Badge>
                          )}
                          <p className="mono mt-1 max-w-[130px] truncate text-[10px] text-slate-600">{backup.sha256 || "—"}</p>
                        </td>
                        <td className="max-w-[220px]">
                          <p className="mono truncate text-[10px] text-slate-500">{backup.sources.join(", ") || "—"}</p>
                          <p className="mono truncate text-[10px] text-slate-600">{backup.path}</p>
                        </td>
                        <td>
                          <div className="flex items-center justify-end gap-1.5">
                            {backup.status === "success" && (
                              <IconButton label="Verify checksum" disabled={!canOperate} onClick={() => setVerifyTarget(backup)}>
                                <ShieldCheck className="h-3.5 w-3.5" />
                              </IconButton>
                            )}
                            {isAdmin && backup.status === "success" && (
                              <IconButton label="Restore backup" onClick={() => setRestoreTarget(backup)}>
                                <HardDriveDownload className="h-3.5 w-3.5" />
                              </IconButton>
                            )}
                            {isAdmin && (
                              <IconButton label="Delete backup" className="text-rose-300" onClick={() => setDeleteTarget(backup)}>
                                <Trash2 className="h-3.5 w-3.5" />
                              </IconButton>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>

          <div className="mt-4 grid gap-4 xl:grid-cols-3">
            <Panel
              className="xl:col-span-2"
              title="Schedules"
              description="Schedules run inside dinhoos-core; retention keeps the newest matching archives."
              actions={
                isAdmin && (
                  <Button icon={<Plus className="h-4 w-4" />} onClick={() => setScheduleOpen(true)}>
                    Add schedule
                  </Button>
                )
              }
              bodyClassName="p-0"
            >
              {schedules.length === 0 ? (
                <EmptyState
                  icon={<CalendarClock className="h-5 w-5" />}
                  title="No backup schedules"
                  description={isAdmin ? "Add a schedule to take backups automatically." : "Ask an administrator to configure scheduled backups."}
                />
              ) : (
                <div className="overflow-x-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Expression</th>
                        <th>Keep</th>
                        <th>Next run</th>
                        <th>Last run</th>
                        <th className="text-right">Actions</th>
                      </tr>
                    </thead>
                    <tbody>
                      {schedules.map((schedule) => (
                        <tr key={schedule.id}>
                          <td className="mono text-xs text-slate-200">{schedule.cron}</td>
                          <td className="text-xs text-slate-400">{schedule.keep}</td>
                          <td className="text-xs text-slate-400">{schedule.nextRun ? relativeTime(schedule.nextRun) : "—"}</td>
                          <td className="text-xs text-slate-400">
                            {schedule.lastRun ? relativeTime(schedule.lastRun) : "never"}
                            {schedule.lastError && <p className="text-[10px] text-rose-300">{schedule.lastError}</p>}
                          </td>
                          <td>
                            <div className="flex justify-end">
                              {isAdmin && (
                                <IconButton label="Delete schedule" className="text-rose-300" onClick={() => setDeleteSchedule(schedule)}>
                                  <Trash2 className="h-3.5 w-3.5" />
                                </IconButton>
                              )}
                            </div>
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Panel>

            <Panel title="Coverage" description="Configured backup sources and destinations.">
              <div className="space-y-4">
                <div>
                  <p className="label">Sources</p>
                  <ul className="space-y-1">
                    {(list?.sources ?? []).map((source) => (
                      <li key={source} className="mono truncate rounded border border-ink-700/50 bg-ink-900/40 px-2 py-1 text-[10px] text-slate-400">
                        {source}
                      </li>
                    ))}
                    {(list?.sources ?? []).length === 0 && <li className="text-xs text-slate-500">No sources configured.</li>}
                  </ul>
                </div>
                <div>
                  <p className="label">Destinations</p>
                  <ul className="space-y-1">
                    {(list?.destinations ?? []).map((destination) => (
                      <li key={destination} className="mono truncate rounded border border-ink-700/50 bg-ink-900/40 px-2 py-1 text-[10px] text-slate-400">
                        {destination}
                      </li>
                    ))}
                    {(list?.destinations ?? []).length === 0 && <li className="text-xs text-slate-500">No destinations configured.</li>}
                  </ul>
                </div>
                <p className="flex gap-2 text-[11px] leading-relaxed text-slate-500">
                  <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  Restores write a safety backup first, verify every archive, and refuse paths outside the configured
                  destinations.
                </p>
              </div>
            </Panel>
          </div>
        </>
      )}

      <Modal
        open={Boolean(verifyTarget)}
        title="Verify backup integrity"
        description={`Re-read ${verifyTarget?.path ?? ""} and compare its SHA-256 checksum.`}
        onClose={() => setVerifyTarget(null)}
        footer={
          <>
            <Button onClick={() => setVerifyTarget(null)}>Cancel</Button>
            <Button variant="primary" loading={busy === "verify"} icon={<ShieldCheck className="h-4 w-4" />} onClick={() => void verify()}>
              Verify
            </Button>
          </>
        }
      >
        <p className="text-sm text-slate-300">Verification reads the archive from disk and compares it to the recorded digest.</p>
      </Modal>

      {restoreTarget && (
        <RestoreModal
          backup={restoreTarget}
          onClose={() => setRestoreTarget(null)}
          onRestored={() => {
            setRestoreTarget(null);
            setNotice("Restore completed; a safety backup of the previous state was created.");
            void load();
          }}
        />
      )}

      {deleteTarget && (
        <DeleteBackupModal
          backup={deleteTarget}
          onClose={() => setDeleteTarget(null)}
          onDeleted={() => {
            setDeleteTarget(null);
            setNotice("Backup deleted.");
            void load();
          }}
        />
      )}

      {scheduleOpen && (
        <ScheduleModal
          onClose={() => setScheduleOpen(false)}
          onCreated={() => {
            setScheduleOpen(false);
            setNotice("Schedule created.");
            void load();
          }}
        />
      )}

      <Modal
        open={Boolean(deleteSchedule)}
        title="Delete schedule"
        description={`${deleteSchedule?.cron ?? ""} will no longer create backups. Existing archives are kept.`}
        onClose={() => setDeleteSchedule(null)}
        footer={
          <>
            <Button onClick={() => setDeleteSchedule(null)}>Cancel</Button>
            <Button variant="danger" loading={busy === "schedule-delete"} icon={<Trash2 className="h-4 w-4" />} onClick={() => void removeSchedule()}>
              Delete
            </Button>
          </>
        }
      >
        <p className="text-sm text-slate-300">This does not delete any existing backup archives.</p>
      </Modal>
    </div>
  );
}

function Stat({ label, value, icon }: { label: string; value: string; icon: React.ReactNode }) {
  return (
    <div className="panel flex items-center gap-3 px-4 py-3">
      <div className="grid h-9 w-9 place-items-center rounded-lg border border-ink-600/70 bg-ink-800/70 text-ice-300">{icon}</div>
      <div className="min-w-0">
        <p className="text-[10px] uppercase tracking-widest text-slate-500">{label}</p>
        <p className="truncate text-lg font-semibold text-slate-100">{value}</p>
      </div>
    </div>
  );
}

function RestoreModal({
  backup,
  onClose,
  onRestored,
}: {
  backup: BackupRecord;
  onClose: () => void;
  onRestored: () => void;
}) {
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const phrase = `RESTORE ${backup.id}`;

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.post(`/api/v1/backups/${backup.id}/restore`, { confirm });
      onRestored();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Restore backup"
      description="Files from the archive are written back to their original paths. A safety backup is taken first."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" loading={busy} disabled={confirm !== phrase} icon={<HardDriveDownload className="h-4 w-4" />} onClick={() => void submit()}>
            Restore
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <div className="rounded-lg border border-amber-500/25 bg-amber-500/5 px-4 py-3 text-xs leading-relaxed text-amber-200">
          Restoring overwrites current files. Applications may need to be restarted afterwards.
        </div>
        <Field label={`Type ${phrase} to confirm`}>
          <TextInput className="mono" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoFocus />
        </Field>
      </div>
    </Modal>
  );
}

function DeleteBackupModal({
  backup,
  onClose,
  onDeleted,
}: {
  backup: BackupRecord;
  onClose: () => void;
  onDeleted: () => void;
}) {
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.del(`/api/v1/backups/${backup.id}?confirm=${encodeURIComponent(confirm)}`);
      onDeleted();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Delete backup archive"
      description="The archive and its checksum file are removed from disk. This cannot be undone."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" loading={busy} disabled={confirm !== backup.id} icon={<Trash2 className="h-4 w-4" />} onClick={() => void submit()}>
            Delete
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <Field label={`Type ${backup.id} to confirm`}>
        <TextInput className="mono" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoFocus />
      </Field>
    </Modal>
  );
}

function ScheduleModal({ onClose, onCreated }: { onClose: () => void; onCreated: () => void }) {
  const [cron, setCron] = useState("@daily");
  const [custom, setCustom] = useState("0 3 * * *");
  const [keep, setKeep] = useState(7);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const expression = cron === "custom" ? custom : cron;

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.post("/api/v1/backups/schedules", { cron: expression, keep });
      onCreated();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Add backup schedule"
      description="Presets cover the common cases; a five-field cron expression is also accepted."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} disabled={!expression.trim() || keep < 1} onClick={() => void submit()}>
            Create schedule
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <Field label="Frequency">
          <Select value={cron} onChange={(e) => setCron(e.target.value)}>
            <option value="@hourly">Hourly</option>
            <option value="@daily">Daily</option>
            <option value="@weekly">Weekly</option>
            <option value="custom">Custom cron</option>
          </Select>
        </Field>
        {cron === "custom" && (
          <Field label="Cron expression" hint="Minute hour day-of-month month day-of-week">
            <TextInput className="mono" value={custom} onChange={(e) => setCustom(e.target.value)} />
          </Field>
        )}
        <Field label="Archives to keep" hint="Older archives created by this schedule are pruned.">
          <TextInput
            type="number"
            min={1}
            max={100}
            className="mono"
            value={keep}
            onChange={(e) => setKeep(Math.max(1, Math.min(100, Number(e.target.value) || 7)))}
          />
        </Field>
      </div>
    </Modal>
  );
}
