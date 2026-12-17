import { useCallback, useEffect, useMemo, useState } from "react";
import { Download, FileText, RefreshCw, ScrollText, Search, ShieldCheck } from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { dateTime, relativeTime, titleCase } from "../lib/format";
import type { AuditEvent, ContainerInfo, JournalEntry } from "../lib/types";
import {
  Badge,
  Button,
  EmptyState,
  ErrorBanner,
  IconButton,
  PageHeader,
  Panel,
  Select,
  Spinner,
  StatusBadge,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

type Tab = "journal" | "activity" | "audit" | "docker";

export default function Logs() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";
  const [tab, setTab] = useState<Tab>("journal");
  const [error, setError] = useState("");

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Logs"
        description="Journal output, administrative activity and container logs. Audit records are append-only."
        actions={
          tab === "journal" && (
            <Badge tone="neutral">
              <ScrollText className="h-3 w-3" /> systemd journal
            </Badge>
          )
        }
      />

      <ErrorBanner error={error} onDismiss={() => setError("")} />

      <div className="mb-4 flex flex-wrap gap-1 rounded-lg border border-ink-700/60 bg-ink-850/60 p-1">
        {(
          [
            ["journal", "Journal", FileText],
            ["activity", "Activity", ScrollText],
            ["audit", "Audit", ShieldCheck],
            ["docker", "Containers", Search],
          ] as Array<[Tab, string, typeof FileText]>
        ).map(([key, label, Icon]) => {
          if (key === "audit" && !isAdmin) return null;
          return (
            <button
              key={key}
              onClick={() => setTab(key)}
              className={`flex items-center gap-2 rounded-md px-3 py-1.5 text-xs font-medium transition ${
                tab === key ? "bg-ice-500/15 text-ice-200" : "text-slate-400 hover:bg-ink-800 hover:text-slate-200"
              }`}
            >
              <Icon className="h-3.5 w-3.5" /> {label}
            </button>
          );
        })}
      </div>

      {tab === "journal" && <JournalPanel onError={setError} />}
      {tab === "activity" && <ActivityPanel onError={setError} />}
      {tab === "audit" && isAdmin && <AuditPanel onError={setError} />}
      {tab === "docker" && <DockerPanel onError={setError} />}
    </div>
  );
}

