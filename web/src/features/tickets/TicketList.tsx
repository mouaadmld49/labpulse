import { useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useI18n, type MessageKey } from "../../i18n";
import type { Ticket } from "../../lib/api";
import { useFormat } from "../../lib/format";
import { roomsQuery } from "../rooms/queries";
import { peopleQuery } from "./queries";

const priorityStyle: Record<number, string> = {
  1: "border-unreachable bg-unreachable text-on-unreachable",
  2: "border-alert bg-alert text-on-alert",
  3: "border-control bg-surface text-ink",
  4: "border-control border-dashed bg-surface text-muted",
};

export const priorityKey = (priority: number) => `ticket.p${priority}` as MessageKey;

export const statusKey: Record<Ticket["status"], MessageKey> = {
  open: "ticket.openStatus",
  in_progress: "ticket.inProgress",
  closed: "ticket.closedStatus",
};

export function PriorityBadge({ priority }: { priority: number }) {
  const { t } = useI18n();
  return (
    <span
      className={`inline-block shrink-0 rounded border px-2 py-0.5 text-sm font-medium ${priorityStyle[priority] ?? ""}`}
    >
      <bdi>P{priority}</bdi> {t(priorityKey(priority))}
    </span>
  );
}

export function TicketList({ tickets }: { tickets: Ticket[] }) {
  const { t } = useI18n();
  const f = useFormat();
  const rooms = useQuery(roomsQuery);
  const people = useQuery(peopleQuery);
  return (
    <ul className="divide-y divide-line rounded-lg border border-line bg-surface">
      {tickets.map((ticket) => {
        const room = rooms.data?.find((r) => r.id === ticket.roomId);
        const assignee = people.data?.find((p) => p.id === ticket.assigneeId);
        return (
          <li key={ticket.id}>
            <Link
              to="/tickets/$id"
              params={{ id: ticket.id }}
              className="flex flex-wrap items-center gap-x-4 gap-y-1 p-4 hover:bg-accent-soft"
            >
              <PriorityBadge priority={ticket.priority} />
              {ticket.examSoon && (
                <span className="text-sm font-medium">{t("ticket.examSoon")}</span>
              )}
              <span className="min-w-48 flex-1">
                <span className="block font-semibold">
                  <bdi>{ticket.label}</bdi> · {t(`kind.${ticket.kind}`)}
                </span>
                <span className="text-sm text-muted">
                  {t("ticket.number", { number: String(ticket.number) })}
                  {room && (
                    <>
                      {" · "}
                      <bdi>{room.name}</bdi>
                    </>
                  )}
                  {" · "}
                  {ticket.closedAt
                    ? f.dateTime(ticket.closedAt)
                    : t("ticket.since", { time: f.ago(ticket.createdAt) })}
                </span>
              </span>
              <span className="text-sm">
                {ticket.status === "closed"
                  ? t(ticket.outcome === "fixed" ? "ticket.fixed" : "ticket.noFault")
                  : t(statusKey[ticket.status])}
                {assignee && (
                  <>
                    {" · "}
                    <bdi>{assignee.name}</bdi>
                  </>
                )}
              </span>
            </Link>
          </li>
        );
      })}
    </ul>
  );
}
