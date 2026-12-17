import { Area, AreaChart, CartesianGrid, ResponsiveContainer, Tooltip, XAxis, YAxis } from "recharts";
import type { MetricsSnapshot } from "../lib/types";

export interface ChartPoint {
  t: string;
  cpu: number;
  memory: number;
  rx: number;
  tx: number;
}

export function toChartPoints(history: MetricsSnapshot[]): ChartPoint[] {
  return history.map((point) => ({
    t: new Date(point.timestamp).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" }),
    cpu: Number(point.cpu?.usagePercent?.toFixed(1) ?? 0),
    memory: Number(point.memory?.usedPercent?.toFixed(1) ?? 0),
    rx: Number(((point.network?.rxBytesPerSec ?? 0) / 1024).toFixed(1)),
    tx: Number(((point.network?.txBytesPerSec ?? 0) / 1024).toFixed(1)),
  }));
}

const tooltipStyle = {
  backgroundColor: "#101722",
  border: "1px solid #24303d",
  borderRadius: 10,
  fontSize: 12,
  color: "#e6edf5",
};

export function ResourceChart({ points }: { points: ChartPoint[] }) {
  return (
    <div className="h-64 w-full">
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={points} margin={{ top: 6, right: 8, left: -18, bottom: 0 }}>
          <defs>
            <linearGradient id="cpuFill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#3fbaeb" stopOpacity={0.42} />
              <stop offset="100%" stopColor="#3fbaeb" stopOpacity={0.02} />
            </linearGradient>
            <linearGradient id="memFill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#a78bfa" stopOpacity={0.38} />
              <stop offset="100%" stopColor="#a78bfa" stopOpacity={0.02} />
            </linearGradient>
          </defs>
          <CartesianGrid stroke="#1c2836" strokeDasharray="3 6" vertical={false} />
          <XAxis dataKey="t" tick={{ fill: "#7b8ca1", fontSize: 10 }} tickLine={false} axisLine={false} minTickGap={40} />
          <YAxis domain={[0, 100]} tick={{ fill: "#7b8ca1", fontSize: 10 }} tickLine={false} axisLine={false} width={44} />
          <Tooltip contentStyle={tooltipStyle} labelStyle={{ color: "#9fb0c4" }} formatter={(value) => [`${value}%`]} />
          <Area type="monotone" dataKey="cpu" name="CPU" stroke="#6fcdf0" strokeWidth={1.8} fill="url(#cpuFill)" isAnimationActive={false} />
          <Area type="monotone" dataKey="memory" name="Memory" stroke="#a78bfa" strokeWidth={1.8} fill="url(#memFill)" isAnimationActive={false} />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  );
}

export function NetworkChart({ points }: { points: ChartPoint[] }) {
  return (
    <div className="h-52 w-full">
      <ResponsiveContainer width="100%" height="100%">
        <AreaChart data={points} margin={{ top: 6, right: 8, left: -12, bottom: 0 }}>
          <defs>
            <linearGradient id="rxFill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#34d399" stopOpacity={0.35} />
              <stop offset="100%" stopColor="#34d399" stopOpacity={0.02} />
            </linearGradient>
            <linearGradient id="txFill" x1="0" y1="0" x2="0" y2="1">
              <stop offset="0%" stopColor="#fbbf24" stopOpacity={0.3} />
              <stop offset="100%" stopColor="#fbbf24" stopOpacity={0.02} />
            </linearGradient>
          </defs>
          <CartesianGrid stroke="#1c2836" strokeDasharray="3 6" vertical={false} />
          <XAxis dataKey="t" tick={{ fill: "#7b8ca1", fontSize: 10 }} tickLine={false} axisLine={false} minTickGap={50} />
          <YAxis tick={{ fill: "#7b8ca1", fontSize: 10 }} tickLine={false} axisLine={false} width={54} unit="K" />
          <Tooltip contentStyle={tooltipStyle} labelStyle={{ color: "#9fb0c4" }} formatter={(value) => [`${value} KiB/s`]} />
          <Area type="monotone" dataKey="rx" name="Receive" stroke="#34d399" strokeWidth={1.6} fill="url(#rxFill)" isAnimationActive={false} />
          <Area type="monotone" dataKey="tx" name="Transmit" stroke="#fbbf24" strokeWidth={1.6} fill="url(#txFill)" isAnimationActive={false} />
        </AreaChart>
      </ResponsiveContainer>
    </div>
  );
}
