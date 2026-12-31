import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { Button, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import type { Room } from "../../lib/api";
import { IncidentItem, listClass } from "../alerts/AlertItems";
import { alertsQuery } from "../alerts/queries";
import { useUser } from "../auth/session";
import { openTicketsQuery } from "../tickets/queries";
import { TicketList } from "../tickets/TicketList";
import { roomsQuery } from "./queries";
import { RoomDialog } from "./RoomDialog";
import { bySeverity, countStates, fills, isProblem, StateIcon, states } from "./state";

/** The room in miniature: each computer at its real place. The text beside it
 * says the same thing, so it is hidden from screen readers. */
function MiniPlan({ room }: { room: Room }) {
  const seated = new Map(room.devices.map((d) => [d.seat && `${d.seat.x},${d.seat.y}`, d]));
  return (
    <div
      dir="ltr"
      aria-hidden="true"
      className="grid w-fit gap-1"
      style={{ gridTemplateColumns: `repeat(${room.columns}, 1rem)` }}
    >
      {Array.from({ length: room.rows * room.columns }, (_, i) => {
        const device = seated.get(`${i % room.columns},${Math.floor(i / room.columns)}`);
        return (
          <span
            key={i}
            className={`grid h-3.5 place-items-center rounded-[3px] ${!device ? "bg-line/50" : device.state === "online" ? "bg-online/50" : `border ${fills[device.state]}`}`}
          >
            {device && isProblem(device.state) && (
              <StateIcon state={device.state} className="size-2.5" />
            )}
          </span>
        );
      })}
    </div>
  );
}

function RoomCard({ room }: { room: Room }) {
  const { t } = useI18n();
  const counts = countStates(room.devices);
  return (
    <Link
      to="/salles/$code"
      params={{ code: room.code }}
      className="flex flex-col gap-4 rounded-lg border border-line bg-surface p-5 hover:border-accent"
    >
      <h2 className="flex items-baseline gap-2 text-lg font-semibold">
        <bdi>{room.name}</bdi>
        <bdi className="text-sm font-normal text-muted">{room.code}</bdi>
      </h2>
      <MiniPlan room={room} />
      <ul className="mt-auto flex flex-wrap gap-x-4 gap-y-1 text-sm">
        {room.devices.length === 0 && <li className="text-muted">{t("rooms.noDevices")}</li>}
        {states
          .filter((state) => counts[state] > 0)
          .map((state) => (
            <li
              key={state}
              className={`inline-flex items-center gap-1 ${isProblem(state) ? "font-semibold" : "text-muted"}`}
            >
              <StateIcon state={state} />
              {t(`state.${state}`)} {counts[state]}
            </li>
          ))}
      </ul>
    </Link>
  );
}

export function RoomsPage() {
  const { t } = useI18n();
  const user = useUser();
  const rooms = useQuery(roomsQuery);
  const alerts = useQuery(alertsQuery);
  const incidents = alerts.data?.incidents ?? [];
  const tickets = useQuery(openTicketsQuery);
  const urgent = tickets.data?.filter((x) => x.priority <= 2) ?? [];
  const [adding, setAdding] = useState(false);
  const isAdmin = user.role === "admin";

  let content;
  if (rooms.isPending) content = <Loading />;
  else if (!rooms.data)
    content = <LoadError error={rooms.error} retry={() => void rooms.refetch()} />;
  else if (rooms.data.length === 0)
    content = (
      <div className="mt-6 rounded-lg border border-dashed border-control px-6 py-16 text-center">
        <h2 className="text-lg font-medium">{t("rooms.empty.title")}</h2>
        <p className="mt-1 text-muted">{t(isAdmin ? "rooms.empty.text" : "rooms.empty.viewer")}</p>
      </div>
    );
  else {
    const problems = rooms.data.flatMap((r) => r.devices).filter((d) => isProblem(d.state)).length;
    content = (
      <>
        <p className="mt-1 text-lg text-muted">
          {problems === 0 ? t("rooms.allGood") : t("rooms.toCheck", { count: String(problems) })}
        </p>
        {incidents.length > 0 && (
          <section className="mt-6">
            <h2 className="mb-3 text-lg font-semibold">{t("alerts.incidents")}</h2>
            <ul className={listClass}>
              {incidents.map((n) => (
                <IncidentItem key={n.id} incident={n} />
              ))}
            </ul>
          </section>
        )}
        {urgent.length > 0 && (
          <section className="mt-6">
            <h2 className="mb-3 text-lg font-semibold">{t("tickets.urgent")}</h2>
            <TicketList tickets={urgent.slice(0, 5)} />
          </section>
        )}
        <ul className="mt-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-3">
          {bySeverity(rooms.data).map((room) => (
            <li key={room.id} className="grid">
              <RoomCard room={room} />
            </li>
          ))}
        </ul>
      </>
    );
  }
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">{t("rooms.title")}</h1>
        {isAdmin && <Button onClick={() => setAdding(true)}>{t("rooms.add")}</Button>}
      </div>
      {content}
      {adding && <RoomDialog onClose={() => setAdding(false)} />}
    </>
  );
}
