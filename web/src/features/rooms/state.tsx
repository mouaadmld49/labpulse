import type { ReactNode } from "react";
import { useI18n } from "../../i18n";
import type { Device, DeviceState, Room } from "../../lib/api";

/** From the most to the least urgent. */
export const states: readonly DeviceState[] = [
  "unreachable",
  "alert",
  "maintenance",
  "off",
  "online",
];

export const isProblem = (state: DeviceState) => state === "unreachable" || state === "alert";

/** Fill of a seat or badge. Solid is kept for problems. */
export const fills: Record<DeviceState, string> = {
  unreachable: "bg-unreachable text-on-unreachable border-unreachable",
  alert: "bg-alert text-on-alert border-alert",
  maintenance: "bg-repair-soft text-repair border-repair",
  off: "bg-surface text-off border-control border-dashed",
  online: "bg-online-soft text-online border-transparent",
};

const shapes: Record<DeviceState, ReactNode> = {
  // a cross, a warning sign, a wrench, a power sign, a tick: different outlines
  unreachable: <path d="M5 5l10 10M15 5L5 15" />,
  alert: <path d="M10 3L18 17H2zM10 8.5v4M10 14.8v.2" />,
  maintenance: (
    <path d="M12.5 3.5a4 4 0 0 0-3.4 5.9L3.5 15a1.4 1.4 0 0 0 2 2l5.6-5.6a4 4 0 0 0 5.2-5.1L14 8.6 11.4 6z" />
  ),
  off: <path d="M10 3v7M6.3 5.8a6 6 0 1 0 7.4 0" />,
  online: <path d="M4 10.5l4 4 8-9" />,
};

export function StateIcon({
  state,
  className = "size-4",
}: {
  state: DeviceState;
  className?: string;
}) {
  return (
    <svg
      viewBox="0 0 20 20"
      aria-hidden="true"
      className={`shrink-0 fill-none stroke-current stroke-2 ${className}`}
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      {shapes[state]}
    </svg>
  );
}

export function StateBadge({ state }: { state: DeviceState }) {
  const { t } = useI18n();
  return (
    <span
      className={`inline-flex items-center gap-1.5 rounded border px-2 py-0.5 text-sm font-medium ${fills[state]}`}
    >
      <StateIcon state={state} />
      {t(`state.${state}`)}
    </span>
  );
}

export function countStates(devices: Device[]): Record<DeviceState, number> {
  const counts = { unreachable: 0, alert: 0, maintenance: 0, off: 0, online: 0 };
  for (const device of devices) counts[device.state]++;
  return counts;
}

/** Rooms with the most problems first, then in the order of the server. */
export function bySeverity(rooms: Room[]): Room[] {
  const weight = ({ devices }: Room) => {
    const counts = countStates(devices);
    return counts.unreachable * 100 + counts.alert * 10 + counts.maintenance;
  };
  return rooms.toSorted((a, b) => weight(b) - weight(a));
}
