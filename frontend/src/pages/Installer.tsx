import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import {
  CheckCircle2,
  ChevronLeft,
  ChevronRight,
  ClipboardCheck,
  Cpu,
  Database,
  Globe,
  HardDrive,
  Languages,
  ListChecks,
  MonitorCog,
  Network as NetworkIcon,
  Package,
  Power,
  RefreshCw,
  Server,
  Settings,
  ShieldCheck,
  User,
} from "lucide-react";
import {
  Badge,
  Button,
  ErrorBanner,
  Field,
  KeyValue,
  Panel,
  Select,
  TextArea,
  TextInput,
  Toggle,
} from "../components/ui";
import { bytes } from "../lib/format";

/*
 * DinhoOS web installer wizard (steps 01-16).
 *
 * This page is served by `dinhoos-installer --web` and talks to its API:
 * hardware, disks, locales, timezones and network interfaces come from the
 * machine running the installer, and "Install" runs the real installer
 * core after the operator types the exact ERASE confirmation. Nothing here
 * is simulated; if the API is unreachable the page says so.
 */

type Disk = {
  path: string;
  sizeBytes: number;
  model: string;
  rotational: boolean;
  mounted: boolean;
  mountedFrom?: string;
  meetsMinimumSize: boolean;
};

type Iface = {
  name: string;
  mac: string;
  driver?: string;
  wireless: boolean;
  loopback: boolean;
  up: boolean;
  ipv4: string[];
  ipv6: string[];
};

type Hardware = {
  hostname: string;
  cpuModel: string;
  logicalCpus: number;
  ramTotalBytes: number;
  ramAvailableBytes: number;
  firmware: string;
  secureBoot: string;
  gpus: string[];
  disks: Disk[];
  network: Iface[];
};

type ServiceDef = { id: string; label: string; units: string[] };
type PackageDef = { id: string; package: string; label: string };
type Options = {
  modes: { id: string; label: string; description: string }[];
  filesystems: string[];
  storage: { id: string; label: string; supported: boolean; note: string }[];
  services: ServiceDef[];
  packages: PackageDef[];
  virtualization: { packages: string[]; units: string[] };
};

type Status = { state: string; lines: string[]; error: string; dryRun: boolean };

const STEPS = [
  { n: "01", title: "Welcome", icon: Server, desc: "DinhoOS bilan tanishuv" },
  { n: "02", title: "Language & Region", icon: Languages, desc: "Til, davlat, vaqt zonasi" },
  { n: "03", title: "Hardware Detection", icon: Cpu, desc: "CPU, RAM, GPU, NIC, BIOS/UEFI" },
  { n: "04", title: "Installation Mode", icon: Settings, desc: "Standard, Minimal, Custom" },
  { n: "05", title: "Disk Configuration", icon: HardDrive, desc: "Disk, partition, filesystem" },
  { n: "06", title: "Storage Setup", icon: Database, desc: "RAID, LVM, ZFS (qo'llab-quvvatlansa)" },
  { n: "07", title: "Network Configuration", icon: NetworkIcon, desc: "Ethernet, DHCP, Static IP, VLAN" },
  { n: "08", title: "Hostname & Domain", icon: Globe, desc: "Server nomi va domain" },
  { n: "09", title: "Administrator Account", icon: User, desc: "Admin username va password" },
  { n: "10", title: "Security Setup", icon: ShieldCheck, desc: "SSH, firewall, Secure Boot holati" },
  { n: "11", title: "System Services", icon: ListChecks, desc: "Kerakli server xizmatlari" },
  { n: "12", title: "Virtualization", icon: MonitorCog, desc: "KVM, libvirt va virtual networking" },
  { n: "13", title: "Package Selection", icon: Package, desc: "Kerakli paketlar va utilitalar" },
  { n: "14", title: "Review Configuration", icon: ClipboardCheck, desc: "Barcha sozlamalarni tekshirish" },
  { n: "15", title: "Installation Progress", icon: RefreshCw, desc: "O'rnatish jarayoni va loglar" },
  { n: "16", title: "Installation Complete", icon: CheckCircle2, desc: "Reboot va birinchi ishga tushirish" },
] as const;

function apiBase(): string {
  const param = new URLSearchParams(window.location.search).get("api");
  if (param) return param.replace(/\/$/, "");
  // Same origin when the Go server serves this page (port 8081);
  // the Vite dev server proxies nothing, so talk to 8081 directly.
  return window.location.port === "8081" ? "" : "http://127.0.0.1:8081";
}