function JournalPanel({ onError }: { onError: (message: string) => void }) {
  const [entries, setEntries] = useState<JournalEntry[]>([]);
  const [loading, setLoading] = useState(true);
  const [unit, setUnit] = useState("");
  const [priority, setPriority] = useState("");
  const [lines, setLines] = useState(200);
  const [filter, setFilter] = useState("");

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const params = new URLSearchParams({ lines: String(lines) });
      if (unit.trim()) params.set("unit", unit.trim());
      if (priority) params.set("priority", priority);
      const res = await api.get<JournalEntry[]>(`/api/v1/logs/journal?${params.toString()}`);
      setEntries(res ?? []);
      onError("");
    } catch (err) {
      onError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [lines, priority, unit, onError]);

  useEffect(() => {
    void load();
  }, [load]);

  const filtered = useMemo(() => {
    const q = filter.trim().toLowerCase();
    if (!q) return entries;
    return entries.filter((entry) => entry.message.toLowerCase().includes(q) || entry.unit?.toLowerCase().includes(q));
  }, [entries, filter]);

  return (
    <Panel
      title="System journal"
      description="Read through journalctl. Priority and unit filters are applied server-side."
      actions={
        <div className="flex flex-wrap items-center gap-2">
          <TextInput
            className="w-44 py-1.5 text-xs"
            placeholder="Unit, e.g. dinhoos-core"
            value={unit}
            onChange={(e) => setUnit(e.target.value)}
          />
          <Select className="w-auto py-1.5 text-xs" value={priority} onChange={(e) => setPriority(e.target.value)}>
            <option value="">All priorities</option>
            <option value="err">Error and above</option>
            <option value="warning">Warning and above</option>
            <option value="info">Info and above</option>
          </Select>
          <Select className="w-auto py-1.5 text-xs" value={String(lines)} onChange={(e) => setLines(Number(e.target.value))}>
            {[100, 200, 500, 1000, 2000].map((value) => (
              <option key={value} value={value}>
                {value} lines
              </option>
            ))}
          </Select>
          <IconButton label="Reload journal" onClick={() => void load()}>
            <RefreshCw className="h-4 w-4" />
          </IconButton>
        </div>
      }
      bodyClassName="p-0"
    >
      <div className="border-b border-ink-700/60 px-4 py-2">
        <TextInput
          className="py-1.5 text-xs"
          placeholder="Filter loaded entries"
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
      </div>
      {loading ? (
        <Spinner label="Reading journal" />
      ) : filtered.length === 0 ? (
        <EmptyState icon={<FileText className="h-5 w-5" />} title="No journal entries" description="The journal may be empty for this filter." />
      ) : (
        <div className="max-h-[640px] overflow-auto">
          <table className="table-base">
            <thead className="sticky top-0 bg-ink-850">
              <tr>
                <th>Time</th>
                <th>Priority</th>
                <th>Unit</th>
                <th>Message</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((entry, index) => (
                <tr key={`${entry.time}-${index}`}>
                  <td className="mono whitespace-nowrap text-[10px] text-slate-500">{dateTime(entry.time)}</td>
                  <td>
                    <PriorityBadge priority={entry.priority} />
                  </td>
                  <td className="mono max-w-[160px] truncate text-[11px] text-slate-400">{entry.unit || entry.source || "—"}</td>
                  <td className="mono max-w-[640px] break-words text-[11px] text-slate-300">{entry.message}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

function PriorityBadge({ priority }: { priority: string }) {
  const level = priority.toLowerCase();
  const tone =
    ["emerg", "alert", "crit", "err", "error"].includes(level)
      ? "bad"
      : ["warning", "warn"].includes(level)
        ? "warn"
        : ["notice", "info"].includes(level)
          ? "info"
          : "neutral";
  return <Badge tone={tone}>{priority || "info"}</Badge>;
}

function ActivityPanel({ onError }: { onError: (message: string) => void }) {
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.get<AuditEvent[]>("/api/v1/logs/activity?limit=100");
      setEvents(res ?? []);
      onError("");
    } catch (err) {
      onError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [onError]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Panel
      title="Administrative activity"
      description="High-level events shown to all authenticated users."
      actions={
        <IconButton label="Reload activity" onClick={() => void load()}>
          <RefreshCw className="h-4 w-4" />
        </IconButton>
      }
      bodyClassName="p-0"
    >
      {loading ? (
        <Spinner />
      ) : events.length === 0 ? (
        <EmptyState icon={<ScrollText className="h-5 w-5" />} title="No activity yet" />
      ) : (
        <div className="divide-y divide-ink-800/70">
          {events.map((event) => (
            <div key={event.id} className="flex items-start gap-3 px-5 py-3">
              <span className={`mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full ${event.result === "success" ? "bg-emerald-400" : "bg-rose-400"}`} />
              <div className="min-w-0 flex-1">
                <p className="text-sm text-slate-200">
                  {titleCase(event.action)}
                  {event.target ? <span className="text-slate-500"> · {event.target}</span> : null}
                </p>
                <p className="text-[11px] text-slate-500">
                  {event.actor || "system"} · {relativeTime(event.time)} · {event.result}
                </p>
              </div>
            </div>
          ))}
        </div>
      )}
    </Panel>
  );
}

function AuditPanel({ onError }: { onError: (message: string) => void }) {
  const [events, setEvents] = useState<AuditEvent[]>([]);
  const [loading, setLoading] = useState(true);
  const [query, setQuery] = useState("");
  const [limit, setLimit] = useState(200);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const res = await api.get<AuditEvent[]>(`/api/v1/logs/audit?limit=${limit}`);
      setEvents(res ?? []);
      onError("");
    } catch (err) {
      onError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, [limit, onError]);

  useEffect(() => {
    void load();
  }, [load]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    if (!q) return events;
    return events.filter(
      (event) =>
        event.action.toLowerCase().includes(q) ||
        event.actor.toLowerCase().includes(q) ||
        event.target?.toLowerCase().includes(q),
    );
  }, [events, query]);

  const exportJson = () => {
    const blob = new Blob([JSON.stringify(filtered, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const anchor = document.createElement("a");
    anchor.href = url;
    anchor.download = `dinhoos-audit-${new Date().toISOString().slice(0, 19).replace(/[:T]/g, "-")}.json`;
    anchor.click();
    URL.revokeObjectURL(url);
  };

  return (
    <Panel
      title="Audit trail"
      description="Every privileged or state-changing operation, including the actor, source address and request id."
      actions={
        <div className="flex flex-wrap items-center gap-2">
          <Select className="w-auto py-1.5 text-xs" value={String(limit)} onChange={(e) => setLimit(Number(e.target.value))}>
            {[100, 200, 500, 1000].map((value) => (
              <option key={value} value={value}>
                {value} events
              </option>
            ))}
          </Select>
          <Button icon={<Download className="h-4 w-4" />} onClick={exportJson} disabled={filtered.length === 0}>
            Export
          </Button>
          <IconButton label="Reload audit" onClick={() => void load()}>
            <RefreshCw className="h-4 w-4" />
          </IconButton>
        </div>
      }
      bodyClassName="p-0"
    >
      <div className="border-b border-ink-700/60 px-4 py-2">
        <TextInput className="py-1.5 text-xs" placeholder="Filter by action, actor or target" value={query} onChange={(e) => setQuery(e.target.value)} />
      </div>
      {loading ? (
        <Spinner />
      ) : filtered.length === 0 ? (
        <EmptyState icon={<ShieldCheck className="h-5 w-5" />} title="No audit events" />
      ) : (
        <div className="max-h-[620px] overflow-auto">
          <table className="table-base">
            <thead className="sticky top-0 bg-ink-850">
              <tr>
                <th>Time</th>
                <th>Actor</th>
                <th>Action</th>
                <th>Target</th>
                <th>Result</th>
                <th>Source</th>
              </tr>
            </thead>
            <tbody>
              {filtered.map((event) => (
                <tr key={event.id}>
                  <td className="mono whitespace-nowrap text-[10px] text-slate-500">{dateTime(event.time)}</td>
                  <td className="text-xs text-slate-300">{event.actor || "system"}</td>
                  <td className="mono text-[11px] text-slate-200">{event.action}</td>
                  <td className="mono max-w-[220px] truncate text-[11px] text-slate-400">{event.target || "—"}</td>
                  <td>
                    <StatusBadge status={event.result} />
                  </td>
                  <td className="mono text-[10px] text-slate-500">{event.ip || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}

function DockerPanel({ onError }: { onError: (message: string) => void }) {
  const [containers, setContainers] = useState<ContainerInfo[]>([]);
  const [selected, setSelected] = useState("");
  const [logs, setLogs] = useState("");
  const [loading, setLoading] = useState(false);
  const [containersLoading, setContainersLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    setContainersLoading(true);
    api
      .get<ContainerInfo[]>("/api/v1/docker/containers")
      .then((list) => {
        if (cancelled) return;
        const next = list ?? [];
        setContainers(next);
        if (next[0]) setSelected(next[0].id);
        onError("");
      })
      .catch((err) => {
        if (!cancelled) onError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setContainersLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [onError]);

  const load = useCallback(async () => {
    if (!selected) return;
    setLoading(true);
    try {
      const res = await api.get<{ logs: string }>(`/api/v1/logs/docker?container=${encodeURIComponent(selected)}&tail=500`);
      setLogs(res.logs || "No log output is available.");
      onError("");
    } catch (err) {
      onError(errorMessage(err));
      setLogs("");
    } finally {
      setLoading(false);
    }
  }, [onError, selected]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Panel
      title="Container logs"
      description="Docker log output for a selected container."
      actions={
        <div className="flex items-center gap-2">
          <Select className="w-64 py-1.5 text-xs" value={selected} onChange={(e) => setSelected(e.target.value)}>
            <option value="">Select a container</option>
            {containers.map((container) => (
              <option key={container.id} value={container.id}>
                {container.name}
              </option>
            ))}
          </Select>
          <IconButton label="Reload logs" onClick={() => void load()} disabled={!selected || loading}>
            <RefreshCw className={`h-4 w-4 ${loading ? "animate-spin" : ""}`} />
          </IconButton>
        </div>
      }
    >
      {containersLoading ? (
        <Spinner label="Loading containers" />
      ) : containers.length === 0 ? (
        <EmptyState
          icon={<Search className="h-5 w-5" />}
          title="No containers"
          description="Install an application to produce container logs."
        />
      ) : loading ? (
        <Spinner label="Reading container logs" />
      ) : (
        <pre className="mono max-h-[560px] overflow-auto whitespace-pre-wrap rounded-lg border border-ink-700/60 bg-ink-950/80 p-4 text-[11px] leading-relaxed text-slate-300">
          {logs || "No output."}
        </pre>
      )}
    </Panel>
  );
}
