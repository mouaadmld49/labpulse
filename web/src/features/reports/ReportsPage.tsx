import { keepPreviousData, useMutation, useQuery } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { Button, ErrorMessage, Field, inputClass, LoadError, Loading } from "../../components/ui";
import { useI18n, type MessageKey } from "../../i18n";
import { api, unwrap, type Report } from "../../lib/api";
import { useFormat } from "../../lib/format";
import type { Locale } from "../../lib/preferences";
import { roomsQuery } from "../rooms/queries";
import { presetPeriod, presets } from "./period";

const chip =
  "min-h-10 rounded-md border border-control px-3 text-sm font-medium aria-pressed:border-accent aria-pressed:bg-accent-soft";

export function ReportsPage() {
  const { t, locale } = useI18n();
  const rooms = useQuery(roomsQuery);
  const [today] = useState(() => new Date());
  const [period, setPeriod] = useState(() => presetPeriod("month", today));
  const [room, setRoom] = useState("");
  const [language, setLanguage] = useState<Locale>(locale);
  const query = { ...period, ...(room ? { room } : {}) };
  const complete = period.from !== "" && period.to !== "";

  const report = useQuery({
    queryKey: ["report", query],
    queryFn: () => unwrap(api.GET("/reports", { params: { query } })),
    enabled: complete,
    placeholderData: keepPreviousData,
    retry: false,
  });
  const download = useMutation({
    mutationFn: async (format: "pdf" | "xlsx") => {
      const { data, error, response } = await api
        .GET("/reports/file", {
          params: { query: { ...query, format, lang: language } },
          parseAs: "blob",
        })
        .catch(() => ({ data: undefined, error: undefined, response: undefined }));
      const file = await unwrap(
        response
          ? Promise.resolve({ data: data as Blob, error, response })
          : Promise.reject(new Error("network")),
      );
      const name = /filename="([^"]+)"/.exec(response?.headers.get("Content-Disposition") ?? "");
      const link = document.createElement("a");
      link.href = URL.createObjectURL(file);
      link.download = name?.[1] ?? `labpulse.${format}`;
      link.click();
      setTimeout(() => URL.revokeObjectURL(link.href), 10_000);
    },
  });

  let content;
  if (report.isPending) content = <Loading />;
  else if (!report.data || report.isError)
    content = <LoadError error={report.error} retry={() => void report.refetch()} />;
  else
    content = (
      <div className={report.isPlaceholderData ? "opacity-50" : ""}>
        <Figures report={report.data} />
      </div>
    );

  return (
    <>
      <h1 className="text-2xl font-semibold">{t("reports.title")}</h1>
      <p className="mt-1 text-muted">{t("reports.privacy")}</p>
      <section className="my-6 space-y-5 rounded-lg border border-line bg-surface p-5">
        <div role="group" aria-label={t("reports.period")} className="flex flex-wrap gap-2">
          {presets.map((p) => {
            const value = presetPeriod(p, today);
            return (
              <button
                key={p}
                type="button"
                className={chip}
                aria-pressed={value.from === period.from && value.to === period.to}
                onClick={() => setPeriod(value)}
              >
                {t(`reports.${p}`)}
              </button>
            );
          })}
        </div>
        <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
          {(["from", "to"] as const).map((side) => (
            <Field key={side} label={t(`reports.${side}`)}>
              {(ids) => (
                <input
                  {...ids}
                  type="date"
                  value={period[side]}
                  onChange={(event) => setPeriod({ ...period, [side]: event.target.value })}
                  className={inputClass}
                />
              )}
            </Field>
          ))}
          <Field label={t("tickets.room")}>
            {(ids) => (
              <select
                {...ids}
                value={room}
                onChange={(event) => setRoom(event.target.value)}
                className={inputClass}
              >
                <option value="">{t("tickets.allRooms")}</option>
                {rooms.data?.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
              </select>
            )}
          </Field>
          <Field label={t("reports.language")}>
            {(ids) => (
              <select
                {...ids}
                value={language}
                onChange={(event) => setLanguage(event.target.value as Locale)}
                className={inputClass}
              >
                <option value="fr">Français</option>
                <option value="ar">العربية</option>
              </select>
            )}
          </Field>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <Button disabled={download.isPending || !complete} onClick={() => download.mutate("pdf")}>
            {t("reports.pdf")}
          </Button>
          <Button
            variant="secondary"
            disabled={download.isPending || !complete}
            onClick={() => download.mutate("xlsx")}
          >
            {t("reports.excel")}
          </Button>
          <span role="status" className="text-muted">
            {download.isPending && t("reports.making")}
          </span>
        </div>
        {download.isError && <ErrorMessage error={download.error} />}
      </section>
      {complete && content}
    </>
  );
}

function useDuration() {
  const { t } = useI18n();
  return (hours: number | null) => {
    if (hours === null) return "–";
    if (hours < 1) return t("reports.lessThanHour");
    if (hours < 48) return t("reports.hours", { count: String(Math.round(hours)) });
    return t("reports.days", { count: String(Math.round(hours / 24)) });
  };
}

