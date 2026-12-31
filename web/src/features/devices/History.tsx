import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { lazy, Suspense, useCallback, useState } from "react";
import { LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type HistoryPoint } from "../../lib/api";
import { useFormat } from "../../lib/format";
import type { Measure } from "./HistoryChart";

// The chart library is heavy: it is loaded only on this page.
const HistoryChart = lazy(() => import("./HistoryChart"));

const spans = ["24h", "7d", "12m"] as const;
type Span = (typeof spans)[number];
const measures: readonly Measure[] = ["cpu", "ram", "temperature"];

function Chart({
  points,
  measure,
  span,
}: {
  points: HistoryPoint[];
  measure: Measure;
  span: Span;
}) {
  const { t, locale } = useI18n();
  const f = useFormat();
  const tag = locale === "ar" ? "ar-MA" : "fr-MA";
  const axisTime = useCallback(
    (at: number) =>
      new Date(at).toLocaleString(
        tag,
        span === "24h"
          ? { hour: "2-digit", minute: "2-digit" }
          : span === "7d"
            ? { weekday: "short", day: "numeric" }
            : { month: "short" },
      ),
    [tag, span],
  );
  const format = measure === "temperature" ? f.celsius : f.percent;
  const describe = (point: HistoryPoint) => {
    const { min, avg, max } = point[measure];
    if (min === null || avg === null || max === null) return null;
    return {
      value: format(Math.round(avg)),
      range: t("device.range", { min: format(Math.round(min)), max: format(Math.round(max)) }),
      time: span === "12m" ? f.date(point.at) : f.dateTime(point.at),
    };
  };
  const title = t(`device.${measure}`);
  if (points.every((p) => p[measure].avg === null))
    return (
      <div>
        <h3 className="font-medium">{title}</h3>
        <p className="py-6 text-muted">
          {t(measure === "temperature" ? "device.noTemperature" : "device.noHistory")}
        </p>
      </div>
    );
  return (
    <div>
      <h3 className="font-medium">
        {title}{" "}
        <span className="font-normal text-muted">({measure === "temperature" ? "°C" : "%"})</span>
      </h3>
      <Suspense fallback={<div className="h-40" />}>
        <HistoryChart
          points={points}
          measure={measure}
          label={`${title}, ${t(`device.span.${span}`)}`}
          axisTime={axisTime}
          describe={describe}
        />
      </Suspense>
    </div>
  );
}

function Values({ points, span }: { points: HistoryPoint[]; span: Span }) {
  const { t } = useI18n();
  const f = useFormat();
  const [open, setOpen] = useState(false);
  return (
    <details className="mt-4" onToggle={(event) => setOpen(event.currentTarget.open)}>
      <summary className="cursor-pointer font-medium text-accent">{t("device.values")}</summary>
      {open && (
        <div className="mt-3 max-h-96 overflow-auto rounded-md border border-line">
          <table className="w-full text-sm">
            <thead className="sticky top-0 bg-surface text-muted">
              <tr>
                {[t("device.time"), ...measures.map((m) => t(`device.${m}`))].map((label) => (
                  <th key={label} scope="col" className="px-3 py-2 text-start font-medium">
                    {label}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-line tabular-nums">
              {points
                .filter((p) => measures.some((m) => p[m].avg !== null))
                .toReversed()
                .map((p) => (
                  <tr key={p.at}>
                    <th scope="row" className="px-3 py-1.5 text-start font-normal">
                      {span === "12m" ? f.date(p.at) : f.dateTime(p.at)}
                    </th>
                    {measures.map((m) => {
                      const format = m === "temperature" ? f.celsius : f.percent;
                      const { min, avg, max } = p[m];
                      return (
                        <td key={m} className="px-3 py-1.5">
                          {avg === null || min === null || max === null
                            ? "–"
                            : `${format(Math.round(avg))} (${t("device.range", { min: format(Math.round(min)), max: format(Math.round(max)) })})`}
                        </td>
                      );
                    })}
                  </tr>
                ))}
            </tbody>
          </table>
        </div>
      )}
    </details>
  );
}

export function History({ id }: { id: string }) {
  const { t } = useI18n();
  const [span, setSpan] = useState<Span>("24h");
  const history = useQuery({
    queryKey: ["history", id, span],
    queryFn: async () => ({
      span,
      points: (
        await unwrap(
          api.GET("/devices/{id}/history", { params: { path: { id }, query: { span } } }),
        )
      ).points,
    }),
    // Keeps the previous curves on screen while another period loads.
    placeholderData: keepPreviousData,
    refetchInterval: 60_000,
  });
  let content;
  if (history.isPending) content = <Loading />;
  else if (!history.data)
    content = <LoadError error={history.error} retry={() => void history.refetch()} />;
  else if (history.data.points.every((p) => measures.every((m) => p[m].avg === null)))
    content = <p className="py-10 text-center text-muted">{t("device.noHistory")}</p>;
  else {
    const { points, span: shown } = history.data;
    content = (
      <div className={history.isPlaceholderData ? "opacity-50" : ""}>
        <p className="mb-4 text-sm text-muted">{t("device.chartHint")}</p>
        <div className="space-y-6">
          {measures.map((measure) => (
            <Chart key={measure} points={points} measure={measure} span={shown} />
          ))}
        </div>
        <Values points={points} span={shown} />
      </div>
    );
  }
  return (
    <section className="rounded-lg border border-line bg-surface p-5">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">{t("device.history")}</h2>
        <div role="group" aria-label={t("device.history")} className="flex gap-2">
          {spans.map((s) => (
            <button
              key={s}
              type="button"
              aria-pressed={span === s}
              onClick={() => setSpan(s)}
              className="min-h-10 rounded-md border border-control px-3 text-sm font-medium aria-pressed:border-accent aria-pressed:bg-accent-soft"
            >
              {t(`device.span.${s}`)}
            </button>
          ))}
        </div>
      </div>
      {content}
    </section>
  );
}
