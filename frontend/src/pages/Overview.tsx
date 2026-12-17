import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import {
  Activity,
  ArrowDown,
  ArrowUp,
  CheckCircle2,
  Container as ContainerIcon,
  Cpu,
  HardDrive,
  MemoryStick,
  ServerCog,
  ShieldCheck,
  TriangleAlert,
  XCircle,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { bytes, duration, percent, rate, relativeTime, titleCase } from "../lib/format";
import type {
  AppView,
  AuditEvent,
  ContainerInfo,
  HealthCheck,
  MetricsSnapshot,
  SystemInfo,
} from "../lib/types";
import { useMetrics } from "../hooks/useMetrics";
import { NetworkChart, ResourceChart, toChartPoints } from "../components/MetricChart";
import { Badge, ErrorBanner, PageHeader, Panel, Progress, Spinner, StatusBadge } from "../components/ui";

export default function Overview() {
  const { snapshot, history, state } = useMetrics(true);
  const [info, setInfo] = useState<SystemInfo | null>(null);
  const [checks, setChecks] = useState<HealthCheck[]>([]);
  const [apps, setApps] = useState<AppView[]>([]);
  const [containers, setContainers] = useState<ContainerInfo[]>([]);
  const [activity, setActivity] = useState<AuditEvent[]>([]);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    const load = async () => {
      try {
        const [system, health, appList, containerList, events] = await Promise.all([
          api.get<SystemInfo>("/api/v1/system/info"),
          api.get<{ checks: HealthCheck[] }>("/api/v1/system/health"),
          api.get<{ apps: AppView[] }>("/api/v1/apps").catch(() => ({ apps: [] as AppView[] })),
          api.get<ContainerInfo[]>("/api/v1/docker/containers").catch(() => [] as ContainerInfo[]),
          api.get<AuditEvent[]>("/api/v1/logs/activity?limit=8").catch(() => [] as AuditEvent[]),
        ]);
        if (cancelled) return;
        setInfo(system);
        setChecks(health.checks ?? []);
        setApps(appList.apps ?? []);
        setContainers(containerList ?? []);
        setActivity(events ?? []);
      } catch (err) {
        if (!cancelled) setError(errorMessage(err));
      } finally {
        if (!cancelled) setLoading(false);
      }
    };
    void load();
    const timer = window.setInterval(load, 30000);
    return () => {
      cancelled = true;
      window.clearInterval(timer);
    };
  }, []);

  const points = toChartPoints(history);
  const installed = apps.filter((a) => a.installed);
  const runningApps = installed.filter((a) => a.status === "running").length;
  const runningContainers = containers.filter((c) => c.state === "running").length;
  const disk = snapshot?.disk?.[0];
  const mem = snapshot?.memory;

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Overview"
        description={
          info
            ? `${info.hostname} · ${info.os} · kernel ${info.kernel}`
            : "Live health and capacity for this DinhoOS server."
        }
        actions={
          <div className="flex items-center gap-2">
            {info?.rebootRequired && (
              <Badge tone="warn">
                <TriangleAlert className="h-3 w-3" /> Reboot required
              </Badge>
            )}
            <Badge tone={info?.helperAvailable ? "good" : "warn"}>
              <ShieldCheck className="h-3 w-3" /> {info?.helperAvailable ? "Privileged helper online" : "Helper offline"}
            </Badge>
          </div>
        }
      />

      <ErrorBanner error={error} onDismiss={() => setError("")} />

      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard
          icon={<Cpu className="h-4 w-4" />}
          label="CPU load"
          value={snapshot ? percent(snapshot.cpu.usagePercent, 1) : "—"}
          hint={snapshot ? `${snapshot.cpu.cores} cores · load ${snapshot.cpu.loadOne.toFixed(2)}` : "Waiting for telemetry"}
          progress={snapshot?.cpu.usagePercent ?? 0}
        />
        <StatCard
          icon={<MemoryStick className="h-4 w-4" />}
          label="Memory"
          value={mem ? percent(mem.usedPercent, 1) : "—"}
          hint={mem ? `${bytes(mem.used)} of ${bytes(mem.total)}` : "Waiting for telemetry"}
          progress={mem?.usedPercent ?? 0}
        />
        <StatCard
          icon={<HardDrive className="h-4 w-4" />}
          label="System disk"
          value={disk ? percent(disk.usedPercent, 1) : "—"}
          hint={disk ? `${bytes(disk.freeBytes)} free on ${disk.path}` : "Waiting for telemetry"}
          progress={disk?.usedPercent ?? 0}
        />
        <StatCard
          icon={<Activity className="h-4 w-4" />}
          label="Uptime"
          value={info ? duration(info.uptimeSeconds) : "—"}
          hint={info ? `Booted ${relativeTime(info.bootTime)} · ${snapshot?.processCount ?? 0} processes` : "Loading"}
        />
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-3">
        <Panel
          className="xl:col-span-2"
          title="CPU and memory"
          description="Live samples from the metrics WebSocket, seeded with the last hour of history."
          actions={
            <div className="flex items-center gap-3 text-[11px] text-slate-400">
              <span className="flex items-center gap-1.5"><span className="h-2 w-2 rounded-full bg-ice-400" /> CPU</span>
              <span className="flex items-center gap-1.5"><span className="h-2 w-2 rounded-full bg-violet-400" /> Memory</span>
              <Badge tone={state === "live" ? "good" : state === "connecting" ? "warn" : "bad"}>
                {state === "live" ? "live" : state === "connecting" ? "connecting" : "offline"}
              </Badge>
            </div>
          }
          bodyClassName="px-3 pb-3 pt-4"
        >
          {points.length > 1 ? (
            <ResourceChart points={points} />
          ) : (
            <Spinner label="Collecting the first samples" />
          )}
        </Panel>

        <Panel title="Network throughput" description="Aggregate receive and transmit rates." bodyClassName="px-3 pb-3 pt-4">
          {points.length > 1 ? <NetworkChart points={points} /> : <Spinner label="Collecting the first samples" />}
          <div className="mt-2 grid grid-cols-2 gap-3 px-2">
            <div className="rounded-lg border border-ink-700/60 bg-ink-900/50 px-3 py-2">
              <p className="flex items-center gap-1.5 text-[11px] text-slate-400"><ArrowDown className="h-3 w-3 text-emerald-400" /> Receive</p>
              <p className="mt-1 text-sm font-semibold text-slate-100">{snapshot ? rate(snapshot.network.rxBytesPerSec) : "—"}</p>
              <p className="text-[10px] text-slate-500">{snapshot ? `${bytes(snapshot.network.totalRxBytes)} total` : ""}</p>
            </div>
            <div className="rounded-lg border border-ink-700/60 bg-ink-900/50 px-3 py-2">
              <p className="flex items-center gap-1.5 text-[11px] text-slate-400"><ArrowUp className="h-3 w-3 text-amber-400" /> Transmit</p>
              <p className="mt-1 text-sm font-semibold text-slate-100">{snapshot ? rate(snapshot.network.txBytesPerSec) : "—"}</p>
              <p className="text-[10px] text-slate-500">{snapshot ? `${bytes(snapshot.network.totalTxBytes)} total` : ""}</p>
            </div>
          </div>
        </Panel>
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-3">
        <Panel title="Health checks" description="Derived from real service and hardware state.">
          {loading ? (
            <Spinner />
          ) : checks.length === 0 ? (
            <p className="text-sm text-slate-400">No health information is available yet.</p>
          ) : (
            <ul className="space-y-2.5">
              {checks.map((check) => (
                <li key={check.id} className="flex items-start gap-2.5 text-sm">
                  {check.status === "ok" ? (
                    <CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />
                  ) : check.status === "error" ? (
                    <XCircle className="mt-0.5 h-4 w-4 shrink-0 text-rose-400" />
                  ) : check.status === "warn" ? (
                    <TriangleAlert className="mt-0.5 h-4 w-4 shrink-0 text-amber-400" />
                  ) : (
                    <Activity className="mt-0.5 h-4 w-4 shrink-0 text-ice-400" />
                  )}
                  <div className="min-w-0">
                    <p className="text-slate-200">{check.label}</p>
                    {check.detail && <p className="text-xs text-slate-500">{check.detail}</p>}
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Panel>

        <Panel title="Applications" description="Installed software from the DinhoOS catalog.">
          <div className="grid grid-cols-3 gap-2 text-center">
            <MiniStat label="Installed" value={String(installed.length)} />
            <MiniStat label="Running" value={String(runningApps)} tone="text-emerald-300" />
            <MiniStat label="Containers" value={String(runningContainers)} tone="text-ice-300" />
          </div>
          <div className="mt-4 space-y-2">
            {installed.slice(0, 5).map((app) => (
              <div key={app.manifest.id} className="flex items-center justify-between gap-2 rounded-lg border border-ink-700/50 bg-ink-900/40 px-3 py-2">
                <span className="truncate text-sm text-slate-200">{app.manifest.name}</span>
                <StatusBadge status={app.status === "available" ? "stopped" : app.status} />
              </div>
            ))}
            {installed.length === 0 && (
              <p className="text-sm text-slate-400">
                Nothing installed yet. Open{" "}
                <Link to="/apps" className="text-ice-300 underline decoration-ice-500/40 underline-offset-2">
                  Applications
                </Link>{" "}
                to browse the catalog.
              </p>
            )}
          </div>
        </Panel>

        <Panel title="Recent activity" description="Administrative events recorded by DinhoOS.">
          {activity.length === 0 ? (
            <p className="text-sm text-slate-400">No administrative activity recorded yet.</p>
          ) : (
            <ul className="space-y-3">
              {activity.slice(0, 7).map((event) => (
                <li key={event.id} className="flex items-start gap-3">
                  <span className={`mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full ${event.result === "success" ? "bg-emerald-400" : "bg-rose-400"}`} />
                  <div className="min-w-0 flex-1">
                    <p className="truncate text-sm text-slate-200">
                      {titleCase(event.action)}
                      {event.target ? <span className="text-slate-500"> · {event.target}</span> : null}
                    </p>
                    <p className="text-[11px] text-slate-500">
                      {event.actor || "system"} · {relativeTime(event.time)}
                    </p>
                  </div>
                </li>
              ))}
            </ul>
          )}
        </Panel>
      </div>

      <div className="mt-4 grid gap-4 xl:grid-cols-2">
        <Panel title="Disks" description="Filesystem utilisation reported by the collector.">
          {snapshot?.disk?.length ? (
            <div className="space-y-4">
              {snapshot.disk.map((entry) => (
                <div key={entry.path}>
                  <div className="mb-1.5 flex items-center justify-between text-xs">
                    <span className="mono text-slate-300">{entry.path}</span>
                    <span className="text-slate-500">
                      {bytes(entry.usedBytes)} / {bytes(entry.totalBytes)}
                    </span>
                  </div>
                  <Progress value={entry.usedPercent} tone={entry.usedPercent > 90 ? "bad" : entry.usedPercent > 75 ? "warn" : "ice"} />
                </div>
              ))}
            </div>
          ) : (
            <p className="text-sm text-slate-400">Disk telemetry is not available yet.</p>
          )}
        </Panel>

        <Panel title="Server" description="Identity and runtime details.">
          {info ? (
            <dl className="grid gap-x-6 gap-y-3 text-sm sm:grid-cols-2">
              <Info label="Product" value={`${info.product} ${info.version}`} />
              <Info label="Edition" value={info.edition} />
              <Info label="CPU" value={`${info.cpuModel} · ${info.cpuCores} cores`} />
              <Info label="Memory" value={bytes(info.memoryTotalBytes)} />
              <Info label="Timezone" value={info.timezone} />
              <Info label="Docker" value={info.dockerVersion || "unavailable"} />
              <Info label="Started" value={relativeTime(info.startedAt)} />
              <Info label="Architecture" value={info.architecture} />
            </dl>
          ) : (
            <Spinner />
          )}
          <div className="mt-4 flex flex-wrap gap-2">
            <Link to="/containers" className="btn-ghost"><ContainerIcon className="h-4 w-4" /> Containers</Link>
            <Link to="/services" className="btn-ghost"><ServerCog className="h-4 w-4" /> Services</Link>
            <Link to="/security" className="btn-ghost"><ShieldCheck className="h-4 w-4" /> Security</Link>
          </div>
        </Panel>
      </div>
    </div>
  );
}

function StatCard({
  icon,
  label,
  value,
  hint,
  progress,
}: {
  icon: React.ReactNode;
  label: string;
  value: string;
  hint: string;
  progress?: number;
}) {
  return (
    <div className="panel px-4 py-4">
      <div className="flex items-center justify-between">
        <span className="flex items-center gap-2 text-[11px] font-semibold uppercase tracking-[0.12em] text-slate-400">
          <span className="text-ice-400">{icon}</span>
          {label}
        </span>
      </div>
      <p className="mt-2 text-2xl font-semibold tracking-tight text-slate-50">{value}</p>
      <p className="mt-0.5 truncate text-xs text-slate-500">{hint}</p>
      {progress !== undefined && (
        <div className="mt-3">
          <Progress value={progress} tone={progress > 90 ? "bad" : progress > 75 ? "warn" : "ice"} />
        </div>
      )}
    </div>
  );
}

function MiniStat({ label, value, tone = "text-slate-100" }: { label: string; value: string; tone?: string }) {
  return (
    <div className="rounded-lg border border-ink-700/60 bg-ink-900/40 px-2 py-3">
      <p className={`text-xl font-semibold ${tone}`}>{value}</p>
      <p className="text-[10px] uppercase tracking-widest text-slate-500">{label}</p>
    </div>
  );
}

function Info({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-[11px] uppercase tracking-widest text-slate-500">{label}</dt>
      <dd className="mt-0.5 break-words text-slate-200">{value}</dd>
    </div>
  );
}

export type { MetricsSnapshot };
