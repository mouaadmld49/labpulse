import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { LoadError, Loading, NotFoundMessage, secondaryLink } from "../../components/ui";
import { useI18n } from "../../i18n";
import type { Device, DeviceState, Room } from "../../lib/api";
import { useFormat } from "../../lib/format";
import { IncidentItem, listClass } from "../alerts/AlertItems";
import { alertsQuery } from "../alerts/queries";
import { useUser } from "../auth/session";
import { roomsQuery } from "./queries";
import { countStates, fills, StateBadge, StateIcon, states } from "./state";

function Seat({ device, faded }: { device: Device; faded: boolean }) {
  const { t } = useI18n();
  return (
    <Link
      to="/postes/$id"
      params={{ id: device.id }}
      className={`flex h-full min-h-20 flex-col justify-between rounded-md border-2 p-2 hover:ring-2 hover:ring-accent ${fills[device.state]} ${faded ? "opacity-25" : ""}`}
    >
      <span className="flex items-center justify-between gap-1">
        {/* Inside a room, the part after "S1-" is enough. */}
        <bdi className="font-semibold">{device.code?.split("-")[1] ?? device.shortCode}</bdi>
        <StateIcon state={device.state} className="size-5" />
      </span>
      <span dir="auto" className="text-xs leading-tight">
        {t(`state.${device.state}`)}
      </span>
    </Link>
  );
}

function Plan({ room, only }: { room: Room; only: DeviceState | null }) {
  const { t } = useI18n();
  const beside = room.devices.filter((d) => !d.seat);
  return (
    <>
      {/* Always left to right: a plan is a picture of the room, not a text. */}
      <div dir="ltr" className="overflow-x-auto pb-2">
        <div className="mx-auto w-fit min-w-full sm:min-w-0">
          <p
            dir="auto"
            className="mb-4 rounded bg-line/60 py-1 text-center text-sm font-medium text-muted"
          >
            {t("room.front")}
          </p>
          <ul
            className="grid gap-2"
            style={{
              gridTemplateColumns: `repeat(${room.columns}, minmax(5.75rem, 8rem))`,
              gridTemplateRows: `repeat(${room.rows}, minmax(5rem, auto))`,
            }}
          >
            {room.devices.map(
              (device) =>
                device.seat && (
                  <li
                    key={device.id}
                    style={{ gridColumn: device.seat.x + 1, gridRow: device.seat.y + 1 }}
                  >
                    <Seat device={device} faded={only !== null && only !== device.state} />
                  </li>
                ),
            )}
          </ul>
        </div>
      </div>
      {beside.length > 0 && (
        <section className="mt-8">
          <h2 className="font-semibold">{t("room.beside")}</h2>
          <ul className="mt-3 grid grid-cols-[repeat(auto-fill,minmax(6rem,1fr))] gap-2">
            {beside.map((device) => (
              <li key={device.id}>
                <Seat device={device} faded={only !== null && only !== device.state} />
              </li>
            ))}
          </ul>
        </section>
      )}
    </>
  );
}

