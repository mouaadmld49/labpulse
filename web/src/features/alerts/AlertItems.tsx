import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { Button, ErrorMessage } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type Alert, type Incident } from "../../lib/api";
import { useFormat } from "../../lib/format";
import { useUser } from "../auth/session";
import { roomsQuery } from "../rooms/queries";
import { StateIcon } from "../rooms/state";
import { NewTicketDialog } from "../tickets/NewTicketDialog";

/** What happened, in one sentence. */
export function useAlertText() {
  const { t } = useI18n();
  const f = useFormat();
  return ({ rule, details: d }: Alert) =>
    t(`alert.${rule}`, {
      value: d.value === undefined ? "–" : f.number(d.value),
      usual: d.usual === undefined ? "–" : f.number(d.usual),
      volume: d.volume ?? "",
      days: d.days === undefined ? "–" : f.number(d.days),
      disk: d.disk || t("device.unavailable"),
    });
}

function Severity({ critical }: { critical: boolean }) {
  const { t } = useI18n();
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded border px-2 py-0.5 text-sm font-medium ${critical ? "border-unreachable bg-unreachable text-on-unreachable" : "border-alert bg-alert text-on-alert"}`}
    >
      <StateIcon state={critical ? "unreachable" : "alert"} />
      {t(critical ? "alerts.critical" : "alerts.medium")}
    </span>
  );
}

function Item({
  critical,
  title,
  place,
  children,
  item,
  onAcknowledge,
}: {
  critical: boolean;
  title: string;
  place: ReactNode;
  children?: ReactNode;
  item: Alert | Incident;
  onAcknowledge: () => Promise<unknown>;
}) {
  const { t } = useI18n();
  const f = useFormat();
  const user = useUser();
  const client = useQueryClient();
  const acknowledge = useMutation({
    mutationFn: onAcknowledge,
    onSuccess: () =>
      Promise.all(["alerts", "health"].map((k) => client.invalidateQueries({ queryKey: [k] }))),
  });
  const mayAct = user.role === "admin" || user.role === "manager";
  return (
    <li className="flex flex-wrap items-start justify-between gap-4 p-4">
      <div className="min-w-0 space-y-1">
        <div className="flex flex-wrap items-center gap-2">
          <Severity critical={critical} />
          {place}
        </div>
        <p className="text-lg font-medium">{title}</p>
        {children}
        <p className="text-sm text-muted">
          {item.resolvedAt
            ? t("alerts.period", {
                start: f.dateTime(item.openedAt),
                end: f.dateTime(item.resolvedAt),
              })
            : t("alerts.since", { time: f.dateTime(item.openedAt) })}
          {item.acknowledgedAt && ` · ${t("alerts.ackBy", { name: item.acknowledgedBy })}`}
        </p>
        {acknowledge.isError && <ErrorMessage error={acknowledge.error} />}
      </div>
      {!item.resolvedAt && !item.acknowledgedAt && mayAct && (
        <Button
          variant="secondary"
          aria-label={t("alerts.ackNamed", { what: title })}
          disabled={acknowledge.isPending}
          onClick={() => acknowledge.mutate()}
        >
          {t("alerts.ack")}
        </Button>
      )}
    </li>
  );
}

function RoomLink({ id }: { id: string | null }) {
  const { data } = useQuery(roomsQuery);
  const room = data?.find((r) => r.id === id);
  return (
    room && (
      <Link to="/salles/$code" params={{ code: room.code }} className="text-accent underline">
        <bdi>{room.name}</bdi>
      </Link>
    )
  );
}

export function IncidentItem({ incident }: { incident: Incident }) {
  const { t } = useI18n();
  return (
    <Item
      critical
      title={t("alert.incident")}
      place={<RoomLink id={incident.roomId} />}
      item={incident}
      onAcknowledge={() =>
        unwrap(api.POST("/incidents/{id}/acknowledge", { params: { path: { id: incident.id } } }))
      }
    >
      <p>{t("advice.incident", { count: String(incident.devices) })}</p>
    </Item>
  );
}

export function AlertItem({
  alert,
  onDevicePage = false,
}: {
  alert: Alert;
  onDevicePage?: boolean;
}) {
  const { t } = useI18n();
  const user = useUser();
  const client = useQueryClient();
  const text = useAlertText();
  const [creating, setCreating] = useState(false);
  const accept = useMutation({
    mutationFn: () =>
      unwrap(
        api.POST("/devices/{id}/accept-hardware", { params: { path: { id: alert.deviceId } } }),
      ),
    // The alert closes at the next check, in less than a minute.
    onSuccess: () => client.invalidateQueries({ queryKey: ["health"] }),
  });
  const parts = (key: "removed" | "added") => {
    const list = alert.details[key];
    if (!list?.length) return null;
    const names = list.map((p) => [t(`part.${p.kind}`), p.model].filter(Boolean).join(" "));
    return <p>{t(`alert.${key}`, { parts: names.join(", ") })}</p>;
  };
  return (
    <Item
      critical={alert.severity === "critical"}
      title={text(alert)}
      place={
        !onDevicePage && (
          <>
            <Link
              to="/postes/$id"
              params={{ id: alert.deviceId }}
              className="font-semibold text-accent underline"
            >
              <bdi>{alert.label}</bdi>
            </Link>
            <RoomLink id={alert.roomId} />
          </>
        )
      }
      item={alert}
      onAcknowledge={() =>
        unwrap(api.POST("/alerts/{id}/acknowledge", { params: { path: { id: alert.id } } }))
      }
    >
      {parts("removed")}
      {parts("added")}
      {!alert.resolvedAt && <p>{t(`advice.${alert.rule}`)}</p>}
      {!alert.resolvedAt && user.role !== "direction" && (
        <Button variant="quiet" className="-ms-4" onClick={() => setCreating(true)}>
          {t("tickets.create")}
        </Button>
      )}
      {creating && (
        <NewTicketDialog
          deviceId={alert.deviceId}
          name={alert.label}
          rule={alert.rule}
          comment={text(alert)}
          onClose={() => setCreating(false)}
        />
      )}
      {!alert.resolvedAt && alert.rule === "hardware_changed" && user.role === "admin" && (
        <Button
          variant="secondary"
          disabled={accept.isPending || accept.isSuccess}
          onClick={() => accept.mutate()}
        >
          {t("alert.acceptHardware")}
        </Button>
      )}
    </Item>
  );
}

export const listClass = "divide-y divide-line rounded-lg border border-line bg-surface";
