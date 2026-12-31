import { useQuery } from "@tanstack/react-query";
import { LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";
import { AlertItem } from "./AlertItems";

/** The score is always shown with its calculation. */
export function HealthCard({ id }: { id: string }) {
  const { t } = useI18n();
  const health = useQuery({
    queryKey: ["health", id],
    queryFn: () => unwrap(api.GET("/devices/{id}/health", { params: { path: { id } } })),
  });
  if (health.isPending) return <Loading />;
  if (!health.data) return <LoadError error={health.error} retry={() => void health.refetch()} />;
  const { score, reasons, alerts } = health.data;
  return (
    <section className="grid gap-6 rounded-lg border border-line bg-surface p-5 lg:grid-cols-[18rem_1fr]">
      <div>
        <h2 className="text-lg font-semibold">{t("health.title")}</h2>
        <p className="mt-2 text-3xl font-semibold">{t("health.score", { score: String(score) })}</p>
        {reasons.length === 0 ? (
          <p className="mt-2 text-muted">{t("health.perfect")}</p>
        ) : (
          <dl className="mt-3 space-y-1">
            <div className="flex justify-between gap-4 text-muted">
              <dt>{t("health.start")}</dt>
              <dd className="tabular-nums">100</dd>
            </div>
            {reasons.map(({ reason, points }) => (
              <div key={reason} className="flex justify-between gap-4">
                <dt>
                  {reason === "age" || reason === "repairs"
                    ? t(`health.${reason}`)
                    : t(`rule.${reason}`).replace(/ \([^)]*\)$/, "")}
                </dt>
                <dd dir="ltr" className="tabular-nums">
                  −{points}
                </dd>
              </div>
            ))}
          </dl>
        )}
      </div>
      <div>
        <h3 className="font-semibold">{t("health.alerts")}</h3>
        {alerts.length === 0 ? (
          <p className="mt-2 text-muted">{t("health.noAlerts")}</p>
        ) : (
          <ul className="mt-2 max-h-96 divide-y divide-line overflow-y-auto rounded-md border border-line">
            {alerts.map((a) => (
              <AlertItem key={a.id} alert={a} onDevicePage />
            ))}
          </ul>
        )}
      </div>
    </section>
  );
}