function List({ devices }: { devices: Device[] }) {
  const { t } = useI18n();
  const f = useFormat();
  const value = (v: number | null, format: (n: number) => string) => (v === null ? "–" : format(v));
  return (
    <div className="overflow-x-auto rounded-lg border border-line bg-surface">
      <table className="w-full">
        <thead className="border-b border-line text-sm text-muted">
          <tr>
            {[
              t("users.name"),
              t("users.status"),
              t("device.cpu"),
              t("device.ram"),
              t("device.temperature"),
            ].map((label) => (
              <th key={label} scope="col" className="px-4 py-3 text-start font-medium">
                {label}
              </th>
            ))}
          </tr>
        </thead>
        <tbody className="divide-y divide-line">
          {devices.map((d) => (
            <tr key={d.id}>
              <th scope="row" className="px-4 py-2.5 text-start">
                <Link
                  to="/postes/$id"
                  params={{ id: d.id }}
                  className="font-medium text-accent underline"
                >
                  <bdi>{d.code ?? d.shortCode}</bdi>
                </Link>
              </th>
              <td className="px-4 py-2.5">
                <StateBadge state={d.state} />
              </td>
              <td className="px-4 py-2.5 tabular-nums">{value(d.cpu, f.percent)}</td>
              <td className="px-4 py-2.5 tabular-nums">{value(d.ram, f.percent)}</td>
              <td className="px-4 py-2.5 tabular-nums">{value(d.temperature, f.celsius)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

const chip =
  "inline-flex min-h-10 items-center gap-1.5 rounded-md border border-control px-3 text-sm font-medium aria-pressed:border-accent aria-pressed:bg-accent-soft";

export function RoomPage({ code }: { code: string }) {
  const { t } = useI18n();
  const user = useUser();
  const rooms = useQuery(roomsQuery);
  const alerts = useQuery(alertsQuery);
  const [only, setOnly] = useState<DeviceState | null>(null);
  const [view, setView] = useState<"plan" | "list">(() =>
    // On a phone, a plan does not fit: the list is easier to read.
    window.matchMedia("(max-width: 639px)").matches ? "list" : "plan",
  );
  if (rooms.isPending) return <Loading />;
  if (!rooms.data) return <LoadError error={rooms.error} retry={() => void rooms.refetch()} />;
  const room = rooms.data.find((r) => r.code === code);
  if (!room) return <NotFoundMessage>{t("room.notFound")}</NotFoundMessage>;

  const counts = countStates(room.devices);
  const incidents = alerts.data?.incidents.filter((n) => n.roomId === room.id) ?? [];
  return (
    <>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-2xl font-semibold">
          <bdi>{room.name}</bdi>
        </h1>
        {user.role === "admin" && (
          <div className="flex flex-wrap gap-2">
            <Link to="/salles/$code/reglages" params={{ code }} className={secondaryLink}>
              {t("settings.open")}
            </Link>
            <Link to="/salles/$code/etiquettes" params={{ code }} className={secondaryLink}>
              {t("qr.open")}
            </Link>
            <Link to="/salles/$code/modifier" params={{ code }} className={secondaryLink}>
              {t("room.edit")}
            </Link>
          </div>
        )}
      </div>
      {incidents.length > 0 && (
        <ul className={`mt-6 ${listClass}`}>
          {incidents.map((n) => (
            <IncidentItem key={n.id} incident={n} />
          ))}
        </ul>
      )}
      {room.devices.length === 0 ? (
        <div className="mt-6 rounded-lg border border-dashed border-control px-6 py-16 text-center">
          <h2 className="text-lg font-medium">{t("room.empty.title")}</h2>
          <p className="mt-1 text-muted">{t("room.empty.text", { code: room.code })}</p>
        </div>
      ) : (
        <>
          <div className="my-6 flex flex-wrap justify-between gap-3">
            <div role="group" aria-label={t("room.filter")} className="flex flex-wrap gap-2">
              <button
                type="button"
                className={chip}
                aria-pressed={only === null}
                onClick={() => setOnly(null)}
              >
                {t("room.all")} {room.devices.length}
              </button>
              {states
                .filter((state) => counts[state] > 0 || only === state)
                .map((state) => (
                  <button
                    key={state}
                    type="button"
                    className={chip}
                    aria-pressed={only === state}
                    onClick={() => setOnly(only === state ? null : state)}
                  >
                    <StateIcon state={state} />
                    {t(`state.${state}`)} {counts[state]}
                  </button>
                ))}
            </div>
            <div role="group" aria-label={t("room.view")} className="flex gap-2">
              {(["plan", "list"] as const).map((v) => (
                <button
                  key={v}
                  type="button"
                  className={chip}
                  aria-pressed={view === v}
                  onClick={() => setView(v)}
                >
                  {t(`room.${v}`)}
                </button>
              ))}
            </div>
          </div>
          {view === "plan" ? (
            <Plan room={room} only={only} />
          ) : (
            <List devices={room.devices.filter((d) => only === null || d.state === only)} />
          )}
        </>
      )}
    </>
  );
}
