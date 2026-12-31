import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useNavigate } from "@tanstack/react-router";
import { useState, type ReactNode } from "react";
import { Modal } from "../../components/Modal";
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
import { api, ApiError, unwrap, type DeviceDetail } from "../../lib/api";
import { useFormat } from "../../lib/format";
import { HealthCard } from "../alerts/HealthCard";
import { useUser } from "../auth/session";
import { roomsQuery } from "../rooms/queries";
import { DeviceTickets } from "../tickets/DeviceTickets";
import { StateBadge } from "../rooms/state";
import { History } from "./History";
import { PlaceForm } from "./PlaceForm";

export function DevicePage({ id }: { id: string }) {
  const { t } = useI18n();
  const device = useQuery({
    queryKey: ["device", id],
    queryFn: () => unwrap(api.GET("/devices/{id}", { params: { path: { id } } })),
  });
  if (device.isPending) return <Loading />;
  if (device.error instanceof ApiError && device.error.code === "not_found")
    return <NotFoundMessage>{t("device.notFound")}</NotFoundMessage>;
  if (!device.data) return <LoadError error={device.error} retry={() => void device.refetch()} />;
  return <DeviceView device={device.data} />;
}

function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-lg border border-line bg-surface p-5">
      <h2 className="mb-4 text-lg font-semibold">{title}</h2>
      {children}
    </section>
  );
}

function Warning({ children }: { children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border-s-4 border-alert bg-surface p-4">
      {children}
    </div>
  );
}

