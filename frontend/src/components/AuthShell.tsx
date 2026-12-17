import type { ReactNode } from "react";

export function AuthShell({
  title,
  subtitle,
  children,
  footer,
}: {
  title: string;
  subtitle: string;
  children: ReactNode;
  footer?: ReactNode;
}) {
  return (
    <div className="relative flex min-h-screen items-center justify-center px-4 py-10">
      <div className="pointer-events-none absolute inset-0 overflow-hidden">
        <div className="absolute -top-40 left-1/4 h-[420px] w-[420px] rounded-full bg-ice-500/10 blur-[120px]" />
        <div className="absolute -bottom-40 right-1/4 h-[360px] w-[360px] rounded-full bg-indigo-500/10 blur-[120px]" />
        <div
          className="absolute inset-0 opacity-[0.18]"
          style={{
            backgroundImage:
              "linear-gradient(rgba(148,163,184,0.14) 1px, transparent 1px), linear-gradient(90deg, rgba(148,163,184,0.14) 1px, transparent 1px)",
            backgroundSize: "52px 52px",
            maskImage: "radial-gradient(ellipse at center, black 20%, transparent 72%)",
          }}
        />
      </div>

      <div className="relative w-full max-w-[420px] animate-fadeup">
        <div className="mb-8 flex items-center justify-center gap-3">
          <div className="grid h-11 w-11 place-items-center rounded-2xl border border-ice-400/30 bg-gradient-to-br from-ice-500/25 to-ink-800 text-lg font-bold text-ice-300 shadow-glow">
            D
          </div>
          <div>
            <p className="text-base font-semibold tracking-[0.18em] text-slate-100">DINHOOS</p>
            <p className="text-[10px] uppercase tracking-[0.28em] text-slate-500">Home Server Console</p>
          </div>
        </div>

        <div className="panel p-6 sm:p-7">
          <h1 className="text-xl font-semibold text-slate-50">{title}</h1>
          <p className="mt-1.5 text-sm leading-relaxed text-slate-400">{subtitle}</p>
          <div className="mt-6">{children}</div>
        </div>
        {footer && <div className="mt-5 text-center text-xs text-slate-500">{footer}</div>}
      </div>
    </div>
  );
}