async function inst<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${apiBase()}${path}`, {
    ...init,
    headers: { "Content-Type": "application/json", ...(init?.headers ?? {}) },
  });
  const text = await res.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = text;
  }
  if (!res.ok) {
    const message =
      data && typeof data === "object" && "error" in data
        ? String((data as { error: unknown }).error)
        : `installer API answered HTTP ${res.status}`;
    throw new Error(message);
  }
  return data as T;
}

type Wizard = {
  mode: string;
  locale: string;
  timezone: string;
  disk: string;
  filesystem: string;
  storage: string;
  netMode: string;
  netInterface: string;
  netAddress: string;
  netGateway: string;
  netDNS: string;
  hostname: string;
  domain: string;
  username: string;
  fullName: string;
  password: string;
  confirmPassword: string;
  sshKey: string;
  ssh: boolean;
  firewall: boolean;
  services: Record<string, boolean>;
  virtualization: boolean;
  packages: string[];
  confirmation: string;
};

const initialWizard: Wizard = {
  mode: "standard",
  locale: "en_US.UTF-8",
  timezone: "UTC",
  disk: "",
  filesystem: "ext4",
  storage: "single",
  netMode: "dhcp",
  netInterface: "",
  netAddress: "",
  netGateway: "",
  netDNS: "1.1.1.1",
  hostname: "dinhoos",
  domain: "",
  username: "admin",
  fullName: "DinhoOS Administrator",
  password: "",
  confirmPassword: "",
  sshKey: "",
  ssh: true,
  firewall: true,
  services: { dashboard: true, docker: true, ssh: true, firewall: true, network: true, timesync: true },
  virtualization: false,
  packages: [],
  confirmation: "",
};

function payload(w: Wizard) {
  return {
    mode: w.mode,
    locale: w.locale,
    timezone: w.timezone,
    disk: w.disk,
    filesystem: w.filesystem,
    storage: w.storage,
    network: {
      mode: w.netMode,
      interface: w.netInterface,
      address: w.netAddress,
      gateway: w.netGateway,
      dns: w.netDNS.split(",").map((s) => s.trim()).filter(Boolean),
    },
    hostname: w.hostname,
    domain: w.domain,
    admin: { username: w.username, fullName: w.fullName, password: w.password, sshKey: w.sshKey },
    security: { ssh: w.ssh, firewall: w.firewall },
    services: w.services,
    virtualization: w.virtualization,
    packages: w.packages,
    confirmation: w.confirmation,
  };
}

export default function Installer() {
  const [step, setStep] = useState(0);
  const [wizard, setWizard] = useState<Wizard>(initialWizard);
  const [hardware, setHardware] = useState<Hardware | null>(null);
  const [options, setOptions] = useState<Options | null>(null);
  const [locales, setLocales] = useState<string[]>([]);
  const [localeSource, setLocaleSource] = useState("");
  const [timezones, setTimezones] = useState<string[]>([]);
  const [tzSource, setTzSource] = useState("");
  const [network, setNetwork] = useState<Iface[]>([]);
  const [defaultRoute, setDefaultRoute] = useState("");
  const [apiError, setApiError] = useState("");
  const [loading, setLoading] = useState(true);
  const [validation, setValidation] = useState<{ valid: boolean; problems: string[]; plan: string[] } | null>(null);
  const [status, setStatus] = useState<Status | null>(null);
  const [actionError, setActionError] = useState("");
  const [rebootNote, setRebootNote] = useState("");
  const [reviewNonce, setReviewNonce] = useState(0);
  const logRef = useRef<HTMLPreElement>(null);

  const set = <K extends keyof Wizard>(key: K, value: Wizard[K]) =>
    setWizard((w) => ({ ...w, [key]: value }));

  const loadAll = useCallback(async () => {
    setLoading(true);
    setApiError("");
    try {
      const [hw, opts, loc, tz, net] = await Promise.all([
        inst<Hardware>("/api/hardware"),
        inst<Options>("/api/options"),
        inst<{ locales: string[]; source: string }>("/api/locales"),
        inst<{ timezones: string[]; source: string }>("/api/timezones"),
        inst<{ interfaces: Iface[]; defaultRoute: string }>("/api/network"),
      ]);
      setHardware(hw);
      setOptions(opts);
      setLocales(loc.locales);
      setLocaleSource(loc.source);
      setTimezones(tz.timezones);
      setTzSource(tz.source);
      setNetwork(net.interfaces);
      setDefaultRoute(net.defaultRoute);
      const firstIface = net.interfaces.find((i) => !i.loopback)?.name ?? "";
      setWizard((w) => (w.netInterface ? w : { ...w, netInterface: firstIface }));
      const poll = await inst<Status>("/api/install/status").catch(() => null);
      if (poll) setStatus(poll);
    } catch (err) {
      setApiError(
        `${err instanceof Error ? err.message : String(err)} — start the API with: dinhoos-installer --web --web-root <built-web-dir>`,
      );
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  // Poll install progress on step 15.
  useEffect(() => {
    if (step !== 14) return;
    let stopped = false;
    const tick = async () => {
      try {
        const next = await inst<Status>("/api/install/status");
        if (!stopped) setStatus(next);
      } catch {
        /* keep polling quietly */
      }
    };
    void tick();
    const id = window.setInterval(tick, 1500);
    return () => {
      stopped = true;
      window.clearInterval(id);
    };
  }, [step]);

  useEffect(() => {
    logRef.current?.scrollTo({ top: logRef.current.scrollHeight });
  }, [status?.lines.length]);

  // Validate when the review step opens.
  useEffect(() => {
    if (step !== 13) return;
    let live = true;
    (async () => {
      try {
        const res = await inst<{ valid: boolean; problems: string[]; plan: string[] }>("/api/validate", {
          method: "POST",
          body: JSON.stringify(payload(wizard)),
        });
        if (live) setValidation(res);
      } catch (err) {
        if (live) setActionError(err instanceof Error ? err.message : String(err));
      }
    })();
    return () => {
      live = false;
    };
    // wizard is intentionally read once when entering the step (or on refresh).
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [step, reviewNonce]);

  const disks: Disk[] = hardware?.disks ?? [];
  const expectedPhrase = wizard.disk ? `ERASE ${wizard.disk}` : "";

  const startInstall = async () => {
    setActionError("");
    try {
      await inst("/api/install", { method: "POST", body: JSON.stringify(payload(wizard)) });
      setStep(14);
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    }
  };

  const reboot = async () => {
    setActionError("");
    try {
      const res = await inst<{ rebooting: boolean; dryRun?: boolean }>("/api/reboot", { method: "POST" });
      setRebootNote(
        res.dryRun
          ? "Dry-run mode: reboot command was not executed."
          : "Reboot command sent. The system will restart into the installed DinhoOS.",
      );
    } catch (err) {
      setActionError(err instanceof Error ? err.message : String(err));
    }
  };

  const applyMode = (mode: string) => {
    setWizard((w) => {
      const base = { ...w, mode };
      if (mode === "standard") {
        return {
          ...base,
          services: { dashboard: true, docker: true, ssh: true, firewall: true, network: true, timesync: true },
          virtualization: false,
          packages: [],
          ssh: true,
          firewall: true,
        };
      }
      if (mode === "minimal") {
        return {
          ...base,
          services: { dashboard: false, docker: false, ssh: true, firewall: true, network: true, timesync: true },
          virtualization: false,
          packages: [],
        };
      }
      return base;
    });
  };

  const nextGuard = (): string => {
    if (step === 4 && !wizard.disk) return "Select a target disk first (step 05).";
    if (step === 4 && disks.find((d) => d.path === wizard.disk)?.mounted)
      return "That disk is currently mounted; choose an unmounted disk.";
    if (step === 8) {
      if (wizard.password !== wizard.confirmPassword) return "Passwords do not match.";
      if (wizard.password.length < 12) return "Password must be at least 12 characters (the installer core checks more rules).";
    }
    if (step === 6 && wizard.netMode === "static") {
      if (!wizard.netInterface) return "Choose a network interface for the static address.";
      if (!wizard.netAddress.includes("/")) return "Static address must be CIDR, for example 192.168.1.50/24.";
      if (!wizard.netGateway) return "Enter the default gateway.";
    }
    return "";
  };

  const goNext = () => {
    const problem = nextGuard();
    setActionError(problem);
    if (!problem) setStep((s) => Math.min(s + 1, 15));
  };

  const renderStep = (): ReactNode => {
    switch (step) {
      case 0:
        return (
          <div className="space-y-4">
            <p className="text-sm leading-6 text-slate-300">
              DinhoOS — uy serveri uchun Arch Linux asosidagi tizim. Bu usta (wizard) kompyuteringdagi
              haqiqiy iron, disk va tarmoqni o‘qiydi, sozlamalaringizni tekshiradi va
              <span className="text-slate-100"> tasdiqlaganingizdan keyin</span> o‘rnatishni boshlaydi.
              Hech narsa o‘zi diskni formatlamaydi — oxirgi bosqichda siz <span className="mono text-slate-100">ERASE /dev/…</span> yozasiz.
            </p>
            <div className="grid gap-3 sm:grid-cols-3">
              <div className="rounded-lg border border-[var(--d-border)] p-4">
                <div className="text-sm font-medium text-slate-100">16 bosqich</div>
                <p className="mt-1 text-xs text-slate-400">Til → iron → disk → tarmoq → hisob → xavfsizlik → o‘rnatish</p>
              </div>
              <div className="rounded-lg border border-[var(--d-border)] p-4">
                <div className="text-sm font-medium text-slate-100">Haqiqiy ma’lumot</div>
                <p className="mt-1 text-xs text-slate-400">CPU, RAM, disklar va interfeyslar shu mashinadan o‘qiladi.</p>
              </div>
              <div className="rounded-lg border border-[var(--d-border)] p-4">
                <div className="text-sm font-medium text-slate-100">Tekshiruv</div>
                <p className="mt-1 text-xs text-slate-400">Boshlashdan oldin installer yadrosi konfiguratsiyani tasdiqlaydi.</p>
              </div>
            </div>
            <div className="flex flex-wrap gap-2">
              <a className="btn-ghost" href="http://127.0.0.1:8080/">Dashboardni ochish (8080)</a>
              <span className="self-center text-xs text-slate-500">
                API: {apiBase() || "same origin"}
              </span>
            </div>
          </div>
        );
      case 1:
        return (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Til / Locale" hint={`Manba: ${localeSource || "—"}`}>
              <Select value={wizard.locale} onChange={(e) => set("locale", e.target.value)}>
                {locales.map((l) => (
                  <option key={l} value={l}>{l}</option>
                ))}
                {!locales.includes(wizard.locale) && <option value={wizard.locale}>{wizard.locale}</option>}
              </Select>
            </Field>
            <Field label="Vaqt zonasi / Timezone" hint={`Manba: ${tzSource || "—"}`}>
              <Select value={wizard.timezone} onChange={(e) => set("timezone", e.target.value)}>
                {timezones.map((z) => (
                  <option key={z} value={z}>{z}</option>
                ))}
                {!timezones.includes(wizard.timezone) && <option value={wizard.timezone}>{wizard.timezone}</option>}
              </Select>
            </Field>
          </div>
        );
      case 2:
        if (!hardware) return <p className="text-sm text-slate-400">Iron ma’lumoti yuklanmoqda…</p>;
        return (
          <div className="space-y-4">
            <Panel>
              <KeyValue label="Hostname">{hardware.hostname || "—"}</KeyValue>
              <KeyValue label="CPU">{hardware.cpuModel || "—"}</KeyValue>
              <KeyValue label="Logical CPU">{hardware.logicalCpus || "—"}</KeyValue>
              <KeyValue label="RAM (jami / bo‘sh)">{`${bytes(hardware.ramTotalBytes)} / ${bytes(hardware.ramAvailableBytes)}`}</KeyValue>
              <KeyValue label="Firmware">{hardware.firmware}</KeyValue>
              <KeyValue label="Secure Boot">
                <Badge tone={hardware.secureBoot === "enabled" ? "good" : hardware.secureBoot === "disabled" ? "warn" : "neutral"}>
                  {hardware.secureBoot}
                </Badge>
              </KeyValue>
            </Panel>
            <Panel title="GPU" description="lspci / DRM dan o‘qiladi">
              {hardware.gpus.length ? hardware.gpus.map((g) => <div key={g} className="py-1 text-sm text-slate-200">{g}</div>) : (
                <p className="text-sm text-slate-400">Topilmadi (headless mashina bo‘lishi mumkin).</p>
              )}
            </Panel>
            <Panel title="Disklar" description="Keyingi bosqichda tanlaysiz">
              {hardware.disks.map((d) => (
                <KeyValue key={d.path} label={d.path}>{`${bytes(d.sizeBytes)} · ${d.model || "model yo‘q"}${d.mounted ? " · mounted" : ""}`}</KeyValue>
              ))}
              {!hardware.disks.length && <p className="text-sm text-slate-400">Disk topilmadi.</p>}
            </Panel>
            <Panel title="Tarmoq interfeyslari" description="Keyingi bosqichlarda sozlanadi">
              {hardware.network.map((i) => (
                <KeyValue key={i.name} label={i.name}>{`${i.loopback ? "loopback" : i.wireless ? "wireless" : "wired"} · ${i.up ? "up" : "down"} · ${i.ipv4.join(", ") || "IP yo‘q"}`}</KeyValue>
              ))}
            </Panel>
          </div>
        );
      case 3:
        return (
          <div className="grid gap-3 sm:grid-cols-3">
            {(options?.modes ?? []).map((m) => (
              <button
                key={m.id}
                type="button"
                onClick={() => applyMode(m.id)}
                className={`rounded-lg border p-4 text-left ${wizard.mode === m.id ? "border-ice-400/60 bg-ice-500/10" : "border-[var(--d-border)]"}`}
              >
                <div className="text-sm font-medium text-slate-100">{m.label}</div>
                <p className="mt-1 text-xs leading-5 text-slate-400">{m.description}</p>
              </button>
            ))}
          </div>
        );
      case 4:
        return (
          <div className="space-y-4">
            <div className="space-y-2">
              {disks.map((d) => (
                <label
                  key={d.path}
                  className={`flex cursor-pointer items-center gap-3 rounded-lg border p-4 ${wizard.disk === d.path ? "border-ice-400/60 bg-ice-500/10" : "border-[var(--d-border)]"} ${d.mounted ? "opacity-60" : ""}`}
                >
                  <input
                    type="radio"
                    name="disk"
                    checked={wizard.disk === d.path}
                    disabled={d.mounted}
                    onChange={() => set("disk", d.path)}
                  />
                  <div className="min-w-0 flex-1">
                    <div className="text-sm text-slate-100">{d.path} <span className="text-slate-400">· {bytes(d.sizeBytes)} · {d.model || "model yo‘q"} · {d.rotational ? "HDD" : "SSD/NVMe"}</span></div>
                    <div className="text-xs text-slate-500">
                      {d.mounted ? `Hozir mounted (${d.mountedFrom}) — o‘rnatish mumkin emas` : d.meetsMinimumSize ? "≥ 16 GiB — minimal talab bajarilgan" : "16 GiB dan kichik — installer rad etadi"}
                    </div>
                  </div>
                  {d.mounted && <Badge tone="bad">mounted</Badge>}
                </label>
              ))}
              {!disks.length && <p className="text-sm text-slate-400">API disklarni qaytarmadi.</p>}
            </div>
            <Field label="Root fayl tizimi" hint="ESP har doim FAT32 (512 MiB), root — tanlangani.">
              <Select value={wizard.filesystem} onChange={(e) => set("filesystem", e.target.value)}>
                {(options?.filesystems ?? ["ext4", "btrfs", "xfs"]).map((f) => (
                  <option key={f} value={f}>{f}</option>
                ))}
              </Select>
            </Field>
            <p className="text-xs text-slate-500">Partition sxemasi: GPT — /dev/…1 = EFI (512 MiB), /dev/…2 = root (qolgani). Swap: 2 GiB fayl.</p>
          </div>
        );
      case 5:
        return (
          <div className="space-y-2">
            {(options?.storage ?? []).map((s) => (
              <div
                key={s.id}
                className={`flex items-center gap-3 rounded-lg border p-4 ${wizard.storage === s.id ? "border-ice-400/60 bg-ice-500/10" : "border-[var(--d-border)]"} ${s.supported ? "" : "opacity-60"}`}
              >
                <input
                  type="radio"
                  name="storage"
                  checked={wizard.storage === s.id}
                  disabled={!s.supported}
                  onChange={() => set("storage", s.id)}
                />
                <div className="min-w-0 flex-1">
                  <div className="text-sm text-slate-100">{s.label} {!s.supported && <Badge tone="warn">qo‘llanmaydi</Badge>}</div>
                  <p className="text-xs text-slate-400">{s.note}</p>
                </div>
              </div>
            ))}
            <p className="text-xs text-slate-500">Bu build bitta diskka o‘rnata oladi. RAID/LVM/ZFS soxta “yoqilgan” qilinmaydi — qo‘llab-quvvatlash qo‘shilsa shu yerda ochiladi.</p>
          </div>
        );
      case 6:
        return (
          <div className="space-y-4">
            <Panel title="Jonli tizim interfeyslari" description={defaultRoute ? `Default route: ${defaultRoute}` : "Default route topilmadi"}>
              {network.map((i) => (
                <KeyValue key={i.name} label={`${i.name}${i.wireless ? " (Wi-Fi)" : ""}${i.loopback ? " (loopback)" : ""}`}>
                  {`${i.driver || "driver ?"} · ${i.up ? "up" : "down"} · ${i.ipv4.join(", ") || i.ipv6.join(", ") || "IP yo‘q"}`}
                </KeyValue>
              ))}
              {!network.length && <p className="text-sm text-slate-400">Interfeyslar topilmadi.</p>}
            </Panel>
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Ulanish rejimi">
                <Select value={wizard.netMode} onChange={(e) => set("netMode", e.target.value)}>
                  <option value="dhcp">DHCP (awtomatik)</option>
                  <option value="static">Static IP</option>
                </Select>
              </Field>
              <Field label="Interfeys nomi (o‘rnatilgan tizimda)" hint="Jonli tizimdagi nom bilan bir xil bo‘ladi (masalan ens3, enp0s3).">
                <Select value={wizard.netInterface} onChange={(e) => set("netInterface", e.target.value)}>
                  {network.filter((i) => !i.loopback).map((i) => (
                    <option key={i.name} value={i.name}>{i.name}</option>
                  ))}
                  {wizard.netInterface && !network.some((i) => i.name === wizard.netInterface) && (
                    <option value={wizard.netInterface}>{wizard.netInterface}</option>
                  )}
                </Select>
              </Field>
            </div>
            {wizard.netMode === "static" && (
              <div className="grid gap-4 sm:grid-cols-3">
                <Field label="IP / CIDR" hint="Masalan 192.168.1.50/24">
                  <TextInput value={wizard.netAddress} onChange={(e) => set("netAddress", e.target.value)} placeholder="192.168.1.50/24" />
                </Field>
                <Field label="Gateway">
                  <TextInput value={wizard.netGateway} onChange={(e) => set("netGateway", e.target.value)} placeholder="192.168.1.1" />
                </Field>
                <Field label="DNS (vergul bilan)">
                  <TextInput value={wizard.netDNS} onChange={(e) => set("netDNS", e.target.value)} />
                </Field>
              </div>
            )}
            <p className="text-xs text-slate-500">
              VLAN bu buildda alohida qo‘llanmaydi — kerak bo‘lsa o‘rnatgandan keyin NetworkManager’da yaratasiz.
            </p>
          </div>
        );
      case 7:
        return (
          <div className="grid gap-4 sm:grid-cols-2">
            <Field label="Hostname" hint="1-63 belgi: harf, raqam, defis.">
              <TextInput value={wizard.hostname} onChange={(e) => set("hostname", e.target.value)} />
            </Field>
            <Field label="Domain (ixtiyoriy)" hint="Masalan home.lan — bo‘sh bo‘lsa .localdomain ishlatiladi.">
              <TextInput value={wizard.domain} onChange={(e) => set("domain", e.target.value)} placeholder="home.lan" />
            </Field>
            <p className="text-xs text-slate-500 sm:col-span-2">
              Natija: <span className="mono text-slate-200">{wizard.hostname}{wizard.domain ? `.${wizard.domain}` : ".localdomain"}</span>
            </p>
          </div>
        );
      case 8:
        return (
          <div className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <Field label="Foydalanuvchi nomi">
                <TextInput value={wizard.username} onChange={(e) => set("username", e.target.value)} autoComplete="username" />
              </Field>
              <Field label="To‘liq ism">
                <TextInput value={wizard.fullName} onChange={(e) => set("fullName", e.target.value)} />
              </Field>
              <Field label="Parol" hint="≥12 belgi, 3 turdagi belgilar, username/zaif so‘z bo‘lmasin. Parol logga yozilmaydi.">
                <TextInput type="password" value={wizard.password} onChange={(e) => set("password", e.target.value)} autoComplete="new-password" />
              </Field>
              <Field label="Parolni tasdiqlash">
                <TextInput type="password" value={wizard.confirmPassword} onChange={(e) => set("confirmPassword", e.target.value)} autoComplete="new-password" />
              </Field>
            </div>
            <Field label="SSH ochiq kaliti (ixtiyoriy)" hint="~/.ssh/id_ed25519.pub mazmunini joylang — admin hisobga authorized_keys bo‘lib yoziladi. Yoki bo‘sh qoldiring.">
              <TextArea rows={3} value={wizard.sshKey} onChange={(e) => set("sshKey", e.target.value)} placeholder="ssh-ed25519 AAAA… comment" className="mono text-xs" />
            </Field>
          </div>
        );
      case 9:
        return (
          <div className="space-y-4">
            <div className="grid gap-4 sm:grid-cols-2">
              <Toggle checked={wizard.ssh} onChange={(v) => { set("ssh", v); setWizard((w) => ({ ...w, services: { ...w.services, ssh: v } })); }} label="SSH server (sshd) yoqilsin" />
              <Toggle checked={wizard.firewall} onChange={(v) => { set("firewall", v); setWizard((w) => ({ ...w, services: { ...w.services, firewall: v } })); }} label="Firewall (nftables) yoqilsin" />
            </div>
            <Panel title="Secure Boot holati (faqat o‘qish)">
              <KeyValue label="Firmware">{hardware?.firmware ?? "—"}</KeyValue>
              <KeyValue label="Secure Boot">
                <Badge tone={hardware?.secureBoot === "enabled" ? "good" : hardware?.secureBoot === "disabled" ? "warn" : "neutral"}>
                  {hardware?.secureBoot ?? "unknown"}
                </Badge>
              </KeyValue>
              <p className="pt-2 text-xs text-slate-500">
                DinhoOS systemd-boot ishlatadi. Secure Boot yoqilgan bo‘lsa, o‘z kalitlaringizni ro‘yxatdan o‘tkazishingiz kerak bo‘lishi mumkin — bu holat sizga ogohlantirish sifatida ko‘rsatiladi, o‘zi o‘zgartirilmaydi.
              </p>
            </Panel>
            <p className="text-xs text-slate-500">Root hisobi o‘rnatishda qulflanadi (locked); kirish faqat admin va kalit/parol bilan.</p>
          </div>
        );
      case 10:
        return (
          <div className="space-y-3">
            {(options?.services ?? []).map((svc) => (
              <div key={svc.id} className="flex items-center justify-between gap-4 rounded-lg border border-[var(--d-border)] p-4">
                <div>
                  <div className="text-sm text-slate-100">{svc.label}</div>
                  <div className="mono text-xs text-slate-500">{svc.units.join(", ")}</div>
                </div>
                <Toggle
                  checked={wizard.services[svc.id] !== false}
                  onChange={(v) => {
                    setWizard((w) => ({ ...w, services: { ...w.services, [svc.id]: v } }));
                    if (svc.id === "ssh") set("ssh", v);
                    if (svc.id === "firewall") set("firewall", v);
                  }}
                  label={wizard.services[svc.id] !== false ? "On" : "Off"}
                />
              </div>
            ))}
          </div>
        );
      case 11:
        return (
          <div className="space-y-4">
            <Toggle
              checked={wizard.virtualization}
              onChange={(v) => set("virtualization", v)}
              label="KVM / libvirt virtualizatsiya paketlari o‘rnatilsin"
            />
            <Panel title="Qo‘shiladigan paketlar">
              {(options?.virtualization.packages ?? []).map((p) => (
                <KeyValue key={p} label={p}>{wizard.virtualization ? "o‘rnatiladi" : "o‘rnatilmaydi"}</KeyValue>
              ))}
              <KeyValue label="Yoqiladigan unit">libvirtd</KeyValue>
            </Panel>
            <p className="text-xs text-slate-500">
              Virtual tarmoq (bridge/NAT) o‘rnatgandan keyin libvirt orqali sozlanadi. GPU/PCI passthrough bu bosqichga kirmaydi.
            </p>
          </div>
        );
      case 12:
        return (
          <div className="space-y-3">
            {(options?.packages ?? []).map((pkg) => {
              const on = wizard.packages.includes(pkg.id);
              return (
                <div key={pkg.id} className="flex items-center justify-between gap-4 rounded-lg border border-[var(--d-border)] p-4">
                  <div>
                    <div className="text-sm text-slate-100">{pkg.label}</div>
                    <div className="mono text-xs text-slate-500">{pkg.package}</div>
                  </div>
                  <Toggle
                    checked={on}
                    onChange={(v) =>
                      setWizard((w) => ({
                        ...w,
                        packages: v ? [...w.packages, pkg.id] : w.packages.filter((p) => p !== pkg.id),
                      }))
                    }
                    label={on ? "On" : "Off"}
                  />
                </div>
              );
            })}
            <p className="text-xs text-slate-500">Asosiy paketlar (base, linux, docker, caddy, openssh, networkmanager…) har doim o‘rnatiladi — bu yerda faqat qo‘shimchalari.</p>
          </div>
        );
      case 13:
        return (
          <div className="space-y-4">
            <Panel title="Tanlovlar">
              <KeyValue label="Rejim / Locale / Timezone">{`${wizard.mode} · ${wizard.locale} · ${wizard.timezone}`}</KeyValue>
              <KeyValue label="Disk / fayl tizimi">{`${wizard.disk || "—"} · ${wizard.filesystem} · ${wizard.storage}`}</KeyValue>
              <KeyValue label="Tarmoq">
                {wizard.netMode === "static"
                  ? `${wizard.netInterface} ${wizard.netAddress} via ${wizard.netGateway}`
                  : `DHCP (${wizard.netInterface || "default"})`}
              </KeyValue>
              <KeyValue label="Hostname">{wizard.domain ? `${wizard.hostname}.${wizard.domain}` : wizard.hostname}</KeyValue>
              <KeyValue label="Admin">{`${wizard.username}${wizard.sshKey.trim() ? " + SSH kaliti" : ""}`}</KeyValue>
              <KeyValue label="Xavfsizlik">{`SSH ${wizard.ssh ? "on" : "off"} · firewall ${wizard.firewall ? "on" : "off"}`}</KeyValue>
              <KeyValue label="Virtualizatsiya">{wizard.virtualization ? "libvirt + qemu-base + edk2-ovmf" : "yo‘q"}</KeyValue>
              <KeyValue label="Qo‘shimcha paketlar">{wizard.packages.join(", ") || "—"}</KeyValue>
            </Panel>
            {validation && !validation.valid && (
              <div className="rounded-lg border border-rose-500/30 bg-rose-500/10 p-4 text-sm text-rose-200">
                <div className="font-medium">Installer yadrosi rad etdi:</div>
                <ul className="mt-2 list-inside list-disc space-y-1 text-rose-100/90">
                  {validation.problems.map((p) => <li key={p}>{p}</li>)}
                </ul>
              </div>
            )}
            {validation && (
              <Panel title="O‘rnatish rejasi (kalitlarsiz)" actions={<Button icon={<RefreshCw className="h-4 w-4" />} onClick={() => setReviewNonce((n) => n + 1)}>Qayta tekshirish</Button>}>
                <pre className="max-h-64 overflow-auto whitespace-pre-wrap text-xs leading-5 text-slate-300">
                  {validation.plan.join("\n")}
                </pre>
              </Panel>
            )}
            <Field label={`Tasdiqlash: ${expectedPhrase} deb yozing`} hint="Bu diskdagi BARCHA ma’lumotni o‘chiradi.">
              <TextInput value={wizard.confirmation} onChange={(e) => set("confirmation", e.target.value)} placeholder={expectedPhrase} className="mono" autoComplete="off" />
            </Field>
          </div>
        );
      case 14:
        return (
          <div className="space-y-4">
            <div className="flex items-center gap-3 text-sm text-slate-200">
              {status?.state === "running" && <><span className="animate-spin">⟳</span> O‘rnatilmoqda — log jonli ko‘rinmoqda…</>}
              {status?.state === "done" && <><CheckCircle2 className="h-5 w-5 text-emerald-400" /> O‘rnatish tugadi.</>}
              {status?.state === "error" && <span className="text-rose-300">O‘rnatish xato bilan to‘xtadi.</span>}
              {(!status || status.state === "idle") && "Hali boshlanmadi. “Install” tugmasini bosing."}
            </div>
            {status?.error && <ErrorBanner error={status.error} onDismiss={() => undefined} />}
            <pre
              ref={logRef}
              className="max-h-[420px] min-h-[240px] overflow-auto whitespace-pre-wrap rounded-lg border border-[var(--d-border)] bg-black/40 p-4 text-xs leading-5 text-slate-200"
            >
              {status?.lines.length ? status.lines.join("\n") : "Log bo‘sh…"}
            </pre>
            {status?.state === "error" && (
              <Button icon={<ChevronLeft className="h-4 w-4" />} onClick={() => setStep(13)}>
                Reviewga qaytish
              </Button>
            )}
          </div>
        );
      case 15:
        return (
          <div className="space-y-4 text-center">
            {status?.state === "done" ? (
              <>
                <CheckCircle2 className="mx-auto h-14 w-14 text-emerald-400" />
                <h3 className="text-lg font-semibold text-slate-50">DinhoOS o‘rnatildi</h3>
                <p className="mx-auto max-w-md text-sm text-slate-400">
                  {wizard.hostname}{wizard.domain ? `.${wizard.domain}` : ""} tayyor. O‘rnatish mediasini chiqarib,
                  reboot qiling — yangi tizim systemd-boot orqali yuklanadi.
                </p>
              </>
            ) : (
              <>
                <h3 className="text-lg font-semibold text-slate-50">Hali yakunlanmagan</h3>
                <p className="text-sm text-slate-400">
                  {status?.state === "running" ? "O‘rnatish davom etmoqda — 15-bosqichni kuting." : "Avval 14/15 bosqichlarda o‘rnatishni boshlab, tugashini kuting."}
                </p>
              </>
            )}
            {rebootNote && <p className="text-sm text-ice-300">{rebootNote}</p>}
            <div className="flex flex-wrap items-center justify-center gap-2">
              <Button variant="primary" icon={<Power className="h-4 w-4" />} onClick={reboot} disabled={status?.state !== "done"}>
                Reboot qiling
              </Button>
              <a className="btn-ghost" href="http://127.0.0.1:8080/">Dashboard (yangi tizimda)</a>
            </div>
          </div>
        );
      default:
        return null;
    }
  };

  const meta = STEPS[step];
  const isLast = step === 15;
  const isProgress = step === 14;
  const canInstall =
    step === 13 && wizard.confirmation === expectedPhrase && validation?.valid !== false && status?.state !== "running";

  return (
    <div className="min-h-screen">
      <header className="border-b border-[var(--d-border)]">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center justify-between gap-3 px-4 py-4">
          <div className="flex items-center gap-3">
            <div className="grid h-10 w-10 place-items-center rounded-2xl border border-ice-400/30 bg-gradient-to-br from-ice-500/25 to-ink-800 text-lg font-bold text-ice-300 shadow-glow">
              D
            </div>
            <div>
              <div className="text-sm font-semibold text-slate-50">DinhoOS Installer</div>
              <div className="text-xs text-slate-500">
                {meta.n}/16 — {meta.title} · {meta.desc}
              </div>
            </div>
          </div>
          <Button icon={<RefreshCw className="h-4 w-4" />} onClick={() => void loadAll()} loading={loading}>
            Ironni qayta o‘qish
          </Button>
        </div>
        <div className="mx-auto max-w-6xl px-4 pb-3">
          <div className="flex flex-wrap gap-1">
            {STEPS.map((s, i) => (
              <button
                key={s.n}
                type="button"
                title={`${s.n} ${s.title}`}
                onClick={() => i <= step && setStep(i)}
                className={`rounded-md px-2 py-1 text-[11px] ${i === step ? "bg-ice-500/25 text-ice-200" : i < step ? "text-emerald-300" : "text-slate-500"}`}
              >
                {s.n}
              </button>
            ))}
          </div>
        </div>
      </header>

      <main className="mx-auto max-w-4xl px-4 py-6">
        {apiError && (
          <div className="mb-4">
            <ErrorBanner error={apiError} onDismiss={() => setApiError("")} />
          </div>
        )}
        {actionError && (
          <div className="mb-4">
            <ErrorBanner error={actionError} onDismiss={() => setActionError("")} />
          </div>
        )}
        <Panel title={`${meta.n} · ${meta.title}`} description={meta.desc}>
          {loading && !hardware ? (
            <p className="flex items-center gap-2 text-sm text-slate-400"><span className="animate-spin">⟳</span> Installer API dan o‘qilmoqda…</p>
          ) : (
            renderStep()
          )}
        </Panel>

        <div className="mt-4 flex flex-wrap items-center justify-between gap-2">
          <Button icon={<ChevronLeft className="h-4 w-4" />} disabled={step === 0 || isProgress} onClick={() => setStep((s) => Math.max(s - 1, 0))}>
            Orqaga
          </Button>
          {step === 13 && (
            <Button variant="danger" disabled={!canInstall} onClick={() => void startInstall()}>
              {status?.dryRun ? "Install (dry-run)" : "Install — diskni o‘chirish"}
            </Button>
          )}
          {!isLast && step !== 13 && !isProgress && (
            <Button variant="primary" icon={<ChevronRight className="h-4 w-4" />} onClick={goNext}>
              Keyingi
            </Button>
          )}
          {isProgress && status?.state === "done" && (
            <Button variant="primary" icon={<ChevronRight className="h-4 w-4" />} onClick={() => setStep(15)}>
              Yakunlash
            </Button>
          )}
        </div>
      </main>
    </div>
  );
}