function DeviceView({ device }: { device: DeviceDetail }) {
  const { t } = useI18n();
  const f = useFormat();
  const user = useUser();
  const client = useQueryClient();
  const navigate = useNavigate();
  const [dialog, setDialog] = useState<"code" | "retire" | "year" | null>(null);
  const rooms = useQuery(roomsQuery);
  const room = rooms.data?.find((r) => r.devices.some((d) => d.id === device.id));
  const path = { params: { path: { id: device.id } } };
  const refresh = () =>
    Promise.all(["device", "rooms"].map((key) => client.invalidateQueries({ queryKey: [key] })));

  const storage = useQuery({
    queryKey: ["device", device.id, "storage"],
    queryFn: () => unwrap(api.GET("/devices/{id}/storage", path)),
    refetchInterval: 60_000,
  });
  const maintenance = useMutation({
    mutationFn: (on: boolean) =>
      unwrap(api.PUT("/devices/{id}/maintenance", { ...path, body: { on } })),
    onSuccess: refresh,
  });
  const forget = useMutation({
    mutationFn: () => unwrap(api.POST("/devices/{id}/forget-duplicate", path)),
    onSuccess: refresh,
  });
  const retire = useMutation({
    mutationFn: () => unwrap(api.POST("/devices/{id}/retire", path)),
    onSuccess: async () => {
      await (room
        ? navigate({ to: "/salles/$code", params: { code: room.code } })
        : navigate({ to: "/" }));
      await client.invalidateQueries({ queryKey: ["rooms"] });
    },
  });

  const name = device.code ?? device.shortCode;
  const isAdmin = user.role === "admin";
  const inMaintenance = device.state === "maintenance";
  const clockMinutes = Math.round(Math.abs(device.clockOffsetSeconds) / 60);
  const reading = (value: number | null, format: (v: number) => string) =>
    value === null ? t("device.unavailable") : format(value);

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          {room && (
            <Link to="/salles/$code" params={{ code: room.code }} className="text-accent underline">
              <bdi>{room.name}</bdi>
            </Link>
          )}
          <h1 className="text-3xl font-semibold">
            <bdi>{name}</bdi>
          </h1>
          <p className="flex flex-wrap items-center gap-3 text-muted">
            <StateBadge state={device.state} />
            {device.lastSeenAt === null
              ? t("device.never")
              : device.state !== "online" &&
                t("device.lastSeen", { time: f.ago(device.lastSeenAt) })}
          </p>
        </div>
        <div className="flex flex-wrap gap-2">
          {user.role !== "direction" && (
            <Button
              variant="secondary"
              disabled={maintenance.isPending}
              onClick={() => maintenance.mutate(!inMaintenance)}
            >
              {t(inMaintenance ? "device.stopMaintenance" : "device.startMaintenance")}
            </Button>
          )}
          {isAdmin && (
            <>
              <Button variant="quiet" onClick={() => setDialog("code")}>
                {t("device.changeCode")}
              </Button>
              <Button variant="quiet" onClick={() => setDialog("retire")}>
                {t("device.retire")}
              </Button>
            </>
          )}
        </div>
      </header>
      {maintenance.isError && <ErrorMessage error={maintenance.error} />}

      {device.duplicate && (
        <Warning>
          <p className="max-w-prose">{t("device.duplicate")}</p>
          {isAdmin && (
            <Button variant="secondary" onClick={() => forget.mutate()}>
              {t("device.duplicateDone")}
            </Button>
          )}
        </Warning>
      )}
      {clockMinutes >= 2 && (
        <Warning>
          <p>{t("device.clock", { minutes: String(clockMinutes) })}</p>
        </Warning>
      )}

      <Card title={t("device.now")}>
        {device.cpu === null && device.ram === null ? (
          <p className="text-muted">{t("device.silent")}</p>
        ) : (
          <dl className="grid gap-4 sm:grid-cols-3">
            {(
              [
                ["cpu", reading(device.cpu, f.percent)],
                ["ram", reading(device.ram, f.percent)],
                ["temperature", reading(device.temperature, f.celsius)],
              ] as const
            ).map(([key, value]) => (
              <div key={key}>
                <dt className="text-muted">{t(`device.${key}`)}</dt>
                <dd className="text-2xl font-semibold">{value}</dd>
              </div>
            ))}
          </dl>
        )}
      </Card>

      <HealthCard id={device.id} />

      <DeviceTickets id={device.id} name={name} />

      <History id={device.id} />

      <div className="grid gap-6 lg:grid-cols-2">
        <Card title={t("device.storage")}>
          {storage.isPending ? (
            <Loading />
          ) : !storage.data ? (
            <LoadError error={storage.error} retry={() => void storage.refetch()} />
          ) : storage.data.volumes.length + storage.data.disks.length === 0 ? (
            <p className="text-muted">{t("device.noStorage")}</p>
          ) : (
            <ul className="space-y-4">
              {storage.data.volumes.map((v) => {
                const used = v.usedBytes / v.totalBytes;
                return (
                  <li key={v.name}>
                    <p className="flex justify-between gap-2">
                      <bdi className="font-medium">{v.name}</bdi>
                      <span className="text-sm text-muted">
                        {t("device.used", {
                          used: f.bytes(v.usedBytes),
                          total: f.bytes(v.totalBytes),
                        })}
                      </span>
                    </p>
                    <div aria-hidden="true" className="mt-1.5 h-2 overflow-hidden rounded bg-line">
                      <div
                        className="h-full rounded bg-accent"
                        style={{ width: `${used * 100}%` }}
                      />
                    </div>
                    <p className="mt-1 text-sm">{f.percent(Math.round(used * 100))}</p>
                  </li>
                );
              })}
              {storage.data.disks.map((d, i) => (
                <li key={i} className="border-t border-line pt-3">
                  <bdi className="block font-medium">{d.model || t("device.unavailable")}</bdi>
                  <span className={d.passed ? "text-sm text-muted" : "font-semibold text-danger"}>
                    {t(d.passed ? "device.diskOk" : "device.diskBad")}
                  </span>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card title={t("device.hardware")}>
          {device.components.length === 0 && (
            <p className="mb-4 text-muted">{t("device.noHardware")}</p>
          )}
          <dl className="space-y-2">
            {device.components.map((c, i) => (
              <div key={i} className="flex justify-between gap-4">
                <dt className="shrink-0 text-muted">{t(`part.${c.kind}`)}</dt>
                <dd className="text-end">
                  <bdi>{c.model || t("device.unavailable")}</bdi>
                  {c.bytes !== null && (
                    <span className="text-muted">
                      {" · "}
                      {c.kind === "memory" ? f.memory(c.bytes) : f.bytes(c.bytes)}
                    </span>
                  )}
                </dd>
              </div>
            ))}
            {(
              [
                [t("device.system"), device.os === "windows" ? "Windows" : "Linux"],
                [t("device.agent"), device.agentVersion ?? t("device.unavailable")],
                [t("device.shortCode"), device.shortCode],
                [t("device.enrolled"), f.date(device.enrolledAt)],
                [t("device.year"), device.purchaseYear?.toString() ?? t("device.unavailable")],
              ] as const
            ).map(([label, value]) => (
              <div key={label} className="flex justify-between gap-4">
                <dt className="text-muted">{label}</dt>
                <dd>
                  <bdi>{value}</bdi>
                </dd>
              </div>
            ))}
          </dl>
          {isAdmin && (
            <Button variant="secondary" className="mt-4" onClick={() => setDialog("year")}>
              {t("device.yearEdit")}
            </Button>
          )}
        </Card>
      </div>
      {dialog === "year" && (
        <YearDialog id={device.id} year={device.purchaseYear} onClose={() => setDialog(null)} />
      )}

      {dialog === "code" && (
        <Modal title={t("device.changeCode")} onClose={() => setDialog(null)}>
          <PlaceForm
            id={device.id}
            shortCode={device.shortCode}
            code={device.code ?? ""}
            onDone={() => setDialog(null)}
          />
        </Modal>
      )}
      {dialog === "retire" && (
        <Modal title={t("device.retireTitle", { code: name })} onClose={() => setDialog(null)}>
          <p>{t("device.retireText")}</p>
          {retire.isError && <ErrorMessage error={retire.error} />}
          <div className="mt-6 flex justify-end gap-3">
            <Button variant="secondary" onClick={() => setDialog(null)}>
              {t("app.cancel")}
            </Button>
            <Button disabled={retire.isPending} onClick={() => retire.mutate()}>
              {t("device.retire")}
            </Button>
          </div>
        </Modal>
      )}
    </div>
  );
}

function YearDialog({
  id,
  year,
  onClose,
}: {
  id: string;
  year: number | null;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const client = useQueryClient();
  const save = useMutation({
    mutationFn: (text: string) =>
      unwrap(
        api.PUT("/devices/{id}/purchase-year", {
          params: { path: { id } },
          body: { year: text === "" ? null : Number(text) },
        }),
      ),
    onSuccess: async () => {
      await Promise.all(
        ["device", "health"].map((key) => client.invalidateQueries({ queryKey: [key, id] })),
      );
      onClose();
    },
  });
  return (
    <Modal title={t("device.year")} onClose={onClose}>
      <form
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          save.mutate(String(new FormData(event.currentTarget).get("year")));
        }}
      >
        <Field label={t("device.year")} hint={t("device.yearHint")}>
          {(ids) => (
            <input
              {...ids}
              name="year"
              type="number"
              min={1990}
              max={2100}
              defaultValue={year ?? ""}
              className={inputClass}
            />
          )}
        </Field>
        {save.isError && <ErrorMessage error={save.error} />}
        <div className="flex justify-end gap-3">
          <Button variant="secondary" onClick={onClose}>
            {t("app.cancel")}
          </Button>
          <Button type="submit" disabled={save.isPending}>
            {t("app.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
