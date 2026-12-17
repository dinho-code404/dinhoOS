import { useEffect, useState } from "react";
import { NavLink, Outlet, useLocation } from "react-router-dom";
import {
  Archive,
  Boxes,
  ChevronRight,
  Container,
  FolderOpen,
  HardDrive,
  LayoutDashboard,
  LogOut,
  Menu,
  Network,
  ScrollText,
  ServerCog,
  Settings,
  ShieldCheck,
  X,
} from "lucide-react";
import { useAuth } from "../state/AuthContext";
import { useMetrics } from "../hooks/useMetrics";
import { Badge, IconButton } from "./ui";

const navigation = [
  { to: "/", label: "Overview", icon: LayoutDashboard, end: true },
  { to: "/apps", label: "Applications", icon: Boxes },
  { to: "/containers", label: "Containers", icon: Container },
  { to: "/storage", label: "Storage", icon: HardDrive },
  { to: "/network", label: "Network", icon: Network },
  { to: "/files", label: "Files", icon: FolderOpen },
  { to: "/backups", label: "Backups", icon: Archive },
  { to: "/services", label: "Services", icon: ServerCog },
  { to: "/logs", label: "Logs", icon: ScrollText },
  { to: "/security", label: "Security", icon: ShieldCheck },
  { to: "/settings", label: "Settings", icon: Settings },
];

const titles: Record<string, string> = {
  "/": "Overview",
  "/apps": "Applications",
  "/containers": "Containers",
  "/storage": "Storage",
  "/network": "Network",
  "/files": "Files",
  "/backups": "Backups",
  "/services": "Services",
  "/logs": "Logs",
  "/security": "Security",
  "/settings": "Settings",
};

export default function Layout() {
  const { user, logout } = useAuth();
  const location = useLocation();
  const [mobileOpen, setMobileOpen] = useState(false);
  const { state } = useMetrics(true);

  useEffect(() => {
    setMobileOpen(false);
  }, [location.pathname]);

  const current = titles[location.pathname] ?? "DinhoOS";

  const sidebar = (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-3 px-5 py-5">
        <div className="relative grid h-9 w-9 place-items-center rounded-xl border border-ice-400/30 bg-gradient-to-br from-ice-500/25 to-ink-800 text-ice-300">
          <span className="text-sm font-bold tracking-tight">D</span>
        </div>
        <div>
          <p className="text-sm font-semibold tracking-[0.14em] text-slate-100">DINHOOS</p>
          <p className="text-[10px] uppercase tracking-[0.22em] text-slate-500">Home Server</p>
        </div>
      </div>

      <nav className="flex-1 space-y-0.5 overflow-y-auto px-3 pb-4">
        {navigation.map(({ to, label, icon: Icon, end }) => (
          <NavLink
            key={to}
            to={to}
            end={end}
            className={({ isActive }) =>
              `group flex items-center gap-3 rounded-lg px-3 py-2.5 text-sm transition ${
                isActive
                  ? "bg-ice-500/10 text-ice-200 shadow-[inset_0_0_0_1px_rgba(111,205,240,0.16)]"
                  : "text-slate-400 hover:bg-[color-mix(in_srgb,var(--d-accent-2)_10%,transparent)] hover:text-slate-200"
              }`
            }
          >
            {({ isActive }) => (
              <>
                <Icon className={`h-4 w-4 ${isActive ? "text-ice-300" : "text-slate-500 group-hover:text-slate-300"}`} />
                <span className="flex-1">{label}</span>
                {isActive && <ChevronRight className="h-3.5 w-3.5 text-ice-400/80" />}
              </>
            )}
          </NavLink>
        ))}
      </nav>

      <div className="border-t border-[var(--d-border)] px-4 py-4">
        <div className="flex items-center gap-3">
          <div className="grid h-8 w-8 place-items-center rounded-full border border-[var(--d-border)] bg-[var(--d-panel)] text-xs font-semibold text-ice-300">
            {(user?.displayName || user?.username || "?").slice(0, 1).toUpperCase()}
          </div>
          <div className="min-w-0 flex-1">
            <p className="truncate text-xs font-medium text-slate-200">{user?.displayName || user?.username}</p>
            <p className="text-[10px] uppercase tracking-widest text-slate-500">{user?.role}</p>
          </div>
          <IconButton label="Sign out" onClick={() => void logout()}>
            <LogOut className="h-4 w-4" />
          </IconButton>
        </div>
        <p className="mt-3 flex items-center gap-2 text-[10px] text-[var(--d-dim)]">
          <span className={`h-1.5 w-1.5 rounded-full ${state === "live" ? "bg-emerald-400" : state === "connecting" ? "bg-amber-400 animate-pulseSoft" : "bg-rose-400"}`} />
          {state === "live" ? "Live telemetry" : state === "connecting" ? "Connecting" : "Telemetry offline"}
        </p>
      </div>
    </div>
  );

  return (
    <div className="min-h-screen">
      <aside className="fixed inset-y-0 left-0 z-30 hidden w-[248px] border-r border-[var(--d-border)] bg-[var(--d-panel)] lg:block">
        {sidebar}
      </aside>

      {mobileOpen && (
        <div className="fixed inset-0 z-40 lg:hidden">
          <div className="absolute inset-0 bg-black/60" onClick={() => setMobileOpen(false)} />
          <aside className="absolute inset-y-0 left-0 w-[268px] border-r border-[var(--d-border)] bg-[var(--d-panel)]">
            {sidebar}
          </aside>
        </div>
      )}

      <div className="lg:pl-[248px]">
        <header className="sticky top-0 z-20 flex h-14 items-center gap-3 border-b border-[var(--d-border)] bg-[var(--d-bg)] px-4 sm:px-6">
          <button className="btn-icon lg:hidden" onClick={() => setMobileOpen((v) => !v)} aria-label="Toggle navigation">
            {mobileOpen ? <X className="h-4 w-4" /> : <Menu className="h-4 w-4" />}
          </button>
          <div className="flex min-w-0 items-center gap-2 text-sm">
            <span className="hidden text-slate-500 sm:inline">Console</span>
            <span className="hidden text-slate-600 sm:inline">/</span>
            <span className="truncate font-medium text-slate-200">{current}</span>
          </div>
          <div className="ml-auto flex items-center gap-2">
            <Badge tone={state === "live" ? "good" : state === "connecting" ? "warn" : "bad"}>
              <span className={`h-1.5 w-1.5 rounded-full ${state === "live" ? "bg-emerald-400" : state === "connecting" ? "bg-amber-400" : "bg-rose-400"}`} />
              {state === "live" ? "Connected" : state === "connecting" ? "Connecting" : "Offline"}
            </Badge>
          </div>
        </header>
        <main className="w-full px-4 py-6 sm:px-6 lg:px-8">
          <Outlet />
        </main>
      </div>
    </div>
  );
}
