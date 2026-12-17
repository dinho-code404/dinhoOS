import { useEffect, useRef, useState } from "react";
import { api } from "../lib/api";
import type { MetricsSnapshot } from "../lib/types";

export type SocketState = "connecting" | "live" | "offline";

const MAX_POINTS = 150;

export function useMetrics(enabled: boolean) {
  const [snapshot, setSnapshot] = useState<MetricsSnapshot | null>(null);
  const [history, setHistory] = useState<MetricsSnapshot[]>([]);
  const [state, setState] = useState<SocketState>("connecting");
  const retryRef = useRef(1);

  useEffect(() => {
    if (!enabled) return;
    let cancelled = false;
    let socket: WebSocket | null = null;
    let timer: number | undefined;

    api
      .get<MetricsSnapshot[]>("/api/v1/system/history?minutes=60&points=120")
      .then((points) => {
        if (!cancelled && Array.isArray(points)) setHistory(points.slice(-MAX_POINTS));
      })
      .catch(() => undefined);

    const connect = () => {
      if (cancelled) return;
      setState((prev) => (prev === "live" ? "live" : "connecting"));
      const scheme = window.location.protocol === "https:" ? "wss" : "ws";
      socket = new WebSocket(`${scheme}://${window.location.host}/api/v1/ws/metrics`);
      socket.onopen = () => {
        retryRef.current = 1;
        setState("live");
      };
      socket.onmessage = (event) => {
        try {
          const payload = JSON.parse(event.data) as { type?: string; data?: MetricsSnapshot };
          if (payload.type === "metrics" && payload.data) {
            const next = payload.data;
            setSnapshot(next);
            setHistory((prev) => {
              const merged = [...prev, next];
              return merged.length > MAX_POINTS ? merged.slice(merged.length - MAX_POINTS) : merged;
            });
          }
        } catch {
          // Ignore malformed frames; the next sample follows shortly.
        }
      };
      socket.onerror = () => socket?.close();
      socket.onclose = () => {
        if (cancelled) return;
        setState("offline");
        const delay = Math.min(1000 * retryRef.current, 10000);
        retryRef.current += 1;
        timer = window.setTimeout(connect, delay);
      };
    };

    connect();
    return () => {
      cancelled = true;
      if (timer) window.clearTimeout(timer);
      socket?.close();
    };
  }, [enabled]);

  return { snapshot, history, state };
}
