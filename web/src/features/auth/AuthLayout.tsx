import type { ReactNode } from "react";
import { Logo } from "../../components/Logo";
import { Preferences } from "../../components/Preferences";
import { useI18n } from "../../i18n";

const desks = Array.from({ length: 30 }, (_, i) => ({ x: i % 5, y: Math.floor(i / 5) }));

/** Decorative room plan. It shows no state, so nobody reads it as real data. */
function RoomPlan() {
  return (
    <svg viewBox="0 0 300 372" aria-hidden="true" className="w-full max-w-sm">
      <rect x="90" y="4" width="120" height="8" rx="4" className="fill-white/70" />
      {desks.map(({ x, y }) => (
        <g key={`${x}-${y}`} transform={`translate(${x * 60 + 8} ${y * 56 + 40})`}>
          <rect width="44" height="26" rx="4" className="fill-white/10 stroke-white/60" />
          <rect x="13" y="5" width="18" height="4" rx="2" className="fill-white/70" />
          <circle cx="22" cy="37" r="5" className="fill-white/25" />
        </g>
      ))}
    </svg>
  );
}

export function AuthLayout({
  title,
  intro,
  children,
}: {
  title: string;
  intro?: string;
  children: ReactNode;
}) {
  const { t } = useI18n();
  return (
    <div className="grid min-h-dvh lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)]">
      <div className="flex flex-col p-6 sm:p-10">
        <header className="flex flex-wrap items-center justify-between gap-3">
          <Logo />
          <Preferences />
        </header>
        <main className="mx-auto flex w-full max-w-sm flex-1 flex-col justify-center gap-6 py-10">
          <div className="space-y-2">
            <h1 className="text-3xl font-semibold">{title}</h1>
            {intro && <p className="text-muted">{intro}</p>}
          </div>
          {children}
        </main>
      </div>
      <div className="hidden flex-col items-center justify-center gap-10 bg-[#4338b8] p-10 text-white lg:flex">
        <RoomPlan />
        <p className="max-w-sm text-center text-xl">{t("app.tagline")}</p>
      </div>
    </div>
  );
}
