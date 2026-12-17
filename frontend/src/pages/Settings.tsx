import { useCallback, useEffect, useState } from "react";
import { Info, Palette, RefreshCw, Save, Settings as SettingsIcon, ShieldCheck } from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { dateTime } from "../lib/format";
import type { SettingsResponse } from "../lib/types";
import { useTheme } from "../state/ThemeContext";
import {
  Badge,
  Button,
  ErrorBanner,
  Field,
  IconButton,
  PageHeader,
  Panel,
  Spinner,
  TextArea,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

export default function SettingsPage() {
  const { user } = useAuth();
  const { themes, savedThemeIds, active, applyTheme, saveCurrent, createNavaTheme } = useTheme();
  const isAdmin = user?.role === "admin";

  const [data, setData] = useState<SettingsResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [banner, setBanner] = useState("");
  const [keep, setKeep] = useState(7);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const res = await api.get<SettingsResponse>("/api/v1/settings");
      setData(res);
      setBanner(res.settings.loginBanner);
      setKeep(res.settings.backupKeep);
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

  const dirty = Boolean(data) && (banner !== data?.settings.loginBanner || keep !== data?.settings.backupKeep);
  const savedThemeList = themes.filter((t) => savedThemeIds.includes(t.id));

  const save = async () => {
    setError("");
    setNotice("");
    setBusy(true);
    try {
      await api.put("/api/v1/settings", { loginBanner: banner, backupKeep: keep });
      setNotice("Settings saved.");
      await load();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Settings"
        description="Instance-level configuration. Runtime paths and limits are read-only and come from the DinhoOS configuration."
        actions={
          <div className="flex items-center gap-2">
            <Badge tone="info">
              <SettingsIcon className="h-3 w-3" /> {data?.readOnly.version ?? "1.0.0"}
            </Badge>
            <IconButton label="Refresh settings" onClick={() => void load()}>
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

      <Panel
        title="Themes"
        description="Visual identity for this dashboard. Save the current theme or create a new themed appearance."
        className="mb-4"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button icon={<Save className="h-4 w-4" />} onClick={() => saveCurrent()}>
              Save current theme
            </Button>
            <Button
              variant="primary"
              icon={<Palette className="h-4 w-4" />}
              onClick={() => {
                const created = createNavaTheme();
                setNotice(`Theme "${created.name}" created and applied.`);
              }}
            >
              Create Nava OS theme
            </Button>
          </div>
        }
      >
        <div className="grid gap-4 md:grid-cols-2">
          <div className="rounded-lg border border-ink-700/60 bg-ink-900/40 p-4">
            <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-slate-400">Active theme</p>
            <p className="mt-2 text-sm font-semibold text-slate-100">{active.name}</p>
            <p className="mt-1 text-xs text-slate-400">kind: {active.kind}</p>
            <div className="mt-3 flex items-center gap-2">
              <span className="h-3 w-3 rounded-full" style={{ background: active.primary }} />
              <span className="h-3 w-3 rounded-full" style={{ background: active.secondary }} />
              <span className="h-3 w-3 rounded-full" style={{ background: active.tertiary }} />
            </div>
          </div>
          <div className="rounded-lg border border-ink-700/60 bg-ink-900/40 p-4">
            <p className="text-[11px] font-semibold uppercase tracking-[0.12em] text-slate-400">Saved themes</p>
            {savedThemeList.length === 0 ? (
              <p className="mt-2 text-xs text-slate-500">No saved themes yet. Save the current theme to keep it.</p>
            ) : (
              <ul className="mt-2 space-y-2">
                {savedThemeList.map((t) => (
                  <li key={t.id} className="flex items-center justify-between gap-2 rounded-lg border border-ink-700/60 px-3 py-2">
                    <div className="min-w-0">
                      <p className="truncate text-sm text-slate-200">{t.name}</p>
                      <p className="mono text-[10px] text-slate-500">
                        {t.primary} / {t.secondary} / {t.tertiary}
                      </p>
                    </div>
                    {t.id === active.id ? (
                      <span className="badge border-ice-500/30 bg-ice-500/10 text-ice-300">active</span>
                    ) : (
                      <Button variant="ghost" onClick={() => applyTheme(t)}>
                        Apply
                      </Button>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
        </div>
      </Panel>

      {loading ? (
        <Spinner label="Loading settings" />
      ) : (
        <div className="grid gap-4 xl:grid-cols-3">
          <Panel
            className="xl:col-span-2"
            title="Instance settings"
            description="These values are stored in the DinhoOS state database."
            actions={
              isAdmin && (
                <Button variant="primary" icon={<Save className="h-4 w-4" />} loading={busy} disabled={!dirty} onClick={() => void save()}>
                  Save changes
                </Button>
              )
            }
          >
            <div className="space-y-5">
              <Field
                label="Login banner"
                hint="Shown on the sign-in page. Leave empty to hide it. Maximum 500 characters."
              >
                <TextArea
                  rows={3}
                  maxLength={500}
                  value={banner}
                  disabled={!isAdmin}
                  onChange={(e) => setBanner(e.target.value)}
                  placeholder="Authorised use only. All activity is logged."
                />
              </Field>
              <Field label="Backups to retain" hint="Between 1 and 100. Scheduled and manual backups share this retention target.">
                <TextInput
                  type="number"
                  min={1}
                  max={100}
                  className="mono w-40"
                  value={keep}
                  disabled={!isAdmin}
                  onChange={(e) => setKeep(Math.max(1, Math.min(100, Number(e.target.value) || 1)))}
                />
              </Field>
              {!isAdmin && <p className="text-xs text-slate-500">Only administrators can change these settings.</p>}
              <p className="text-[11px] text-slate-500">
                Last updated {data?.settings.updatedAt ? `${dateTime(data.settings.updatedAt)} by ${data.settings.updatedBy}` : "—"}.
              </p>
            </div>
          </Panel>

          <div className="space-y-4">
            <Panel title="Runtime configuration" description="Read-only values from the server configuration.">
              <dl className="space-y-3 text-sm">
                <ConfigRow label="Data directory" value={data?.readOnly.dataDir ?? "—"} mono />
                <ConfigRow label="Applications" value={data?.readOnly.appsDir ?? "—"} mono />
                <ConfigRow label="Catalog" value={data?.readOnly.catalogDir ?? "—"} mono />
                <ConfigRow label="Secure cookies" value={data?.readOnly.secureCookies ? "enabled" : "disabled"} />
                <ConfigRow label="Session idle limit" value={`${data?.readOnly.sessionIdleMinutes ?? 0} minutes`} />
                <ConfigRow label="Session maximum" value={`${data?.readOnly.sessionMaxHours ?? 0} hours`} />
              </dl>
            </Panel>

            <Panel title="File roots" description="The file manager is restricted to these directories.">
              {data?.readOnly?.fileRoots?.length ? (
                <ul className="space-y-2">
                  {(data.readOnly.fileRoots ?? []).map((root) => (
                    <li key={root.path} className="rounded-lg border border-ink-700/60 bg-ink-900/40 px-3 py-2">
                      <p className="text-xs text-slate-200">{root.label}</p>
                      <p className="mono truncate text-[10px] text-slate-500">{root.path}</p>
                    </li>
                  ))}
                </ul>
              ) : (
                <p className="text-sm text-slate-400">No file roots are configured.</p>
              )}
            </Panel>

            <Panel title="About" description="DinhoOS Home Server.">
              <div className="flex items-start gap-3">
                <div className="grid h-10 w-10 shrink-0 place-items-center rounded-xl border border-ice-500/25 bg-ice-500/10 text-ice-300">
                  <ShieldCheck className="h-5 w-5" />
                </div>
                <div>
                  <p className="text-sm font-semibold text-slate-100">DinhoOS {data?.readOnly.version ?? "1.0.0"}</p>
                  <p className="mt-1 text-xs leading-relaxed text-slate-400">
                    Arch Linux based home server. Backend served by dinhoos-core, privileged operations isolated in
                    dinhoos-helper over a unix socket.
                  </p>
                </div>
              </div>
              <p className="mt-4 flex items-center gap-2 text-[11px] text-slate-500">
                <Info className="h-3 w-3" /> Configuration changes are audit logged with your username and source address.
              </p>
            </Panel>
          </div>
        </div>
      )}
    </div>
  );
}

function ConfigRow({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <dt className="shrink-0 text-xs text-slate-400">{label}</dt>
      <dd className={`min-w-0 break-all text-right text-slate-200 ${mono ? "mono text-[10px]" : "text-xs"}`}>{value}</dd>
    </div>
  );
}
