import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";
import { useUser } from "../auth/session";
import { NewTicketDialog } from "./NewTicketDialog";
import { TicketList } from "./TicketList";

export function DeviceTickets({ id, name }: { id: string; name: string }) {
  const { t } = useI18n();
  const user = useUser();
  const [creating, setCreating] = useState(false);
  const tickets = useQuery({
    queryKey: ["tickets", "device", id],
    queryFn: async () =>
      (await unwrap(api.GET("/devices/{id}/tickets", { params: { path: { id } } }))).items,
  });
  let content;
  if (tickets.isPending) content = <Loading />;
  else if (!tickets.data)
    content = <LoadError error={tickets.error} retry={() => void tickets.refetch()} />;
  else if (tickets.data.length === 0)
    content = <p className="text-muted">{t("tickets.noHistory")}</p>;
  else content = <TicketList tickets={tickets.data} />;
  return (
    <section className="rounded-lg border border-line bg-surface p-5">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <h2 className="text-lg font-semibold">{t("tickets.history")}</h2>
        {user.role !== "direction" && (
          <Button variant="secondary" onClick={() => setCreating(true)}>
            {t("tickets.create")}
          </Button>
        )}
      </div>
      {content}
      {creating && <NewTicketDialog deviceId={id} name={name} onClose={() => setCreating(false)} />}
    </section>
  );
}