function Figure({ label, value, note }: { label: string; value: string; note?: string }) {
  return (
    <div className="rounded-lg border border-line bg-surface p-4">
      <dt className="text-sm text-muted">{label}</dt>
      <dd>
        <span className="block text-2xl font-semibold">{value}</span>
        {note && <span className="text-sm text-muted">{note}</span>}
      </dd>
    </div>
  );
}

function Table({ title, head, rows }: { title: string; head: string[]; rows: ReactNode[][] }) {
  return (
    <div
      role="region"
      aria-label={title}
      tabIndex={0}
      className="overflow-x-auto rounded-lg border border-line bg-surface"
    >
      <table className="w-full">
        <thead className="border-b border-line text-sm text-muted">
          <tr>
            {head.map((h, i) => (
              <th
                key={h}
                scope="col"
                className={`px-4 py-3 font-medium ${i === 0 ? "text-start" : "text-end"}`}
              >
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {rows.map((row, y) => (
            <tr key={y}>
              {row.map((cell, x) =>
                x === 0 ? (
                  <th key={x} scope="row" className="px-4 py-2.5 text-start font-medium">
                    <bdi>{cell}</bdi>
                  </th>
                ) : (
                  <td key={x} className="px-4 py-2.5 text-end tabular-nums">
                    {cell}
                  </td>
                ),
              )}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

/** Horizontal bars, each with its name and its number: no legend is needed. */
function Bars({ title, lines }: { title: string; lines: { label: string; count: number }[] }) {
  const top = Math.max(1, ...lines.map((l) => l.count));
  return (
    <section>
      <h2 className="mb-3 text-lg font-semibold">{title}</h2>
      <ul className="space-y-2 rounded-lg border border-line bg-surface p-4">
        {lines.map((l) => (
          <li key={l.label} className="grid grid-cols-[2fr_3fr_2.5rem] items-center gap-3">
            <span>{l.label}</span>
            <span
              aria-hidden="true"
              className="h-3 rounded-e bg-accent"
              style={{ width: `${(l.count / top) * 100}%` }}
            />
            <span className="text-end tabular-nums">{l.count}</span>
          </li>
        ))}
      </ul>
    </section>
  );
}

function Figures({ report }: { report: Report }) {
  const { t } = useI18n();
  const f = useFormat();
  const duration = useDuration();
  const { total } = report;
  const empty =
    total.alerts + total.incidents + total.opened + total.closed + total.stillOpen === 0;
  return (
    <div className="space-y-8">
      <dl className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <Figure label={t("reports.computers")} value={f.number(total.computers)} />
        <Figure
          label={t("reports.alerts")}
          value={f.number(total.alerts)}
          note={t("reports.critical", { count: f.number(total.critical) })}
        />
        <Figure label={t("reports.incidents")} value={f.number(total.incidents)} />
        <Figure label={t("reports.opened")} value={f.number(total.opened)} />
        <Figure
          label={t("reports.closed")}
          value={f.number(total.closed)}
          note={t("reports.repaired", { count: f.number(total.repaired) })}
        />
        <Figure label={t("reports.stillOpen")} value={f.number(total.stillOpen)} />
        <Figure
          label={t("reports.repairTime")}
          value={duration(total.repairHours)}
          {...(total.repairHours === null ? {} : { note: t("reports.repairTimeHint") })}
        />
      </dl>
      {empty && <p className="py-6 text-center text-muted">{t("reports.empty")}</p>}
      {report.rooms.length > 1 && (
        <section>
          <h2 className="mb-3 text-lg font-semibold">{t("reports.byRoom")}</h2>
          <Table
            title={t("reports.byRoom")}
            head={[
              t("tickets.room"),
              t("reports.computers"),
              t("reports.alerts"),
              t("reports.incidents"),
              t("reports.opened"),
              t("reports.closed"),
              t("reports.repairTime"),
            ]}
            rows={report.rooms.map((r) => [
              r.name,
              r.computers,
              r.alerts,
              r.incidents,
              r.opened,
              r.closed,
              duration(r.repairHours),
            ])}
          />
        </section>
      )}
      <div className="grid items-start gap-6 lg:grid-cols-2">
        {report.alertKinds.length > 0 && (
          <Bars
            title={t("reports.alertKinds")}
            lines={report.alertKinds.map((l) => ({
              label: t(`rule.${l.key}` as MessageKey).replace(/ \([^)]*\)$/, ""),
              count: l.count,
            }))}
          />
        )}
        {report.ticketKinds.length > 0 && (
          <Bars
            title={t("reports.ticketKinds")}
            lines={report.ticketKinds.map((l) => ({
              label: t(`kind.${l.key}` as MessageKey),
              count: l.count,
            }))}
          />
        )}
      </div>
      {report.weakest.length > 0 && (
        <section>
          <h2 className="mb-3 text-lg font-semibold">{t("reports.weakest")}</h2>
          <Table
            title={t("reports.weakest")}
            head={[t("users.name"), t("nav.tickets"), t("reports.alerts"), t("reports.score")]}
            rows={report.weakest.map((w) => [w.label, w.tickets, w.alerts, w.score ?? "–"])}
          />
        </section>
      )}
    </div>
  );
}
