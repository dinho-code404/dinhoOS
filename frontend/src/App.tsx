import { Navigate, Route, Routes } from "react-router-dom";
import { Loader2 } from "lucide-react";
import Layout from "./components/Layout";
import { useAuth } from "./state/AuthContext";
import Login from "./pages/Login";
import Setup from "./pages/Setup";
import Overview from "./pages/Overview";
import Apps from "./pages/Apps";
import Containers from "./pages/Containers";
import Storage from "./pages/Storage";
import Network from "./pages/Network";
import Files from "./pages/Files";
import Backups from "./pages/Backups";
import Services from "./pages/Services";
import Logs from "./pages/Logs";
import Security from "./pages/Security";
import SettingsPage from "./pages/Settings";
import Installer from "./pages/Installer";

export default function App() {
  const { loading, user, setupRequired } = useAuth();

  // The installer wizard is served before login: it runs on the live
  // installation media, where no DinhoOS account exists yet.
  if (window.location.pathname.replace(/\/+$/, "") === "/install") {
    return <Installer />;
  }

  if (loading) {
    return (
      <div className="flex min-h-screen items-center justify-center">
        <div className="flex flex-col items-center gap-3 text-sm text-slate-400">
          <div className="grid h-12 w-12 place-items-center rounded-2xl border border-ice-400/30 bg-gradient-to-br from-ice-500/25 to-ink-800 text-lg font-bold text-ice-300 shadow-glow">
            D
          </div>
          <div className="flex items-center gap-2">
            <Loader2 className="h-4 w-4 animate-spin" /> Contacting DinhoOS Core
          </div>
        </div>
      </div>
    );
  }

  if (setupRequired) return <Setup />;
  if (!user) return <Login />;

  return (
    <Routes>
      <Route element={<Layout />}>
        <Route index element={<Overview />} />
        <Route path="apps" element={<Apps />} />
        <Route path="containers" element={<Containers />} />
        <Route path="storage" element={<Storage />} />
        <Route path="network" element={<Network />} />
        <Route path="files" element={<Files />} />
        <Route path="backups" element={<Backups />} />
        <Route path="services" element={<Services />} />
        <Route path="logs" element={<Logs />} />
        <Route path="security" element={<Security />} />
        <Route path="settings" element={<SettingsPage />} />
        <Route path="*" element={<Navigate to="/" replace />} />
      </Route>
    </Routes>
  );
}
