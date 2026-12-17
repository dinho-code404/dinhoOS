import {
  createContext,
  useCallback,
  useContext,
  useEffect,
  useMemo,
  useState,
  type ReactNode,
} from "react";
import { api, setCsrfToken } from "../lib/api";
import type { AuthStatus, LoginResponse, User } from "../lib/types";

interface AuthContextValue {
  loading: boolean;
  setupRequired: boolean;
  user: User | null;
  csrf: string;
  version: string;
  refresh: () => Promise<void>;
  login: (username: string, password: string) => Promise<void>;
  setup: (setupToken: string, username: string, displayName: string, password: string) => Promise<void>;
  logout: () => Promise<void>;
}

const AuthContext = createContext<AuthContextValue | null>(null);

export function AuthProvider({ children }: { children: ReactNode }) {
  const [loading, setLoading] = useState(true);
  const [setupRequired, setSetupRequired] = useState(false);
  const [user, setUser] = useState<User | null>(null);
  const [csrf, setCsrf] = useState("");

  const applyStatus = useCallback((status: AuthStatus) => {
    setSetupRequired(Boolean(status.setupRequired));
    setUser(status.authenticated && status.user ? status.user : null);
    const token = status.csrfToken ?? "";
    setCsrf(token);
    setCsrfToken(token);
  }, []);

  const refresh = useCallback(async () => {
    setLoading(true);
    try {
      const status = await api.get<AuthStatus>("/api/v1/auth/status");
      applyStatus(status);
    } catch {
      setUser(null);
      setSetupRequired(false);
    } finally {
      setLoading(false);
    }
  }, [applyStatus]);

  useEffect(() => {
    void refresh();
    const handler = () => {
      setUser(null);
      setCsrf("");
      setCsrfToken("");
    };
    window.addEventListener("dinhoos:unauthorized", handler);
    return () => window.removeEventListener("dinhoos:unauthorized", handler);
  }, [refresh]);

  const login = useCallback(async (username: string, password: string) => {
    const result = await api.post<LoginResponse>("/api/v1/auth/login", { username, password });
    setUser(result.user);
    setCsrf(result.csrfToken);
    setCsrfToken(result.csrfToken);
    setSetupRequired(false);
  }, []);

  const setup = useCallback(
    async (setupToken: string, username: string, displayName: string, password: string) => {
      const result = await api.post<LoginResponse>("/api/v1/auth/setup", {
        setupToken,
        username,
        displayName,
        password,
      });
      setUser(result.user);
      setCsrf(result.csrfToken);
      setCsrfToken(result.csrfToken);
      setSetupRequired(false);
    },
    [],
  );

  const logout = useCallback(async () => {
    try {
      await api.post("/api/v1/auth/logout", {});
    } finally {
      setUser(null);
      setCsrf("");
      setCsrfToken("");
    }
  }, []);

  const value = useMemo<AuthContextValue>(
    () => ({
      loading,
      setupRequired,
      user,
      csrf,
      version: "1.0.1",
      refresh,
      login,
      setup,
      logout,
    }),
    [loading, setupRequired, user, csrf, refresh, login, setup, logout],
  );

  return <AuthContext.Provider value={value}>{children}</AuthContext.Provider>;
}

export function useAuth(): AuthContextValue {
  const ctx = useContext(AuthContext);
  if (!ctx) throw new Error("useAuth must be used inside AuthProvider");
  return ctx;
}
