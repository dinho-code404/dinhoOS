import { useCallback, useEffect, useMemo, useState } from "react";
import { Container as ContainerIcon, Play, RefreshCw, RotateCw, ScrollText, Square, Trash2 } from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { dateTime } from "../lib/format";
import type { ContainerInfo, ContainerStats } from "../lib/types";
import {
  Badge,
  Button,
  EmptyState,
  ErrorBanner,
  IconButton,
  Modal,
  PageHeader,
  Panel,
  Spinner,
  StatusBadge,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

export default function Containers() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";
  const canOperate = user?.role === "admin" || user?.role === "operator";

  const [containers, setContainers] = useState<ContainerInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [unavailable, setUnavailable] = useState(false);
  const [filter, setFilter] = useState<"all" | "running" | "stopped">("all");
  const [busy, setBusy] = useState("");
  const [logsTarget, setLogsTarget] = useState<ContainerInfo | null>(null);
  const [logs, setLogs] = useState("");
  const [logsBusy, setLogsBusy] = useState(false);
  const [statsTarget, setStatsTarget] = useState<ContainerInfo | null>(null);
  const [stats, setStats] = useState<ContainerStats | null>(null);
  const [statsBusy, setStatsBusy] = useState(false);
  const [removeTarget, setRemoveTarget] = useState<ContainerInfo | null>(null);

  const load = useCallback(async () => {
    try {
      const list = await api.get<ContainerInfo[]>("/api/v1/docker/containers");
      setContainers(list ?? []);
      setUnavailable(false);
      setError("");
    } catch (err) {
      const message = errorMessage(err);
      if (message.toLowerCase().includes("docker")) {
        setUnavailable(true);
        setContainers([]);
      } else {
        setError(message);
      }
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(load, 15000);
    return () => window.clearInterval(timer);
  }, [load]);

  const filtered = useMemo(() => {
    if (filter === "all") return containers;
    if (filter === "running") return containers.filter((c) => c.state === "running");
    return containers.filter((c) => c.state !== "running");
  }, [containers, filter]);

  const running = containers.filter((c) => c.state === "running").length;

  const act = async (container: ContainerInfo, action: "start" | "stop" | "restart" | "remove") => {
    setBusy(`${container.id}:${action}`);
    setError("");
    try {
      await api.post(`/api/v1/docker/containers/${container.id}/actions/${action}`, {});
      if (action === "remove") setRemoveTarget(null);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy("");
    }
  };

  const openLogs = async (container: ContainerInfo) => {
    setLogsTarget(container);
    setLogs("");
    setLogsBusy(true);
    try {
      const res = await api.get<{ logs: string }>(`/api/v1/docker/containers/${container.id}/logs?tail=400`);
      setLogs(res.logs || "No log output is available.");
    } catch (err) {
      setLogs(errorMessage(err));
    } finally {
      setLogsBusy(false);
    }
  };

  const openStats = async (container: ContainerInfo) => {
    setStatsTarget(container);
    setStats(null);
    setStatsBusy(true);
    try {
      const res = await api.get<ContainerStats>(`/api/v1/docker/containers/${container.id}/stats`);
      setStats(res);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setStatsBusy(false);
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Containers"
        description="Live Docker Engine state for catalog applications and any additional containers on this server."
        actions={
          <div className="flex items-center gap-2">
            <Badge tone="good">{running} running</Badge>
            <Badge tone="neutral">{containers.length} total</Badge>
            <IconButton label="Refresh containers" onClick={() => void load()}>
              <RefreshCw className="h-4 w-4" />
            </IconButton>
          </div>
        }
      />

      <ErrorBanner error={error} onDismiss={() => setError("")} />

      {unavailable ? (
        <Panel>
          <EmptyState
            icon={<ContainerIcon className="h-5 w-5" />}
            title="Docker Engine is not available"
            description="Start docker.service on this server. The DinhoOS helper manages the daemon and reports its state here."
          />
        </Panel>
      ) : (
        <>
          <div className="mb-4 flex flex-wrap items-center gap-2">
            {(["all", "running", "stopped"] as const).map((item) => (
              <button
                key={item}
                onClick={() => setFilter(item)}
                className={`rounded-full border px-3 py-1 text-xs capitalize transition ${
                  filter === item
                    ? "border-ice-500/40 bg-ice-500/15 text-ice-200"
                    : "border-ink-600/70 bg-ink-800/50 text-slate-400 hover:text-slate-200"
                }`}
              >
                {item}
              </button>
            ))}
          </div>

          <Panel bodyClassName="p-0" title="Container inventory" description="DinhoOS labels managed stacks so they are clearly distinguished.">
            {loading ? (
              <Spinner />
            ) : filtered.length === 0 ? (
              <EmptyState
                icon={<ContainerIcon className="h-5 w-5" />}
                title="No containers"
                description={filter === "all" ? "Install an application to create containers." : "No container matches this filter."}
              />
            ) : (
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Name</th>
                      <th>Image</th>
                      <th>State</th>
                      <th>Published ports</th>
                      <th>Created</th>
                      <th className="text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {filtered.map((container) => {
                      const busyHere = busy.startsWith(`${container.id}:`);
                      return (
                        <tr key={container.id}>
                          <td>
                            <div className="flex items-center gap-2">
                              <span className="truncate font-medium text-slate-200">{container.name}</span>
                              {container.managed && <Badge tone="info">managed</Badge>}
                            </div>
                            <p className="mono mt-0.5 text-[10px] text-slate-600">{container.id.slice(0, 12)}</p>
                          </td>
                          <td className="mono max-w-[260px] truncate text-xs text-slate-400">{container.image}</td>
                          <td>
                            <StatusBadge status={container.state} />
                            <p className="mt-1 max-w-[220px] truncate text-[10px] text-slate-500">{container.status}</p>
                          </td>
                          <td className="mono max-w-[220px] truncate text-[11px] text-slate-400">{container.ports || "—"}</td>
                          <td className="whitespace-nowrap text-xs text-slate-400">{dateTime(container.createdAt)}</td>
                          <td>
                            <div className="flex items-center justify-end gap-1.5">
                              {container.state === "running" ? (
                                <IconButton
                                  label="Stop"
                                  disabled={!canOperate}
                                  onClick={() => void act(container, "stop")}
                                >
                                  <Square className={`h-3.5 w-3.5 ${busyHere && busy.endsWith(":stop") ? "animate-pulse" : ""}`} />
                                </IconButton>
                              ) : (
                                <IconButton
                                  label="Start"
                                  disabled={!canOperate}
                                  onClick={() => void act(container, "start")}
                                >
                                  <Play className={`h-3.5 w-3.5 ${busyHere && busy.endsWith(":start") ? "animate-pulse" : ""}`} />
                                </IconButton>
                              )}
                              <IconButton label="Restart" disabled={!canOperate} onClick={() => void act(container, "restart")}>
                                <RotateCw className={`h-3.5 w-3.5 ${busyHere && busy.endsWith(":restart") ? "animate-spin" : ""}`} />
                              </IconButton>
                              <IconButton label="Statistics" onClick={() => void openStats(container)}>
                                <span className="text-[10px] font-semibold">%</span>
                              </IconButton>
                              <IconButton label="Logs" onClick={() => void openLogs(container)}>
                                <ScrollText className="h-3.5 w-3.5" />
                              </IconButton>
                              {isAdmin && (
                                <IconButton label="Remove container" className="text-rose-300" onClick={() => setRemoveTarget(container)}>
                                  <Trash2 className="h-3.5 w-3.5" />
                                </IconButton>
                              )}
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
        </>
      )}

      <Modal
        open={Boolean(logsTarget)}
        title={`${logsTarget?.name ?? "Container"} logs`}
        description="Last 400 lines reported by Docker Engine."
        onClose={() => setLogsTarget(null)}
        wide
      >
        {logsBusy ? (
          <Spinner label="Reading logs" />
        ) : (
          <pre className="mono max-h-[55vh] overflow-auto whitespace-pre-wrap rounded-lg border border-ink-700/60 bg-ink-950/80 p-4 text-[11px] leading-relaxed text-slate-300">
            {logs}
          </pre>
        )}
      </Modal>

      <Modal
        open={Boolean(statsTarget)}
        title={`${statsTarget?.name ?? "Container"} statistics`}
        description="One-shot resource sample from docker stats."
        onClose={() => setStatsTarget(null)}
      >
        {statsBusy ? (
          <Spinner label="Sampling container" />
        ) : stats ? (
          <dl className="grid grid-cols-2 gap-4 text-sm">
            <Stat label="CPU" value={`${stats.cpuPercent.toFixed(2)}%`} />
            <Stat label="Memory" value={`${stats.memPercent.toFixed(2)}%`} />
            <Stat label="Memory usage" value={stats.memUsage || "—"} />
            <Stat label="PIDs" value={String(stats.pids)} />
            <Stat label="Network I/O" value={stats.netIo || "—"} />
            <Stat label="Block I/O" value={stats.blockIo || "—"} />
          </dl>
        ) : (
          <p className="text-sm text-slate-400">No sample available.</p>
        )}
      </Modal>

      <Modal
        open={Boolean(removeTarget)}
        title={`Remove ${removeTarget?.name ?? "container"}`}
        description="This deletes the container. Its image and any bind-mounted data are not removed."
        onClose={() => setRemoveTarget(null)}
        footer={
          <>
            <Button onClick={() => setRemoveTarget(null)}>Cancel</Button>
            <Button
              variant="danger"
              icon={<Trash2 className="h-4 w-4" />}
              loading={Boolean(removeTarget && busy === `${removeTarget.id}:remove`)}
              onClick={() => removeTarget && void act(removeTarget, "remove")}
            >
              Remove
            </Button>
          </>
        }
      >
        <p className="text-sm text-slate-300">
          Removing a container managed by an installed application leaves its record out of sync until the application is
          restarted or reinstalled.
        </p>
      </Modal>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-lg border border-ink-700/60 bg-ink-900/50 px-3 py-2">
      <dt className="text-[10px] uppercase tracking-widest text-slate-500">{label}</dt>
      <dd className="mono mt-1 text-sm text-slate-100">{value}</dd>
    </div>
  );
}
