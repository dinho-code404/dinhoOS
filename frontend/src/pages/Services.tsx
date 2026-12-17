import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ArrowUpCircle,
  CirclePower,
  RefreshCw,
  RotateCw,
  Search,
  ServerCog,
  Power,
  ShieldAlert,
  Square,
  Play,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { dateTime, relativeTime } from "../lib/format";
import type { ServiceUnit, UpdateJob, UpdateInfo, UpdatesResponse, UpdateRecord } from "../lib/types";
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

const systemUnits = [
  "dinhoos-core",
  "dinhoos-helper",
  "dinhoos-web",
  "docker",
  "caddy",
  "sshd",
  "NetworkManager",
  "nftables",
];

export default function Services() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";
  const canOperate = user?.role === "admin" || user?.role === "operator";

  const [units, setUnits] = useState<ServiceUnit[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [query, setQuery] = useState("");
  const [onlyRunning, setOnlyRunning] = useState(false);
  const [busy, setBusy] = useState("");
  const [updates, setUpdates] = useState<UpdatesResponse | null>(null);
  const [updatesError, setUpdatesError] = useState("");
  const [checking, setChecking] = useState(false);
  const [applyOpen, setApplyOpen] = useState(false);
  const [powerAction, setPowerAction] = useState<"reboot" | "shutdown" | null>(null);

  const loadServices = useCallback(async () => {
    try {
      const list = await api.get<ServiceUnit[]>("/api/v1/services");
      setUnits(list ?? []);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  const loadUpdates = useCallback(async () => {
    try {
      const res = await api.get<UpdatesResponse>("/api/v1/updates");
      setUpdates({
        ...res,
        info: { ...res.info, packages: res.info?.packages ?? [] },
        history: res.history ?? [],
      });
      setUpdatesError("");
    } catch (err) {
      setUpdatesError(errorMessage(err));
    }
  }, []);

  useEffect(() => {
    void loadServices();
    void loadUpdates();
    const timer = window.setInterval(loadServices, 20000);
    return () => window.clearInterval(timer);
  }, [loadServices, loadUpdates]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return units.filter((unit) => {
      if (onlyRunning && unit.active !== "active") return false;
      if (!q) return true;
      return unit.name.toLowerCase().includes(q) || unit.description.toLowerCase().includes(q);
    });
  }, [units, onlyRunning, query]);

  const act = async (unit: ServiceUnit, action: "start" | "stop" | "restart" | "reload") => {
    setBusy(`${unit.name}:${action}`);
    setNotice("");
    setError("");
    try {
      await api.post(`/api/v1/services/${encodeURIComponent(unit.name)}/actions/${action}`, {});
      setNotice(`${unit.name}: ${action} completed.`);
      await loadServices();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy("");
    }
  };

  const checkUpdates = async () => {
    setChecking(true);
    setUpdatesError("");
    try {
      const info = await api.post<UpdateInfo>("/api/v1/updates/check", {});
      setUpdates((prev) => (prev ? { ...prev, info, rebootRequired: prev.rebootRequired } : prev));
      setNotice(
        info.available === 0
          ? "Package database refreshed; the system is up to date."
          : `${info.available} package update${info.available === 1 ? "" : "s"} available.`,
      );
    } catch (err) {
      setUpdatesError(errorMessage(err));
    } finally {
      setChecking(false);
    }
  };

  const planned = systemUnits.filter((name) => units.some((unit) => unit.name === name));

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Services"
        description="systemd units, package updates and power control for this server."
        actions={
          <div className="flex items-center gap-2">
            <Badge tone="good">{units.filter((u) => u.active === "active").length} active</Badge>
            <IconButton label="Refresh services" onClick={() => void loadServices()}>
              <RefreshCw className="h-4 w-4" />
            </IconButton>
          </div>
        }
      />

      <ErrorBanner error={error} onDismiss={() => setError("")} />
      {notice && (
        <div className="mb-4 rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-4 py-3 text-sm text-emerald-200">
          {notice}
        </div>
      )}

      <div className="space-y-4">
        <Panel title="DinhoOS units" description="Core components every installation relies on." bodyClassName="p-0">
          <div className="grid gap-px bg-ink-700/40 sm:grid-cols-2 xl:grid-cols-4">
            {planned.map((name) => {
              const unit = units.find((u) => u.name === name);
              return (
                <div key={name} className="bg-ink-850/80 px-4 py-3">
                  <div className="flex items-center justify-between gap-2">
                    <p className="mono truncate text-xs text-slate-200">{name}</p>
                    <StatusBadge status={unit ? unit.active : "missing"} />
                  </div>
                  <p className="mt-1 truncate text-[10px] text-slate-500">{unit?.description || "unit not found"}</p>
                </div>
              );
            })}
          </div>
        </Panel>

        <Panel
          title="System units"
          description="Start, stop, restart or reload a unit. Changes are recorded in the audit log."
          actions={
            <div className="flex flex-wrap items-center gap-2">
              <div className="relative">
                <Search className="pointer-events-none absolute left-3 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-slate-500" />
                <input
                  value={query}
                  onChange={(e) => setQuery(e.target.value)}
                  placeholder="Filter units"
                  className="input w-56 py-1.5 pl-8 text-xs"
                />
              </div>
              <label className="flex items-center gap-2 text-xs text-slate-400">
                <input
                  type="checkbox"
                  checked={onlyRunning}
                  onChange={(e) => setOnlyRunning(e.target.checked)}
                  className="h-3.5 w-3.5 accent-ice-500"
                />
                Active only
              </label>
            </div>
          }
          bodyClassName="p-0"
        >
          {loading ? (
            <Spinner label="Reading systemd units" />
          ) : filtered.length === 0 ? (
            <EmptyState icon={<ServerCog className="h-5 w-5" />} title="No matching units" />
          ) : (
            <div className="max-h-[540px] overflow-auto">
              <table className="table-base">
                <thead className="sticky top-0 bg-ink-850">
                  <tr>
                    <th>Unit</th>
                    <th>State</th>
                    <th>Sub-state</th>
                    <th className="text-right">Actions</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map((unit) => {
                    const busyHere = busy.startsWith(`${unit.name}:`);
                    const active = unit.active === "active";
                    return (
                      <tr key={unit.name}>
                        <td>
                          <p className="mono text-xs text-slate-200">{unit.name}</p>
                          <p className="max-w-[420px] truncate text-[10px] text-slate-500">{unit.description || "—"}</p>
                        </td>
                        <td>
                          <StatusBadge status={unit.active} />
                        </td>
                        <td className="mono text-[11px] text-slate-400">{unit.sub}</td>
                        <td>
                          <div className="flex items-center justify-end gap-1.5">
                            {active ? (
                              <IconButton label="Stop unit" disabled={!canOperate} onClick={() => void act(unit, "stop")}>
                                <Square className={`h-3.5 w-3.5 ${busyHere && busy.endsWith(":stop") ? "animate-pulse" : ""}`} />
                              </IconButton>
                            ) : (
                              <IconButton label="Start unit" disabled={!canOperate} onClick={() => void act(unit, "start")}>
                                <Play className={`h-3.5 w-3.5 ${busyHere && busy.endsWith(":start") ? "animate-pulse" : ""}`} />
                              </IconButton>
                            )}
                            <IconButton label="Restart unit" disabled={!canOperate} onClick={() => void act(unit, "restart")}>
                              <RotateCw className={`h-3.5 w-3.5 ${busyHere && busy.endsWith(":restart") ? "animate-spin" : ""}`} />
                            </IconButton>
                            <IconButton label="Reload unit" disabled={!canOperate} onClick={() => void act(unit, "reload")}>
                              <RefreshCw className="h-3.5 w-3.5" />
                            </IconButton>
                          </div>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </Panel>

        <div className="grid gap-4 xl:grid-cols-2">
          <Panel
            title="System updates"
            description="Package state reported by pacman through the privileged helper."
            actions={
              <>
                <Button
                  icon={<RefreshCw className="h-4 w-4" />}
                  loading={checking}
                  disabled={!canOperate}
                  onClick={() => void checkUpdates()}
                >
                  Check for updates
                </Button>
                {isAdmin && (
                  <Button
                    variant="primary"
                    icon={<ArrowUpCircle className="h-4 w-4" />}
                    disabled={!updates || updates.info.available === 0}
                    onClick={() => setApplyOpen(true)}
                  >
                    Apply
                  </Button>
                )}
              </>
            }
          >
            <ErrorBanner error={updatesError} onDismiss={() => setUpdatesError("")} />
            {!updates ? (
              <Spinner label="Reading package state" />
            ) : (
              <>
                <div className="mb-3 flex flex-wrap items-center gap-2">
                  <Badge tone={updates.info.available > 0 ? "warn" : "good"}>
                    {updates.info.available} update{updates.info.available === 1 ? "" : "s"}
                  </Badge>
                  <Badge tone={updates.info.pacmanAvailable ? "good" : "bad"}>
                    {updates.info.pacmanAvailable ? "pacman available" : "pacman unavailable"}
                  </Badge>
                  {updates.rebootRequired && <Badge tone="warn">reboot required</Badge>}
                  <span className="text-[11px] text-slate-500">checked {relativeTime(updates.info.checkedAt)}</span>
                </div>
                {updates.info.packages.length === 0 ? (
                  <p className="text-sm text-slate-400">
                    {updates.info.pacmanAvailable
                      ? "No package upgrades are pending."
                      : "Package state cannot be read without the privileged helper."}
                  </p>
                ) : (
                  <div className="max-h-60 overflow-auto rounded-lg border border-ink-700/60">
                    <table className="table-base">
                      <thead>
                        <tr>
                          <th>Package</th>
                          <th>Installed</th>
                          <th>Available</th>
                        </tr>
                      </thead>
                      <tbody>
                        {updates.info.packages.map((pkg) => (
                          <tr key={pkg.name}>
                            <td className="mono text-xs text-slate-200">{pkg.name}</td>
                            <td className="mono text-xs text-slate-400">{pkg.current}</td>
                            <td className="mono text-xs text-ice-300">{pkg.new}</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                )}
              </>
            )}
          </Panel>

          <Panel title="Update history" description="Recent upgrade jobs and their logs." bodyClassName="p-0">
            {!updates ? (
              <Spinner />
            ) : updates.history.length === 0 ? (
              <EmptyState
                icon={<ArrowUpCircle className="h-5 w-5" />}
                title="No update history"
                description="Upgrade attempts are recorded here."
              />
            ) : (
              <div className="max-h-80 overflow-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Started</th>
                      <th>Status</th>
                      <th>Packages</th>
                      <th>Actor</th>
                      <th>Log</th>
                    </tr>
                  </thead>
                  <tbody>
                    {updates.history.map((record: UpdateRecord) => (
                      <tr key={record.id}>
                        <td className="whitespace-nowrap text-xs text-slate-300">{dateTime(record.startedAt)}</td>
                        <td>
                          <StatusBadge status={record.status} />
                          {record.error && <p className="mt-1 max-w-[180px] truncate text-[10px] text-rose-300">{record.error}</p>}
                        </td>
                        <td className="text-xs text-slate-400">{record.packages?.length ?? 0}</td>
                        <td className="text-xs text-slate-400">{record.actor || "system"}</td>
                        <td className="mono max-w-[180px] truncate text-[10px] text-slate-500">{record.logPath || "—"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>
        </div>

        <Panel title="Power control" description="Delayed power actions give connected clients time to finish.">
          <div className="flex flex-wrap items-center gap-2">
            <Button icon={<RotateCw className="h-4 w-4" />} disabled={!isAdmin} onClick={() => setPowerAction("reboot")}>
              Reboot
            </Button>
            <Button variant="danger" icon={<CirclePower className="h-4 w-4" />} disabled={!isAdmin} onClick={() => setPowerAction("shutdown")}>
              Shut down
            </Button>
            <span className="ml-2 flex items-center gap-1.5 text-[11px] text-slate-500">
              <ShieldAlert className="h-3 w-3" /> Power actions are administrator-only and always audit logged.
            </span>
          </div>
        </Panel>
      </div>

      {applyOpen && (
        <ApplyUpdateModal
          info={updates?.info ?? null}
          onClose={() => setApplyOpen(false)}
          onStarted={(job) => {
            setApplyOpen(false);
            setNotice(`Upgrade job ${job.id} started; log at ${job.logPath}.`);
            void loadUpdates();
          }}
        />
      )}

      {powerAction && (
        <PowerModal
          action={powerAction}
          onClose={() => setPowerAction(null)}
          onDone={() => {
            setPowerAction(null);
            setNotice(`${powerAction === "reboot" ? "Reboot" : "Shutdown"} scheduled.`);
          }}
        />
      )}
    </div>
  );
}

function ApplyUpdateModal({
  info,
  onClose,
  onStarted,
}: {
  info: UpdateInfo | null;
  onClose: () => void;
  onStarted: (job: UpdateJob) => void;
}) {
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      const job = await api.post<UpdateJob>("/api/v1/updates/apply", { confirm });
      onStarted(job);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Apply system updates"
      description="Runs a full pacman system upgrade as root through the privileged helper."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} disabled={!confirm} icon={<ArrowUpCircle className="h-4 w-4" />} onClick={() => void submit()}>
            Start upgrade
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <div className="rounded-lg border border-amber-500/25 bg-amber-500/5 px-4 py-3 text-xs leading-relaxed text-amber-200">
          {info?.available ?? 0} package(s) will be upgraded. The upgrade runs in the background; the log path is returned when
          the job starts. Reboot afterwards if a new kernel was installed.
        </div>
        <label className="flex items-start gap-3 text-sm text-slate-300">
          <input type="checkbox" checked={confirm} onChange={(e) => setConfirm(e.target.checked)} className="mt-0.5 h-4 w-4 accent-ice-500" />
          I have taken a backup and want to continue.
        </label>
      </div>
    </Modal>
  );
}

function PowerModal({
  action,
  onClose,
  onDone,
}: {
  action: "reboot" | "shutdown";
  onClose: () => void;
  onDone: () => void;
}) {
  const [delay, setDelay] = useState(30);
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const phrase = action === "reboot" ? "REBOOT" : "SHUTDOWN";

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.post(`/api/v1/system/${action}`, { delaySeconds: delay, confirm: true });
      onDone();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={action === "reboot" ? "Reboot server" : "Shut down server"}
      description="All services and containers stop. Confirm the delay carefully when working remotely."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="danger" loading={busy} disabled={confirm !== phrase} icon={<Power className="h-4 w-4" />} onClick={() => void submit()}>
            {action === "reboot" ? "Reboot" : "Shut down"}
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <Field label="Delay in seconds" hint="Between 5 and 3600 seconds.">
          <Select value={String(delay)} onChange={(e) => setDelay(Number(e.target.value))}>
            {[5, 15, 30, 60, 120, 300].map((value) => (
              <option key={value} value={value}>
                {value} seconds
              </option>
            ))}
          </Select>
        </Field>
        <Field label={`Type ${phrase} to confirm`}>
          <TextInput className="mono" value={confirm} onChange={(e) => setConfirm(e.target.value)} autoFocus />
        </Field>
      </div>
    </Modal>
  );
}
