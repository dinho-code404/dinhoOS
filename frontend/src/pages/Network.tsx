import { useCallback, useEffect, useMemo, useState } from "react";
import {
  ArrowRightLeft,
  CheckCircle2,
  Globe,
  Network as NetworkIcon,
  RefreshCw,
  Route,
  Send,
  ShieldAlert,
  Wifi,
  WifiOff,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import type { DiagnoseResult, NetworkApplyResult, NetworkInterface, NetworkStatus } from "../lib/types";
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

export default function Network() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";
  const canDiagnose = user?.role === "admin" || user?.role === "operator";

  const [status, setStatus] = useState<NetworkStatus | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [configTarget, setConfigTarget] = useState<NetworkInterface | null>(null);
  const [pending, setPending] = useState<NetworkApplyResult | null>(null);
  const [diagnoseOpen, setDiagnoseOpen] = useState(false);

  const load = useCallback(async () => {
    try {
      const res = await api.get<NetworkStatus>("/api/v1/network/status");
      setStatus({
        ...res,
        interfaces: (res.interfaces ?? []).map((iface) => ({ ...iface, addresses: iface.addresses ?? [] })),
        routes: res.routes ?? [],
        dns: { ...res.dns, servers: res.dns?.servers ?? [], search: res.dns?.search ?? [] },
      });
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

  const confirmPending = async () => {
    if (!pending) return;
    try {
      await api.post(`/api/v1/network/interfaces/${encodeURIComponent(pending.interface)}/confirm`, {});
      setNotice(`Network configuration on ${pending.interface} confirmed.`);
      setPending(null);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  const addressOf = (iface: NetworkInterface) => {
    const primary = iface.addresses.find((a) => a.family === "inet") ?? iface.addresses[0];
    return primary ? `${primary.address}/${primary.prefixLen}` : "no address";
  };

  const physical = useMemo(() => (status?.interfaces ?? []).filter((i) => !i.virtual), [status]);

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Network"
        description="Interface state, addressing and routing from NetworkManager. Changes use a 120 second rollback window."
        actions={
          <div className="flex items-center gap-2">
            <Badge tone={status?.linkUp ? "good" : "bad"}>
              {status?.linkUp ? <Wifi className="h-3 w-3" /> : <WifiOff className="h-3 w-3" />}
              {status?.linkUp ? "Link up" : "Link down"}
            </Badge>
            {canDiagnose && (
              <Button icon={<Send className="h-4 w-4" />} onClick={() => setDiagnoseOpen(true)}>
                Diagnose
              </Button>
            )}
            <IconButton label="Refresh network" onClick={() => void load()}>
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

      {pending && (
        <div className="mb-4 rounded-xl border border-amber-500/40 bg-amber-500/10 px-4 py-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div className="flex gap-3">
              <ShieldAlert className="mt-0.5 h-5 w-5 shrink-0 text-amber-300" />
              <div>
                <p className="text-sm font-semibold text-amber-100">Network change awaiting confirmation</p>
                <p className="mt-1 text-xs leading-relaxed text-amber-200/80">
                  {pending.message || `The previous configuration on ${pending.interface} is restored automatically at `}
                  <span className="mono">{new Date(pending.rollbackAt).toLocaleTimeString()}</span> unless you confirm now.
                </p>
              </div>
            </div>
            <Button variant="primary" icon={<CheckCircle2 className="h-4 w-4" />} onClick={() => void confirmPending()}>
              Keep configuration
            </Button>
          </div>
        </div>
      )}

      {loading ? (
        <Spinner label="Reading network state" />
      ) : !status ? (
        <Panel>
          <EmptyState
            icon={<NetworkIcon className="h-5 w-5" />}
            title="Network state is unavailable"
            description="NetworkManager may not be running, or the privileged helper is offline."
          />
        </Panel>
      ) : (
        <div className="space-y-4">
          <div className="grid gap-4 lg:grid-cols-3">
            <Panel className="lg:col-span-2" title="Interfaces" description="Physical and virtual links with current addressing." bodyClassName="p-0">
              <div className="overflow-x-auto">
                <table className="table-base">
                  <thead>
                    <tr>
                      <th>Interface</th>
                      <th>State</th>
                      <th>Addresses</th>
                      <th>MTU</th>
                      <th>Default</th>
                      <th className="text-right">Actions</th>
                    </tr>
                  </thead>
                  <tbody>
                    {status.interfaces.map((iface) => (
                      <tr key={iface.name}>
                        <td>
                          <div className="flex items-center gap-2">
                            <span className="mono font-medium text-slate-200">{iface.name}</span>
                            {iface.virtual && <Badge tone="neutral">virtual</Badge>}
                          </div>
                          <p className="mono mt-0.5 text-[10px] text-slate-600">{iface.mac || "no mac"}</p>
                        </td>
                        <td>
                          <StatusBadge status={iface.state} />
                        </td>
                        <td className="mono max-w-[260px] text-[11px] text-slate-300">
                          {iface.addresses.length === 0 ? (
                            <span className="text-slate-500">none</span>
                          ) : (
                            <div className="space-y-0.5">
                              {iface.addresses.map((addr) => (
                                <div key={`${addr.family}-${addr.address}`}>
                                  {addr.address}/{addr.prefixLen}
                                  <span className="ml-2 text-slate-600">{addr.family}</span>
                                </div>
                              ))}
                            </div>
                          )}
                        </td>
                        <td className="mono text-xs text-slate-400">{iface.mtu}</td>
                        <td>{iface.defaultRoute ? <Badge tone="info">default</Badge> : <span className="text-slate-600">—</span>}</td>
                        <td>
                          <div className="flex justify-end">
                            {isAdmin && !iface.virtual ? (
                              <IconButton label={`Configure ${iface.name}`} onClick={() => setConfigTarget(iface)}>
                                <ArrowRightLeft className="h-4 w-4" />
                              </IconButton>
                            ) : (
                              <span className="text-[10px] text-slate-600">—</span>
                            )}
                          </div>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </Panel>

            <Panel title="Summary" description="Derived from the current network state.">
              <dl className="space-y-3 text-sm">
                <SummaryRow label="Hostname" value={status.hostname} mono />
                <SummaryRow label="Primary address" value={status.primaryIp || "—"} mono />
                <SummaryRow label="Default gateway" value={status.defaultGateway || "—"} mono />
                <SummaryRow label="DNS source" value={status.dns.source || "unknown"} />
                <SummaryRow label="Link" value={status.linkUp ? "up" : "down"} />
                <SummaryRow label="Privileged helper" value={status.helperAvailable ? "available" : "unavailable"} />
                <SummaryRow label="Physical links" value={String(physical.length)} />
              </dl>
              <div className="mt-4 space-y-1.5">
                <p className="text-[10px] uppercase tracking-widest text-slate-500">DNS servers</p>
                <div className="flex flex-wrap gap-1.5">
                  {status.dns.servers.length === 0 ? (
                    <span className="text-xs text-slate-500">none configured</span>
                  ) : (
                    status.dns.servers.map((server) => (
                      <Badge key={server} tone="neutral">
                        <Globe className="h-3 w-3" /> <span className="mono">{server}</span>
                      </Badge>
                    ))
                  )}
                </div>
              </div>
            </Panel>
          </div>

          <div className="grid gap-4 lg:grid-cols-2">
            <Panel title="Routes" description="Kernel routing table." bodyClassName="p-0">
              {status.routes.length === 0 ? (
                <EmptyState icon={<Route className="h-5 w-5" />} title="No routes" />
              ) : (
                <div className="max-h-80 overflow-auto">
                  <table className="table-base">
                    <thead>
                      <tr>
                        <th>Destination</th>
                        <th>Gateway</th>
                        <th>Device</th>
                        <th>Metric</th>
                      </tr>
                    </thead>
                    <tbody>
                      {status.routes.map((route, index) => (
                        <tr key={`${route.destination}-${route.device}-${index}`}>
                          <td className="mono text-xs">{route.destination}</td>
                          <td className="mono text-xs text-slate-400">{route.gateway || "—"}</td>
                          <td className="mono text-xs">{route.device}</td>
                          <td className="mono text-xs text-slate-400">{route.metric ?? "—"}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              )}
            </Panel>

            <Panel title="Addressing" description="Interface-level address detail, including secondary addresses." bodyClassName="p-0">
              <div className="divide-y divide-ink-800/70">
                {status.interfaces.map((iface) => (
                  <div key={iface.name} className="flex items-start justify-between gap-3 px-5 py-3">
                    <div>
                      <p className="mono text-xs text-slate-200">{iface.name}</p>
                      <p className="text-[10px] text-slate-500">{addressOf(iface)}</p>
                    </div>
                    <div className="text-right text-[10px] text-slate-500">
                      <p>rx {iface.rxBytes !== undefined ? formatCounter(iface.rxBytes) : "—"}</p>
                      <p>tx {iface.txBytes !== undefined ? formatCounter(iface.txBytes) : "—"}</p>
                    </div>
                  </div>
                ))}
              </div>
            </Panel>
          </div>
        </div>
      )}

      {configTarget && (
        <ApplyModal
          iface={configTarget}
          onClose={() => setConfigTarget(null)}
          onApplied={(result) => {
            setConfigTarget(null);
            setPending(result);
            setNotice("");
            void load();
          }}
        />
      )}

      <DiagnoseModal open={diagnoseOpen} onClose={() => setDiagnoseOpen(false)} />
    </div>
  );
}

function SummaryRow({ label, value, mono = false }: { label: string; value: string; mono?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <dt className="text-xs text-slate-400">{label}</dt>
      <dd className={`min-w-0 break-all text-right text-slate-200 ${mono ? "mono text-xs" : "text-sm"}`}>{value}</dd>
    </div>
  );
}

function formatCounter(value: number): string {
  if (value >= 1024 ** 3) return `${(value / 1024 ** 3).toFixed(1)} GiB`;
  if (value >= 1024 ** 2) return `${(value / 1024 ** 2).toFixed(1)} MiB`;
  if (value >= 1024) return `${(value / 1024).toFixed(1)} KiB`;
  return `${value} B`;
}

function ApplyModal({
  iface,
  onClose,
  onApplied,
}: {
  iface: NetworkInterface;
  onClose: () => void;
  onApplied: (result: NetworkApplyResult) => void;
}) {
  const [method, setMethod] = useState<"auto" | "manual">("auto");
  const [address, setAddress] = useState("");
  const [gateway, setGateway] = useState("");
  const [dns, setDns] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      const result = await api.put<NetworkApplyResult>(`/api/v1/network/interfaces/${encodeURIComponent(iface.name)}`, {
        method,
        address,
        gateway,
        dns: dns
          .split(/[\s,]+/)
          .map((item) => item.trim())
          .filter(Boolean),
        confirm,
      });
      onApplied(result);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title={`Configure ${iface.name}`}
      description="Changes are applied immediately. If you lose connectivity, the helper restores the previous configuration after the rollback window."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={!confirm || (method === "manual" && !address)}
            onClick={() => void submit()}
          >
            Apply configuration
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <div className="rounded-lg border border-ink-700/60 bg-ink-900/50 px-3 py-2 text-xs text-slate-400">
          Current address: <span className="mono text-slate-200">{iface.addresses.map((a) => `${a.address}/${a.prefixLen}`).join(", ") || "none"}</span>
        </div>
        <Field label="Method">
          <Select value={method} onChange={(e) => setMethod(e.target.value as "auto" | "manual")}>
            <option value="auto">Automatic (DHCP)</option>
            <option value="manual">Manual (static)</option>
          </Select>
        </Field>
        {method === "manual" && (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Address" hint="CIDR, for example 192.168.1.10/24">
              <TextInput className="mono" value={address} onChange={(e) => setAddress(e.target.value)} placeholder="192.168.1.10/24" />
            </Field>
            <Field label="Gateway">
              <TextInput className="mono" value={gateway} onChange={(e) => setGateway(e.target.value)} placeholder="192.168.1.1" />
            </Field>
          </div>
        )}
        <Field label="DNS servers" hint="Space or comma separated. Blank leaves DNS unchanged.">
          <TextInput className="mono" value={dns} onChange={(e) => setDns(e.target.value)} placeholder="1.1.1.1 9.9.9.9" />
        </Field>
        <label className="flex items-start gap-3 rounded-lg border border-amber-500/25 bg-amber-500/5 px-4 py-3 text-sm text-slate-300">
          <input
            type="checkbox"
            checked={confirm}
            onChange={(e) => setConfirm(e.target.checked)}
            className="mt-0.5 h-4 w-4 accent-amber-500"
          />
          <span>
            I understand I may lose access to this dashboard.
            <span className="mt-0.5 block text-xs text-slate-500">
              Use the Keep configuration button within the rollback window if the change works.
            </span>
          </span>
        </label>
      </div>
    </Modal>
  );
}

function DiagnoseModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [target, setTarget] = useState("1.1.1.1");
  const [count, setCount] = useState(4);
  const [result, setResult] = useState<DiagnoseResult | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const run = async () => {
    setError("");
    setBusy(true);
    setResult(null);
    try {
      const res = await api.post<DiagnoseResult>("/api/v1/network/diagnose", { target, count });
      setResult(res);
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open={open}
      title="Network diagnosis"
      description="Runs a bounded ICMP check through the privileged helper."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Close</Button>
          <Button variant="primary" loading={busy} icon={<Send className="h-4 w-4" />} onClick={() => void run()}>
            Run check
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="grid gap-4 sm:grid-cols-[1fr_120px]">
        <Field label="Target" hint="Hostname or IP address">
          <TextInput className="mono" value={target} onChange={(e) => setTarget(e.target.value)} />
        </Field>
        <Field label="Packets">
          <TextInput
            className="mono"
            type="number"
            min={1}
            max={10}
            value={count}
            onChange={(e) => setCount(Math.max(1, Math.min(10, Number(e.target.value) || 4)))}
          />
        </Field>
      </div>
      {result && (
        <div className="mt-4 space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={result.reachable ? "good" : "bad"}>{result.reachable ? "reachable" : "unreachable"}</Badge>
            <Badge tone="neutral">
              {result.packetsReceived}/{result.packetsSent} replies
            </Badge>
            <Badge tone="neutral">{result.packetLossPercent.toFixed(0)}% loss</Badge>
            {result.reachable && <Badge tone="info">{result.avgLatencyMs.toFixed(1)} ms avg</Badge>}
          </div>
          {result.output && (
            <pre className="mono max-h-56 overflow-auto whitespace-pre-wrap rounded-lg border border-ink-700/60 bg-ink-950/80 p-3 text-[11px] text-slate-300">
              {result.output}
            </pre>
          )}
        </div>
      )}
    </Modal>
  );
}
