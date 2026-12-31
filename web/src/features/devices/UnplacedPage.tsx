import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { useFormat } from "../../lib/format";
import { unplacedQuery } from "../rooms/queries";
import { StateBadge } from "../rooms/state";
import { InstallDialog } from "./InstallDialog";
import { PlaceForm } from "./PlaceForm";

export function UnplacedPage() {
  const { t } = useI18n();
  const f = useFormat();
  const [installing, setInstalling] = useState(false);
  const devices = useQuery(unplacedQuery);
  let content;
  if (devices.isPending) content = <Loading />;
  else if (!devices.data)
    content = <LoadError error={devices.error} retry={() => void devices.refetch()} />;
  else if (devices.data.length === 0)
    content = <p className="py-16 text-center text-muted">{t("unplaced.empty")}</p>;
  else
    content = (
      <ul className="mt-6 divide-y divide-line rounded-lg border border-line bg-surface">
        {devices.data.map((d) => (
          <li key={d.id} className="flex flex-wrap items-start justify-between gap-4 p-4">
            <div className="space-y-1">
              <p className="text-lg font-semibold">
                <bdi>{d.shortCode}</bdi>
              </p>
              <p className="flex flex-wrap items-center gap-2 text-sm text-muted">
                <StateBadge state={d.state} />
                {d.os === "windows" ? "Windows" : "Linux"}
                {" · "}
                {d.lastSeenAt
                  ? t("device.lastSeen", { time: f.ago(d.lastSeenAt) })
                  : t("device.never")}
              </p>
            </div>
            <PlaceForm id={d.id} shortCode={d.shortCode} code={d.code ?? ""} />
          </li>
        ))}
      </ul>
    );
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">{t("unplaced.title")}</h1>
        <Button onClick={() => setInstalling(true)}>{t("install.open")}</Button>
      </div>
      <p className="mt-2 max-w-prose text-muted">{t("unplaced.text")}</p>
      {content}
      {installing && <InstallDialog onClose={() => setInstalling(false)} />}
    </>
  );
}
