import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ArrowUpCircle,
  Boxes,
  Download,
  ExternalLink,
  Filter,
  Play,
  RefreshCw,
  RotateCw,
  ScrollText,
  Search,
  Square,
  Trash2,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { dateTime } from "../lib/format";
import type { AppEnvStatus, AppView } from "../lib/types";
import { appIcon } from "../lib/icons";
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
  Spinner,
  StatusBadge,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

interface CatalogResponse {
  apps: AppView[];
  catalogErrors: string[];
}

export default function Apps() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";
  const canOperate = user?.role === "admin" || user?.role === "operator";

  const [apps, setApps] = useState<AppView[]>([]);
  const [catalogErrors, setCatalogErrors] = useState<string[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [query, setQuery] = useState("");
  const [category, setCategory] = useState("all");
  const [busy, setBusy] = useState<string>("");
  const [installTarget, setInstallTarget] = useState<AppView | null>(null);
  const [uninstallTarget, setUninstallTarget] = useState<AppView | null>(null);
  const [logsTarget, setLogsTarget] = useState<AppView | null>(null);
  const [logs, setLogs] = useState("");
  const [logsBusy, setLogsBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const res = await api.get<CatalogResponse>("/api/v1/apps");
      setApps((res.apps ?? []).map((app) => ({ ...app, env: app.env ?? [], containers: app.containers ?? [] })));
      setCatalogErrors(res.catalogErrors ?? []);
      setError("");
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(load, 20000);
    return () => window.clearInterval(timer);
  }, [load]);

  const categories = useMemo(() => {
    const set = new Set(apps.map((a) => a.manifest.category));
    return ["all", ...Array.from(set).sort()];
  }, [apps]);

  const filtered = useMemo(() => {
    const q = query.trim().toLowerCase();
    return apps.filter((app) => {
      const matchesCategory = category === "all" || app.manifest.category === category;
      const matchesQuery =
        !q ||
        app.manifest.name.toLowerCase().includes(q) ||
        app.manifest.description.toLowerCase().includes(q) ||
        app.manifest.id.includes(q);
      return matchesCategory && matchesQuery;
    });
  }, [apps, category, query]);

  const installedCount = apps.filter((a) => a.installed).length;

  const act = async (app: AppView, action: "start" | "stop" | "restart" | "update") => {
    setBusy(`${app.manifest.id}:${action}`);
    setError("");
    setNotice("");
    try {
      if (action === "update") {
        await api.post(`/api/v1/apps/${app.manifest.id}/update`, {});
        setNotice(`${app.manifest.name} was updated to ${app.manifest.version}.`);
      } else {
        await api.post(`/api/v1/apps/${app.manifest.id}/actions/${action}`, {});
        setNotice(`${app.manifest.name}: ${action} completed.`);
      }
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy("");
    }
  };

  const openLogs = async (app: AppView) => {
    setLogsTarget(app);
    setLogs("");
    setLogsBusy(true);
    try {
      const res = await api.get<{ logs: string }>(`/api/v1/apps/${app.manifest.id}/logs?tail=400`);
      setLogs(res.logs || "No log output is available.");
    } catch (err) {
      setLogs(errorMessage(err));
    } finally {
      setLogsBusy(false);
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Applications"
        description="Install self-hosted software from the signed DinhoOS catalog. Compose files are generated from validated manifests."
        actions={
          <div className="flex items-center gap-2">
            <Badge tone="info">
              <Boxes className="h-3 w-3" /> {apps.length} catalogued
            </Badge>
            <Badge tone="good">{installedCount} installed</Badge>
            <IconButton label="Refresh catalog" onClick={() => void load()}>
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
      {catalogErrors.length > 0 && (
        <div className="mb-4 rounded-lg border border-amber-500/30 bg-amber-500/10 px-4 py-3 text-xs text-amber-200">
          <p className="font-semibold">Some manifests were rejected and are not installable:</p>
          <ul className="mt-1 list-inside list-disc space-y-0.5">
            {catalogErrors.map((item) => (
              <li key={item}>{item}</li>
            ))}
          </ul>
        </div>
      )}

      <div className="mb-5 flex flex-wrap items-center gap-3">
        <div className="relative min-w-[248px] flex-1">
          <Search className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-slate-500" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search applications"
            className="input pl-9"
          />
        </div>
        <div className="flex items-center gap-2 overflow-x-auto">
          <Filter className="h-4 w-4 shrink-0 text-slate-500" />
          {categories.map((item) => (
            <button
              key={item}
              onClick={() => setCategory(item)}
              className={`whitespace-nowrap rounded-full border px-3 py-1 text-xs capitalize transition ${
                category === item
                  ? "border-ice-500/40 bg-ice-500/15 text-ice-200"
                  : "border-ink-600/70 bg-ink-800/50 text-slate-400 hover:text-slate-200"
              }`}
            >
              {item}
            </button>
          ))}
        </div>
      </div>

      {loading ? (
        <Spinner label="Loading application catalog" />
      ) : filtered.length === 0 ? (
        <Panel>
          <EmptyState
            icon={<Boxes className="h-5 w-5" />}
            title="No applications match this filter"
            description="Adjust the search term or category to see more of the catalog."
          />
        </Panel>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 xl:grid-cols-3">
          {filtered.map((app) => {
            const Icon = appIcon(app.manifest.icon);
            const busyHere = busy.startsWith(`${app.manifest.id}:`);
            return (
              <article key={app.manifest.id} className="panel flex flex-col">
                <div className="flex items-start gap-3 border-b border-ink-700/60 px-5 py-4">
                  <div className="grid h-10 w-10 shrink-0 place-items-center rounded-xl border border-ice-500/20 bg-ice-500/10 text-ice-300">
                    <Icon className="h-5 w-5" />
                  </div>
                  <div className="min-w-0 flex-1">
                    <div className="flex items-start justify-between gap-2">
                      <h3 className="truncate text-sm font-semibold text-slate-100">{app.manifest.name}</h3>
                      <StatusBadge status={app.status} />
                    </div>
                    <p className="mt-1 text-[11px] text-slate-500">
                      v{app.manifest.version} · {app.manifest.category}
                      {app.manifest.maintainer ? ` · ${app.manifest.maintainer}` : ""}
                    </p>
                  </div>
                </div>

                <div className="flex-1 px-5 py-4">
                  <p className="text-sm leading-relaxed text-slate-400">{app.manifest.description}</p>
                  {app.installed && app.install && (
                    <p className="mt-2 text-[11px] text-slate-500">
                      Installed {dateTime(app.install.installedAt)}
                      {app.updateAvailable ? " · update available" : ""}
                    </p>
                  )}
                  {app.installed && app.manifest.notes && (
                    <p className="mt-3 whitespace-pre-line rounded-lg border border-ink-700/50 bg-ink-900/50 px-3 py-2 text-[11px] leading-relaxed text-slate-400">
                      {app.manifest.notes}
                    </p>
                  )}
                  {app.installed && app.env.some((env) => env.required && !env.configured) && (
                    <p className="mt-2 text-[11px] text-amber-300">
                      Missing required configuration:{" "}
                      {app.env
                        .filter((env) => env.required && !env.configured)
                        .map((env) => env.name)
                        .join(", ")}
                    </p>
                  )}
                </div>

                <div className="flex flex-wrap items-center gap-2 border-t border-ink-700/60 px-5 py-3">
                  {!app.installed ? (
                    <Button
                      variant="primary"
                      icon={<Download className="h-4 w-4" />}
                      disabled={!canOperate}
                      onClick={() => setInstallTarget(app)}
                    >
                      Install
                    </Button>
                  ) : (
                    <>
                      {app.status === "running" ? (
                        <Button
                          icon={<Square className="h-4 w-4" />}
                          loading={busyHere && busy.endsWith(":stop")}
                          disabled={!canOperate}
                          onClick={() => void act(app, "stop")}
                        >
                          Stop
                        </Button>
                      ) : (
                        <Button
                          variant="primary"
                          icon={<Play className="h-4 w-4" />}
                          loading={busyHere && busy.endsWith(":start")}
                          disabled={!canOperate}
                          onClick={() => void act(app, "start")}
                        >
                          Start
                        </Button>
                      )}
                      <IconButton
                        label="Restart"
                        disabled={!canOperate}
                        onClick={() => void act(app, "restart")}
                      >
                        <RotateCw className={`h-4 w-4 ${busyHere && busy.endsWith(":restart") ? "animate-spin" : ""}`} />
                      </IconButton>
                      {app.updateAvailable && (
                        <Button
                          icon={<ArrowUpCircle className="h-4 w-4" />}
                          disabled={!canOperate}
                          onClick={() => void act(app, "update")}
                        >
                          Update
                        </Button>
                      )}
                      <IconButton label="Container logs" onClick={() => void openLogs(app)}>
                        <ScrollText className="h-4 w-4" />
                      </IconButton>
                      {isAdmin && (
                        <IconButton
                          label="Uninstall"
                          className="ml-auto text-rose-300"
                          onClick={() => setUninstallTarget(app)}
                        >
                          <Trash2 className="h-4 w-4" />
                        </IconButton>
                      )}
                    </>
                  )}
                  {!app.installed && app.manifest.website && (
                    <a
                      href={app.manifest.website}
                      target="_blank"
                      rel="noreferrer"
                      className="ml-auto inline-flex items-center gap-1 text-[11px] text-slate-500 hover:text-ice-300"
                    >
                      Website <ExternalLink className="h-3 w-3" />
                    </a>
                  )}
                </div>
                {app.containers && app.containers.length > 0 && (
                  <div className="border-t border-ink-800/70 px-5 py-2 text-[10px] uppercase tracking-widest text-slate-600">
                    {app.containers.length} container{app.containers.length === 1 ? "" : "s"}
                  </div>
                )}
              </article>
            );
          })}
        </div>
      )}

      {installTarget && (
        <InstallModal
          app={installTarget}
          onClose={() => setInstallTarget(null)}
          onInstalled={() => {
            setInstallTarget(null);
            setNotice(`${installTarget.manifest.name} installed.`);
            void load();
          }}
        />
      )}

      {uninstallTarget && (
        <UninstallModal
          app={uninstallTarget}
          onClose={() => setUninstallTarget(null)}
          onDone={(removed) => {
            setUninstallTarget(null);
            setNotice(
              `${uninstallTarget.manifest.name} uninstalled${removed ? " and its data was deleted" : "; data was preserved"}.`,
            );
            void load();
          }}
        />
      )}

      <Modal
        open={Boolean(logsTarget)}
        title={`${logsTarget?.manifest.name ?? "Application"} logs`}
        description="Latest container output generated by Docker Compose."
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
    </div>
  );
}

function InstallModal({
  app,
  onClose,
  onInstalled,
}: {
  app: AppView;
  onClose: () => void;
  onInstalled: () => void;
}) {
  const [values, setValues] = useState<Record<string, string>>(() => {
    const initial: Record<string, string> = {};
    for (const env of app.env) {
      if (env.hasDefault && !env.secret) initial[env.name] = "";
    }
    return initial;
  });
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const secret = (env: AppEnvStatus) => env.secret;
  const required = (env: AppEnvStatus) => env.required && !env.configured;

  const submit = async () => {
    setError("");
    const missing = app.env.filter((env) => required(env) && !values[env.name]?.trim());
    if (missing.length > 0) {
      setError(`Provide values for: ${missing.map((m) => m.name).join(", ")}`);
      return;
    }
    setBusy(true);
    try {
      const env: Record<string, string> = {};
      for (const [key, value] of Object.entries(values)) {
        if (value.trim()) env[key] = value;
      }
      await api.post(`/api/v1/apps/${app.manifest.id}/install`, { env });
      onInstalled();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={`Install ${app.manifest.name}`}
      description={`Version ${app.manifest.version}. Generated Compose files never include host paths or privileged mode.`}
      onClose={onClose}
      wide
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button variant="primary" loading={busy} icon={<Download className="h-4 w-4" />} onClick={() => void submit()}>
            Install
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      {app.manifest.notes && (
        <p className="mb-4 whitespace-pre-line rounded-lg border border-ink-700/60 bg-ink-900/60 px-4 py-3 text-xs leading-relaxed text-slate-400">
          {app.manifest.notes}
        </p>
      )}
      <div className="space-y-4">
        {app.env.length === 0 && (
          <p className="text-sm text-slate-400">This application needs no configuration before installation.</p>
        )}
        {app.env.map((env) => (
          <Field
            key={env.name}
            label={env.name}
            hint={[env.description, env.required ? "Required" : "Optional", env.configured ? "Already configured" : "", env.hasDefault ? "Blank keeps the manifest default" : ""]
              .filter(Boolean)
              .join(" · ")}
          >
            <TextInput
              className="mono"
              type={secret(env) ? "password" : "text"}
              autoComplete="off"
              placeholder={env.configured ? "•••••• (configured)" : env.hasDefault ? "manifest default" : ""}
              value={values[env.name] ?? ""}
              onChange={(e) => setValues((prev) => ({ ...prev, [env.name]: e.target.value }))}
            />
          </Field>
        ))}
      </div>
    </Modal>
  );
}

function UninstallModal({
  app,
  onClose,
  onDone,
}: {
  app: AppView;
  onClose: () => void;
  onDone: (removed: boolean) => void;
}) {
  const [confirm, setConfirm] = useState("");
  const [removeData, setRemoveData] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.post(`/api/v1/apps/${app.manifest.id}/uninstall`, { confirm, removeData });
      onDone(removeData);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={`Uninstall ${app.manifest.name}`}
      description="Containers and generated Compose files are removed. Application data is preserved unless you explicitly delete it."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="danger"
            loading={busy}
            disabled={confirm !== app.manifest.id}
            icon={<Trash2 className="h-4 w-4" />}
            onClick={() => void submit()}
          >
            Uninstall
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <Field label="Type the application id to confirm" hint={app.manifest.id}>
          <TextInput className="mono" value={confirm} onChange={(e) => setConfirm(e.target.value)} />
        </Field>
        <label className="flex items-start gap-3 rounded-lg border border-rose-500/20 bg-rose-500/5 px-4 py-3 text-sm text-slate-300">
          <input
            type="checkbox"
            checked={removeData}
            onChange={(e) => setRemoveData(e.target.checked)}
            className="mt-0.5 h-4 w-4 accent-rose-500"
          />
          <span>
            Permanently delete application data
            <span className="mt-0.5 block text-xs text-slate-500">
              {app.install?.dataDir ?? "The app data directory"} will be removed. This cannot be undone.
            </span>
          </span>
        </label>
      </div>
    </Modal>
  );
}
