import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { useState, type DragEvent, type KeyboardEvent } from "react";
import {
  Button,
  ErrorMessage,
  Field,
  inputClass,
  LoadError,
  Loading,
  NotFoundMessage,
} from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type Device, type Room } from "../../lib/api";
import { arrange, crop, move, step, type Layout, type Seat } from "./layout";
import { roomsQuery } from "./queries";

export function PlanEditorPage({ code }: { code: string }) {
  const { t } = useI18n();
  const rooms = useQuery(roomsQuery);
  if (rooms.isPending) return <Loading />;
  if (!rooms.data) return <LoadError error={rooms.error} retry={() => void rooms.refetch()} />;
  const room = rooms.data.find((r) => r.code === code);
  if (!room) return <NotFoundMessage>{t("room.notFound")}</NotFoundMessage>;
  // The key keeps the changes in progress when live states arrive.
  return <PlanEditor key={room.id} room={room} />;
}

const arrows: Record<string, [number, number]> = {
  ArrowLeft: [-1, 0],
  ArrowRight: [1, 0],
  ArrowUp: [0, -1],
  ArrowDown: [0, 1],
};

function PlanEditor({ room }: { room: Room }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const navigate = useNavigate();
  const [name, setName] = useState(room.name);
  const [size, setSize] = useState({ columns: room.columns, rows: room.rows });
  const [stored, setLayout] = useState<Layout>(
    () => new Map(room.devices.map((d) => [d.id, d.seat])),
  );
  const [selected, setSelected] = useState<string | null>(null);
  const [message, setMessage] = useState("");

  // A computer may join or leave the room while the plan is being edited.
  const layout: Layout = new Map(room.devices.map((d) => [d.id, stored.get(d.id) ?? null]));
  const label = (device: Device) => device.code ?? device.shortCode;

  const apply = (id: string, next: Layout) => {
    setLayout(next);
    setSelected(null);
    const device = room.devices.find((d) => d.id === id);
    const seat = next.get(id);
    if (!device) return;
    setMessage(
      seat
        ? t("edit.moved", {
            code: label(device),
            row: String(seat.y + 1),
            seat: String(seat.x + 1),
          })
        : t("edit.besideMoved", { code: label(device) }),
    );
  };
  const resize = (change: Partial<typeof size>) => {
    const next = { ...size, ...change };
    setSize(next);
    setLayout(crop(layout, next.columns, next.rows));
  };
  const dropOn = (seat: Seat | null) => ({
    onDragOver: (event: DragEvent) => event.preventDefault(),
    onDrop: (event: DragEvent) => {
      event.preventDefault();
      const id = event.dataTransfer.getData("text/plain");
      if (layout.has(id)) apply(id, move(layout, id, seat));
    },
  });

  const back = () => navigate({ to: "/salles/$code", params: { code: room.code } });
  const save = useMutation({
    mutationFn: () =>
      unwrap(
        api.PUT("/rooms/{id}", {
          params: { path: { id: room.id } },
          body: {
            name,
            ...size,
            seats: [...layout].flatMap(([deviceId, seat]) => (seat ? [{ deviceId, ...seat }] : [])),
          },
        }),
      ),
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["rooms"] });
      await back();
    },
  });
  const remove = useMutation({
    mutationFn: () => unwrap(api.DELETE("/rooms/{id}", { params: { path: { id: room.id } } })),
    onSuccess: async () => {
      await navigate({ to: "/" });
      await client.invalidateQueries({ queryKey: ["rooms"] });
    },
  });

  const tile = (device: Device, seat: Seat | null) => (
    <button
      type="button"
      draggable
      aria-pressed={selected === device.id}
      onDragStart={(event) => event.dataTransfer.setData("text/plain", device.id)}
      onClick={() => {
        if (selected && selected !== device.id) apply(selected, move(layout, selected, seat));
        else setSelected(selected ? null : device.id);
      }}
      onKeyDown={(event: KeyboardEvent) => {
        const arrow = arrows[event.key];
        if (arrow) {
          event.preventDefault();
          apply(device.id, step(layout, device.id, ...arrow, size.columns, size.rows));
        } else if (event.key === "Delete") apply(device.id, move(layout, device.id, null));
      }}
      className="size-full min-h-14 cursor-grab rounded-md border-2 border-control bg-surface px-2 font-semibold aria-pressed:border-accent aria-pressed:bg-accent-soft"
    >
      <bdi>{device.code?.split("-")[1] ?? device.shortCode}</bdi>
    </button>
  );
  const at = (x: number, y: number) =>
    room.devices.find((d) => layout.get(d.id)?.x === x && layout.get(d.id)?.y === y);
  const beside = room.devices.filter((d) => !layout.get(d.id));

  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate();
      }}
    >
      <h1 className="text-2xl font-semibold">{t("edit.title", { name: room.name })}</h1>
      <div className="mt-6 grid max-w-2xl gap-4 sm:grid-cols-[2fr_1fr_1fr]">
        <Field label={t("rooms.name")}>
          {(ids) => (
            <input
              {...ids}
              value={name}
              dir="auto"
              required
              maxLength={100}
              onChange={(event) => setName(event.target.value)}
              className={inputClass}
            />
          )}
        </Field>
        {(["columns", "rows"] as const).map((side) => (
          <Field key={side} label={t(`rooms.${side}`)}>
            {(ids) => (
              <input
                {...ids}
                type="number"
                min={1}
                max={20}
                required
                value={size[side]}
                onChange={(event) => {
                  const value = event.target.valueAsNumber;
                  if (value >= 1 && value <= 20) resize({ [side]: Math.floor(value) });
                }}
                className={inputClass}
              />
            )}
          </Field>
        ))}
      </div>
      <p className="mt-6 text-muted">{t("edit.help")}</p>
      <p role="status" className="min-h-6 font-medium">
        {message}
      </p>
      <div dir="ltr" className="overflow-x-auto pb-2">
        <div className="w-fit">
          <p
            dir="auto"
            className="mb-3 rounded bg-line/60 py-1 text-center text-sm font-medium text-muted"
          >
            {t("room.front")}
          </p>
          <div
            className="grid gap-2"
            style={{ gridTemplateColumns: `repeat(${size.columns}, 5.75rem)` }}
          >
            {Array.from({ length: size.columns * size.rows }, (_, i) => {
              const seat = { x: i % size.columns, y: Math.floor(i / size.columns) };
              const device = at(seat.x, seat.y);
              return (
                <div key={device?.id ?? i} className="h-14" {...dropOn(seat)}>
                  {device ? (
                    tile(device, seat)
                  ) : (
                    <button
                      type="button"
                      tabIndex={selected ? 0 : -1}
                      aria-label={t("edit.seat", {
                        row: String(seat.y + 1),
                        seat: String(seat.x + 1),
                      })}
                      onClick={() => selected && apply(selected, move(layout, selected, seat))}
                      className={`size-full rounded-md border border-dashed border-control ${selected ? "hover:bg-accent-soft" : "cursor-default"}`}
                    />
                  )}
                </div>
              );
            })}
          </div>
        </div>
      </div>
      <section className="mt-6" {...dropOn(null)}>
        <h2 className="font-semibold">{t("room.beside")}</h2>
        <div className="mt-2 rounded-lg border border-dashed border-control p-3">
          {beside.length === 0 && <p className="text-sm text-muted">{t("edit.besideHelp")}</p>}
          <ul className="flex flex-wrap gap-2">
            {beside.map((device) => (
              <li key={device.id} className="h-14 w-23">
                {tile(device, null)}
              </li>
            ))}
          </ul>
        </div>
      </section>
      {(save.isError || remove.isError) && (
        <div className="mt-4">
          <ErrorMessage error={save.error ?? remove.error} />
        </div>
      )}
      <div className="mt-6 flex flex-wrap gap-3">
        <Button type="submit" disabled={save.isPending}>
          {t("app.save")}
        </Button>
        {room.devices.length > 1 && (
          // The server lists the computers in the order of their codes.
          <Button
            variant="secondary"
            onClick={() => {
              const ids = room.devices.map((d) => d.id);
              setLayout(arrange(ids, size.columns, size.rows));
              setSelected(null);
            }}
          >
            {t("edit.arrange")}
          </Button>
        )}
        <Button variant="secondary" onClick={() => void back()}>
          {t("app.cancel")}
        </Button>
        {room.devices.length === 0 && (
          <Button
            variant="quiet"
            className="ms-auto text-danger"
            disabled={remove.isPending}
            onClick={() => remove.mutate()}
          >
            {t("edit.delete")}
          </Button>
        )}
      </div>
    </form>
  );
}
