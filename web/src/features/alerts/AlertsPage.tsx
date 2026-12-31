import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type Alert, type Incident } from "../../lib/api";
import { AlertItem, IncidentItem, listClass } from "./AlertItems";
import { alertsQuery } from "./queries";

function Lists({
  incidents,
  alerts,
  empty,
}: {
  incidents: Incident[];
  alerts: Alert[];
  empty: string;
}) {
  const { t } = useI18n();
  if (incidents.length + alerts.length === 0)
    return <p className="py-16 text-center text-muted">{empty}</p>;
  return (
    <div className="space-y-8">
      {incidents.length > 0 && (
        <section>
          <h2 className="mb-3 text-lg font-semibold">{t("alerts.incidents")}</h2>
          <ul className={listClass}>
            {incidents.map((n) => (
              <IncidentItem key={n.id} incident={n} />
            ))}
          </ul>
        </section>
      )}
      {alerts.length > 0 && (
        <section>
          <h2 className="mb-3 text-lg font-semibold">{t("alerts.devices")}</h2>
          <ul className={listClass}>
            {alerts.map((a) => (
              <AlertItem key={a.id} alert={a} />
            ))}
          </ul>
        </section>
      )}
    </div>
  );
}

function OpenAlerts() {
  const { t } = useI18n();
  const alerts = useQuery(alertsQuery);
  if (alerts.isPending) return <Loading />;
  if (!alerts.data) return <LoadError error={alerts.error} retry={() => void alerts.refetch()} />;
  return <Lists {...alerts.data} empty={t("alerts.none")} />;
}

function PastAlerts() {
  const { t } = useI18n();
  const past = useInfiniteQuery({
    queryKey: ["alerts", "past"],
    initialPageParam: "",
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET("/alerts/past", { params: { query: pageParam ? { cursor: pageParam } : {} } }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
  if (past.isPending) return <Loading />;
  if (!past.data) return <LoadError error={past.error} retry={() => void past.refetch()} />;
  return (
    <>
      <Lists
        incidents={past.data.pages.flatMap((p) => p.incidents)}
        alerts={past.data.pages.flatMap((p) => p.alerts)}
        empty={t("alerts.nonePast")}
      />
      {past.hasNextPage && (
        <Button
          variant="secondary"
          className="mt-4"
          disabled={past.isFetchingNextPage}
          onClick={() => void past.fetchNextPage()}
        >
          {t("app.more")}
        </Button>
      )}
    </>
  );
}

export function AlertsPage() {
  const { t } = useI18n();
  const [view, setView] = useState<"now" | "past">("now");
  return (
    <>
      <div className="mb-6 flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">{t("alerts.title")}</h1>
        <div role="group" aria-label={t("room.view")} className="flex gap-2">
          {(["now", "past"] as const).map((v) => (
            <button
              key={v}
              type="button"
              aria-pressed={view === v}
              onClick={() => setView(v)}
              className="min-h-10 rounded-md border border-control px-3 text-sm font-medium aria-pressed:border-accent aria-pressed:bg-accent-soft"
            >
              {t(`alerts.${v}`)}
            </button>
          ))}
        </div>
      </div>
      {view === "now" ? <OpenAlerts /> : <PastAlerts />}
    </>
  );
}
