import { createContext, useCallback, useContext, useEffect, useState, type ReactNode } from "react";

export interface ThemeDef {
  id: string;
  name: string;
  kind: "dark";
  primary: string;
  secondary: string;
  tertiary: string;
  bg: string;
  panel: string;
  border: string;
  text: string;
  dim: string;
}

interface ThemeContextValue {
  themes: ThemeDef[];
  savedThemeIds: string[];
  active: ThemeDef;
  applyTheme: (theme: ThemeDef) => void;
  saveCurrent: () => void;
  createNavaTheme: () => ThemeDef;
}

const ThemeContext = createContext<ThemeContextValue | null>(null);

const STORAGE_KEY = "dinhoos.themes.v1";
const ACTIVE_KEY = "dinhoos.theme.active";

const dinhoosTheme: ThemeDef = {
  id: "dinhoos",
  name: "DinhoOS Graphite",
  kind: "dark",
  primary: "#3fbaeb",
  secondary: "#5865f2",
  tertiary: "#f472b6",
  bg: "#080b10",
  panel: "rgba(16, 23, 34, 0.8)",
  border: "rgba(31, 44, 61, 0.7)",
  text: "#e6edf5",
  dim: "#94a3b8",
};

const navaTheme: ThemeDef = {
  id: "nava-os",
  name: "Nava OS",
  kind: "dark",
  primary: "#ff4d8d",
  secondary: "#8b5cf6",
  tertiary: "#22d3ee",
  bg: "#0a0718",
  panel: "#150f24",
  border: "#2a2150",
  text: "#f3edff",
  dim: "#b7a8e0",
};

function loadThemes(): ThemeDef[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY);
    if (raw) {
      const parsed = JSON.parse(raw) as ThemeDef[];
      if (Array.isArray(parsed) && parsed.length > 0) return parsed;
    }
  } catch {
    // localStorage is unavailable or corrupt; fall back to built-in themes.
  }
  const builtins: ThemeDef[] = [dinhoosTheme, navaTheme];
  return builtins;
}

function loadSavedThemeIds(): string[] {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY + ":saved");
    const parsed = raw ? JSON.parse(raw) as string[] : [];
    const ids = Array.isArray(parsed) ? parsed.filter((id) => typeof id === "string") : [];
    if (!ids.includes(dinhoosTheme.id)) ids.unshift(dinhoosTheme.id);
    return ids;
  } catch {
    return [dinhoosTheme.id];
  }
}

function loadActiveId(themes: ThemeDef[]): string {
  try {
    const raw = window.localStorage.getItem(ACTIVE_KEY);
    if (raw) {
      const id = String(raw);
      if (themes.some((t) => t.id === id)) return id;
    }
  } catch {
    // ignore
  }
  return "dinhoos";
}

function applyCss(theme: ThemeDef) {
  const root = document.documentElement;
  root.style.setProperty("--d-bg", theme.bg);
  root.style.setProperty("--d-panel", theme.panel);
  root.style.setProperty("--d-border", theme.border);
  root.style.setProperty("--d-text", theme.text);
  root.style.setProperty("--d-dim", theme.dim);
  root.style.setProperty("--d-accent", theme.primary);
  root.style.setProperty("--d-accent-2", theme.secondary);
  root.style.setProperty("--d-accent-3", theme.tertiary);
  root.setAttribute("data-theme", theme.id);
}

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [themes, setThemes] = useState<ThemeDef[]>(loadThemes);
  const [savedThemeIds, setSavedThemeIds] = useState<string[]>(loadSavedThemeIds);
  const [activeId, setActiveId] = useState<string>(() => loadActiveId(loadThemes()));

  const active = themes.find((t) => t.id === activeId) ?? themes[0] ?? dinhoosTheme;

  useEffect(() => {
    applyCss(active);
    try {
      window.localStorage.setItem(ACTIVE_KEY, active.id);
    } catch {
      // ignore
    }
  }, [active]);

  const applyTheme = useCallback((theme: ThemeDef) => {
    setThemes((prev) => {
      const next = prev.some((t) => t.id === theme.id) ? prev.map((t) => (t.id === theme.id ? theme : t)) : [...prev, theme];
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
    setActiveId(theme.id);
  }, []);

  const saveCurrent = useCallback(() => {
    setThemes((prev) => {
      const next = prev.some((t) => t.id === active.id) ? prev.map((t) => (t.id === active.id ? active : t)) : [...prev, active];
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
    setSavedThemeIds((prev) => {
      const next = prev.includes(active.id) ? prev : [...prev, active.id];
      try {
        window.localStorage.setItem(STORAGE_KEY + ":saved", JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
  }, [active]);

  const createNavaTheme = useCallback((): ThemeDef => {
    const theme: ThemeDef = {
      id: "nava-os",
      name: "Nava OS",
      kind: "dark",
      primary: "#ff4d8d",
      secondary: "#8b5cf6",
      tertiary: "#22d3ee",
      bg: "#0a0718",
      panel: "#150f24",
      border: "#2a2150",
      text: "#f3edff",
      dim: "#b7a8e0",
    };
    setThemes((prev) => {
      const next = prev.some((t) => t.id === theme.id) ? prev.map((t) => (t.id === theme.id ? theme : t)) : [...prev, theme];
      try {
        window.localStorage.setItem(STORAGE_KEY, JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
    setSavedThemeIds((prev) => {
      const next = prev.includes(theme.id) ? prev : [...prev, theme.id];
      try {
        window.localStorage.setItem(STORAGE_KEY + ":saved", JSON.stringify(next));
      } catch {
        // ignore
      }
      return next;
    });
    setActiveId(theme.id);
    return theme;
  }, []);

  const value: ThemeContextValue = {
    themes,
    savedThemeIds,
    active,
    applyTheme,
    saveCurrent,
    createNavaTheme,
  };

  return <ThemeContext.Provider value={value}>{children}</ThemeContext.Provider>;
}

export function useTheme(): ThemeContextValue {
  const ctx = useContext(ThemeContext);
  if (!ctx) throw new Error("useTheme must be used within ThemeProvider");
  return ctx;
}
