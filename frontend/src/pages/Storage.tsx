import { useCallback, useEffect, useMemo, useState } from "react";
import {
  Activity,
  Cpu,
  HardDrive,
  FolderTree,
  RefreshCw,
  ShieldCheck,
  Unplug,
  Wrench,
} from "lucide-react";
import { api, errorMessage } from "../lib/api";
import { bytes, percent } from "../lib/format";
import type { DiskDevice, DisksResponse, MountInfo, SmartInfo } from "../lib/types";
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
  Progress,
  Select,
  Spinner,
  TextInput,
} from "../components/ui";
import { useAuth } from "../state/AuthContext";

export default function Storage() {
  const { user } = useAuth();
  const isAdmin = user?.role === "admin";

  const [data, setData] = useState<DisksResponse | null>(null);
  const [mounts, setMounts] = useState<MountInfo[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [mountOpen, setMountOpen] = useState(false);
  const [unmountTarget, setUnmountTarget] = useState<MountInfo | null>(null);
  const [smartTarget, setSmartTarget] = useState<DiskDevice | null>(null);

  const load = useCallback(async () => {
    try {
      const [disks, mountList] = await Promise.all([
        api.get<DisksResponse>("/api/v1/storage/disks"),
        api.get<MountInfo[]>("/api/v1/storage/mounts"),
      ]);
      setData(disks);
      setMounts(mountList ?? []);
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

  const totalCapacity = useMemo(
    () => (data?.devices ?? []).reduce((sum, device) => sum + device.sizeBytes, 0),
    [data],
  );

  const unmount = async () => {
    if (!unmountTarget) return;
    setError("");
    try {
      await api.post("/api/v1/storage/unmount", { mountpoint: unmountTarget.target, confirm: true });
      setNotice(`${unmountTarget.target} unmounted.`);
      setUnmountTarget(null);
      await load();
    } catch (err) {
      setError(errorMessage(err));
    }
  };

  return (
    <div className="animate-fadeup">
      <PageHeader
        title="Storage"
        description="Physical devices, filesystems and managed mounts. Formatting and partitioning are deliberately not exposed by the dashboard."
        actions={
          <div className="flex items-center gap-2">
            <Badge tone="info">
              <HardDrive className="h-3 w-3" /> {bytes(totalCapacity)} total
            </Badge>
            <IconButton label="Refresh storage" onClick={() => void load()}>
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

      {loading ? (
        <Spinner label="Enumerating block devices" />
      ) : (
        <div className="grid gap-4 xl:grid-cols-3">
          <Panel
            className="xl:col-span-2"
            title="Block devices"
            description="Reported by lsblk. Select a whole disk to inspect SMART health."
            bodyClassName="p-0"
          >
            {!data?.devices?.length ? (
              <EmptyState
                icon={<HardDrive className="h-5 w-5" />}
                title="No block devices detected"
                description="The privileged helper reports devices through lsblk. Check that it is running."
              />
            ) : (
              <div className="divide-y divide-ink-800/70">
                {data.devices.map((device) => (
                  <DeviceRow key={device.name} device={device} onSmart={setSmartTarget} />
                ))}
              </div>
            )}
          </Panel>

          <div className="space-y-4">
            <Panel
              title="Managed mounts"
              description={`Filesystems mounted below ${data?.managedMountRoot ?? "/mnt/dinhoos"} are managed by DinhoOS.`}
              actions={
                isAdmin && (
                  <Button icon={<FolderTree className="h-4 w-4" />} onClick={() => setMountOpen(true)}>
                    Mount
                  </Button>
                )
              }
            >
              {mounts.length === 0 ? (
                <p className="text-sm text-slate-400">No mounts are currently reported.</p>
              ) : (
                <ul className="space-y-3">
                  {mounts.map((mount) => (
                    <li key={`${mount.target}-${mount.source}`} className="rounded-lg border border-ink-700/60 bg-ink-900/40 px-3 py-3">
                      <div className="flex items-start justify-between gap-2">
                        <div className="min-w-0">
                          <p className="mono truncate text-xs text-slate-200">{mount.target}</p>
                          <p className="mono truncate text-[10px] text-slate-500">
                            {mount.source} · {mount.fstype}
                            {mount.managed ? " · managed" : ""}
                          </p>
                        </div>
                        {isAdmin && mount.managed && (
                          <IconButton label="Unmount" className="text-rose-300" onClick={() => setUnmountTarget(mount)}>
                            <Unplug className="h-3.5 w-3.5" />
                          </IconButton>
                        )}
                      </div>
                      <div className="mt-2">
                        <div className="mb-1 flex items-center justify-between text-[10px] text-slate-500">
                          <span>
                            {bytes(mount.usedBytes)} of {bytes(mount.sizeBytes)}
                          </span>
                          <span>{percent(mount.usePercent, 1)}</span>
                        </div>
                        <Progress
                          value={mount.usePercent}
                          tone={mount.usePercent > 90 ? "bad" : mount.usePercent > 75 ? "warn" : "ice"}
                        />
                      </div>
                    </li>
                  ))}
                </ul>
              )}
            </Panel>

            <Panel title="Safety" description="Storage operations are intentionally conservative.">
              <ul className="space-y-2 text-xs leading-relaxed text-slate-400">
                <li className="flex gap-2">
                  <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  The helper only mounts filesystems whose type is allowlisted:{" "}
                  <span className="mono">{data?.supportedFilesystems.join(", ") || "none"}</span>.
                </li>
                <li className="flex gap-2">
                  <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  Mount targets must live under <span className="mono">{data?.managedMountRoot ?? "/mnt/dinhoos"}</span> and are
                  created with restrictive permissions.
                </li>
                <li className="flex gap-2">
                  <ShieldCheck className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
                  Formatting and repartitioning are not implemented, so the dashboard can never erase a disk.
                </li>
              </ul>
            </Panel>
          </div>
        </div>
      )}

      {mountOpen && (
        <MountModal
          data={data}
          onClose={() => setMountOpen(false)}
          onMounted={() => {
            setMountOpen(false);
            setNotice("Filesystem mounted.");
            void load();
          }}
        />
      )}

      <Modal
        open={Boolean(unmountTarget)}
        title="Unmount filesystem"
        description={`${unmountTarget?.target ?? ""} will be detached. Ensure no application is writing to it.`}
        onClose={() => setUnmountTarget(null)}
        footer={
          <>
            <Button onClick={() => setUnmountTarget(null)}>Cancel</Button>
            <Button variant="danger" icon={<Unplug className="h-4 w-4" />} onClick={() => void unmount()}>
              Unmount
            </Button>
          </>
        }
      >
        <p className="text-sm text-slate-300">The device remains intact; only the mount is removed.</p>
      </Modal>

      {smartTarget && <SmartModal device={smartTarget} onClose={() => setSmartTarget(null)} />}
    </div>
  );
}

function DeviceRow({ device, onSmart }: { device: DiskDevice; onSmart: (device: DiskDevice) => void }) {
  const used = device.fsUsePercent ?? 0;
  return (
    <div className="px-5 py-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="flex min-w-0 items-start gap-3">
          <div className="grid h-9 w-9 shrink-0 place-items-center rounded-lg border border-ink-600/70 bg-ink-800/70 text-slate-400">
            <HardDrive className="h-4 w-4" />
          </div>
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2">
              <p className="mono truncate text-sm text-slate-100">{device.path || device.name}</p>
              <Badge tone={device.type === "disk" ? "info" : "neutral"}>{device.type}</Badge>
              {device.rotational && <Badge tone="neutral">rotational</Badge>}
              {device.fstype && <Badge tone="neutral">{device.fstype}</Badge>}
            </div>
            <p className="truncate text-[11px] text-slate-500">
              {bytes(device.sizeBytes)}
              {device.model ? ` · ${device.model}` : ""}
              {device.transport ? ` · ${device.transport}` : ""}
              {device.mountpoint ? ` · mounted at ${device.mountpoint}` : ""}
            </p>
          </div>
        </div>
        {device.type === "disk" && (
          <IconButton label="SMART health" onClick={() => onSmart(device)}>
            <Activity className="h-4 w-4" />
          </IconButton>
        )}
      </div>

      {typeof device.fsUsePercent === "number" && device.fsUsePercent > 0 && (
        <div className="mt-3 pl-12">
          <div className="mb-1 flex items-center justify-between text-[10px] text-slate-500">
            <span>{percent(used, 1)} used</span>
            <span>{bytes(device.fsUsedBytes ?? 0)}</span>
          </div>
          <Progress value={used} tone={used > 90 ? "bad" : used > 75 ? "warn" : "ice"} />
        </div>
      )}

      {device.children && device.children.length > 0 && (
        <div className="mt-3 space-y-2 pl-6">
          {device.children.map((child) => (
            <div key={child.name} className="rounded-lg border border-ink-700/50 bg-ink-900/40 px-3 py-2">
              <div className="flex flex-wrap items-center gap-2">
                <span className="mono text-xs text-slate-300">{child.path || child.name}</span>
                <Badge tone="neutral">{child.type}</Badge>
                <span className="text-[10px] text-slate-500">{bytes(child.sizeBytes)}</span>
                {child.fstype && <Badge tone="info">{child.fstype}</Badge>}
                {child.mountpoint && <span className="mono text-[10px] text-slate-500">{child.mountpoint}</span>}
              </div>
              {child.fsUsePercent ? (
                <div className="mt-1.5">
                  <Progress
                    value={child.fsUsePercent}
                    tone={child.fsUsePercent > 90 ? "bad" : child.fsUsePercent > 75 ? "warn" : "ice"}
                  />
                </div>
              ) : null}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

function MountModal({
  data,
  onClose,
  onMounted,
}: {
  data: DisksResponse | null;
  onClose: () => void;
  onMounted: () => void;
}) {
  const candidates = useMemo(
    () => (data?.devices ?? []).flatMap((device) => (device.children?.length ? device.children : [device])),
    [data],
  );
  const [device, setDevice] = useState(candidates.find((c) => !c.mountpoint)?.path ?? "");
  const [mountpoint, setMountpoint] = useState("");
  const [fstype, setFstype] = useState("");
  const [confirm, setConfirm] = useState(false);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const target = mountpoint.startsWith("/")
    ? mountpoint
    : `${data?.managedMountRoot ?? "/mnt/dinhoos"}/${mountpoint || "data"}`;

  const submit = async () => {
    setError("");
    setBusy(true);
    try {
      await api.post("/api/v1/storage/mount", { device, mountpoint: target, fstype, confirm });
      onMounted();
    } catch (err) {
      setError(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Modal
      open
      title="Mount a filesystem"
      description="The device is mounted read-write at the chosen target. Nothing is formatted."
      onClose={onClose}
      footer={
        <>
          <Button onClick={onClose}>Cancel</Button>
          <Button
            variant="primary"
            loading={busy}
            disabled={!device || !fstype || !confirm}
            icon={<FolderTree className="h-4 w-4" />}
            onClick={() => void submit()}
          >
            Mount
          </Button>
        </>
      }
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      <div className="space-y-4">
        <Field label="Device">
          <Select value={device} onChange={(e) => setDevice(e.target.value)}>
            <option value="">Select a device</option>
            {candidates.map((item) => (
              <option key={item.path} value={item.path} disabled={Boolean(item.mountpoint)}>
                {item.path || item.name} · {bytes(item.sizeBytes)} {item.mountpoint ? `(mounted at ${item.mountpoint})` : ""}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Filesystem type">
          <Select value={fstype} onChange={(e) => setFstype(e.target.value)}>
            <option value="">Select a filesystem</option>
            {(data?.supportedFilesystems ?? []).map((fs) => (
              <option key={fs} value={fs}>
                {fs}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="Mount point" hint={`Resolved to ${target}`}>
          <TextInput value={mountpoint} onChange={(e) => setMountpoint(e.target.value)} placeholder="data" className="mono" />
        </Field>
        <label className="flex items-start gap-3 rounded-lg border border-amber-500/25 bg-amber-500/5 px-4 py-3 text-sm text-slate-300">
          <input
            type="checkbox"
            checked={confirm}
            onChange={(e) => setConfirm(e.target.checked)}
            className="mt-0.5 h-4 w-4 accent-amber-500"
          />
          <span>
            I understand this changes the running mount table.
            <span className="mt-0.5 block text-xs text-slate-500">
              Mounting a filesystem that is already in use elsewhere can cause data loss.
            </span>
          </span>
        </label>
      </div>
    </Modal>
  );
}

function SmartModal({ device, onClose }: { device: DiskDevice; onClose: () => void }) {
  const [info, setInfo] = useState<SmartInfo | null>(null);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    api
      .get<SmartInfo>(`/api/v1/storage/smart?device=${encodeURIComponent(device.path || device.name)}`)
      .then((res) => {
        if (!cancelled) setInfo(res);
      })
      .catch((err) => {
        if (!cancelled) setError(errorMessage(err));
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [device]);

  return (
    <Modal
      open
      title={`SMART health · ${device.path || device.name}`}
      description="Raw health data reported by smartctl through the privileged helper."
      onClose={onClose}
      wide
    >
      <ErrorBanner error={error} onDismiss={() => setError("")} />
      {loading ? (
        <Spinner label="Querying device" />
      ) : !info || !info.available ? (
        <EmptyState
          icon={<Cpu className="h-5 w-5" />}
          title="SMART data is unavailable"
          description={info?.error || "The device may be a virtual disk, or smartctl could not read it."}
        />
      ) : (
        <div className="space-y-4">
          <div className="flex flex-wrap items-center gap-2">
            <Badge tone={info.healthy === false ? "bad" : info.healthy ? "good" : "warn"}>
              {info.healthy === false ? "FAILING" : info.healthy ? "Healthy" : "Unknown"}
            </Badge>
            {typeof info.temperatureC === "number" && info.temperatureC > 0 && (
              <Badge tone={info.temperatureC > 55 ? "warn" : "neutral"}>{info.temperatureC} °C</Badge>
            )}
            {info.powerOnHours ? <Badge tone="neutral">{info.powerOnHours} power-on hours</Badge> : null}
          </div>
          <dl className="grid gap-3 text-sm sm:grid-cols-2">
            <div>
              <dt className="text-[10px] uppercase tracking-widest text-slate-500">Model</dt>
              <dd className="text-slate-200">{info.model || "—"}</dd>
            </div>
            <div>
              <dt className="text-[10px] uppercase tracking-widest text-slate-500">Serial</dt>
              <dd className="mono text-slate-200">{info.serial || "—"}</dd>
            </div>
          </dl>
          {info.attributes && info.attributes.length > 0 && (
            <div className="overflow-x-auto rounded-lg border border-ink-700/60">
              <table className="table-base">
                <thead>
                  <tr>
                    <th>ID</th>
                    <th>Attribute</th>
                    <th>Value</th>
                    <th>Worst</th>
                    <th>Threshold</th>
                    <th>Raw</th>
                  </tr>
                </thead>
                <tbody>
                  {info.attributes.map((attr) => (
                    <tr key={attr.id}>
                      <td className="mono text-xs">{attr.id}</td>
                      <td className={attr.failing ? "text-rose-300" : ""}>{attr.name}</td>
                      <td className="mono text-xs">{attr.value}</td>
                      <td className="mono text-xs">{attr.worst}</td>
                      <td className="mono text-xs">{attr.threshold}</td>
                      <td className="mono max-w-[180px] truncate text-[11px] text-slate-400">{attr.raw}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          <p className="flex items-center gap-2 text-[11px] text-slate-500">
            <Wrench className="h-3 w-3" /> SMART values are read-only; DinhoOS never issues device-modifying commands.
          </p>
        </div>
      )}
    </Modal>
  );
}
