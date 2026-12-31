import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { Button, inputClass, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";
import { useUser } from "../auth/session";
import { roomsQuery } from "../rooms/queries";
import { openTicketsQuery } from "./queries";
import { TicketList } from "./TicketList";

interface Filter {
  room: string;
  mine: boolean;
}

function OpenTickets({ filter }: { filter: Filter }) {
  const { t } = useI18n();
  const user = useUser();
  const tickets = useQuery(openTicketsQuery);
  if (tickets.isPending) return <Loading />;
  if (!tickets.data)
    return <LoadError error={tickets.error} retry={() => void tickets.refetch()} />;
  const list = tickets.data.filter(
    (x) => (!filter.room || x.roomId === filter.room) && (!filter.mine || x.assigneeId === user.id),
  );
  if (list.length === 0)
    return (
      <p className="py-16 text-center text-muted">
        {t(tickets.data.length === 0 ? "tickets.none" : "tickets.noMatch")}
      </p>
    );
  return <TicketList tickets={list} />;
}

function ClosedTickets({ filter }: { filter: Filter }) {
  const { t } = useI18n();
  const tickets = useInfiniteQuery({
    queryKey: ["tickets", "closed", filter],
    initialPageParam: "",
    queryFn: ({ pageParam }) =>
      unwrap(
        api.GET("/tickets", {
          params: {
            query: {
              status: "closed",
              mine: filter.mine,
              ...(filter.room ? { room: filter.room } : {}),
              ...(pageParam ? { cursor: pageParam } : {}),
            },
          },
        }),
      ),
    getNextPageParam: (page) => page.nextCursor,
  });
  if (tickets.isPending) return <Loading />;
  if (!tickets.data)
    return <LoadError error={tickets.error} retry={() => void tickets.refetch()} />;
  const list = tickets.data.pages.flatMap((p) => p.items);
  if (list.length === 0)
    return (
      <p className="py-16 text-center text-muted">
        {t(filter.room || filter.mine ? "tickets.noMatch" : "tickets.noneClosed")}
      </p>
    );
  return (
    <>
      <TicketList tickets={list} />
      {tickets.hasNextPage && (
        <Button
          variant="secondary"
          className="mt-4"
          disabled={tickets.isFetchingNextPage}
          onClick={() => void tickets.fetchNextPage()}
        >
          {t("app.more")}
        </Button>
      )}
    </>
  );
}

const chip =
  "min-h-10 rounded-md border border-control px-3 text-sm font-medium aria-pressed:border-accent aria-pressed:bg-accent-soft";

export function TicketsPage() {
  const { t } = useI18n();
  const user = useUser();
  const rooms = useQuery(roomsQuery);
  const [view, setView] = useState<"open" | "closed">("open");
  const [filter, setFilter] = useState<Filter>({ room: "", mine: false });
  return (
    <>
      <h1 className="text-2xl font-semibold">{t("tickets.title")}</h1>
      <div className="my-6 flex flex-wrap items-center gap-2">
        <div role="group" aria-label={t("room.view")} className="me-4 flex gap-2">
          {(["open", "closed"] as const).map((v) => (
            <button
              key={v}
              type="button"
              className={chip}
              aria-pressed={view === v}
              onClick={() => setView(v)}
            >
              {t(`tickets.${v}`)}
            </button>
          ))}
        </div>
        {user.role !== "direction" && (
          <button
            type="button"
            className={chip}
            aria-pressed={filter.mine}
            onClick={() => setFilter({ ...filter, mine: !filter.mine })}
          >
            {t("tickets.mine")}
          </button>
        )}
        <select
          aria-label={t("tickets.room")}
          value={filter.room}
          onChange={(event) => setFilter({ ...filter, room: event.target.value })}
          className={`${inputClass} w-auto! max-w-full`}
        >
          <option value="">{t("tickets.allRooms")}</option>
          {rooms.data?.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </select>
      </div>
      {view === "open" ? <OpenTickets filter={filter} /> : <ClosedTickets filter={filter} />}
    </>
  );
}
