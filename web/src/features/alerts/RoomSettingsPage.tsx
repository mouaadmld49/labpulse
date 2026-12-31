import { useMutation, useQuery } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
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
import { api, unwrap, type Room } from "../../lib/api";
import { roomsQuery } from "../rooms/queries";
import { useState } from "react";

export function RoomSettingsPage({ code }: { code: string }) {
  const { t } = useI18n();
  const rooms = useQuery(roomsQuery);
  if (rooms.isPending) return <Loading />;
  if (!rooms.data) return <LoadError error={rooms.error} retry={() => void rooms.refetch()} />;
  const room = rooms.data.find((r) => r.code === code);
  if (!room) return <NotFoundMessage>{t("room.notFound")}</NotFoundMessage>;
  return (
    <div className="max-w-3xl space-y-8">
      <div>
        <Link to="/salles/$code" params={{ code }} className="text-accent underline">
          <bdi>{room.name}</bdi>
        </Link>
        <h1 className="mt-1 text-2xl font-semibold">{t("settings.title", { name: room.name })}</h1>
      </div>
      <Hours room={room} />
      <Rules room={room} />
    </div>
  );
}

/** Names of the days in the language of the page, from Monday. */
function useDays(): string[] {
  const { locale } = useI18n();
  const monday = Date.UTC(2027, 0, 4);
  return Array.from({ length: 7 }, (_, i) =>
    new Date(monday + i * 86_400_000).toLocaleDateString(locale === "ar" ? "ar-MA" : "fr-MA", {
      weekday: "long",
      timeZone: "UTC",
    }),
  );
}

function Status({
  mutation,
}: {
  mutation: { isError: boolean; isSuccess: boolean; error: unknown };
}) {
  const { t } = useI18n();
  if (mutation.isError) return <ErrorMessage error={mutation.error} />;
  return (
    <p role="status" className="min-h-6 text-muted">
      {mutation.isSuccess && t("settings.saved")}
    </p>
  );
}

function Hours({ room }: { room: Room }) {
  const { t } = useI18n();
  const names = useDays();
  const path = { params: { path: { id: room.id } } };
  const hours = useQuery({
    queryKey: ["hours", room.id],
    queryFn: () => unwrap(api.GET("/rooms/{id}/hours", path)),
    gcTime: 0,
  });
  const [closed, setClosed] = useState<Record<number, boolean>>({});
  const save = useMutation({
    mutationFn: (form: FormData) =>
      unwrap(
        api.PUT("/rooms/{id}/hours", {
          ...path,
          body: {
            days: names.map((_, i) =>
              form.has(`open-${i}`)
                ? { open: String(form.get(`from-${i}`)), close: String(form.get(`to-${i}`)) }
                : null,
            ),
          },
        }),
      ),
  });
  if (hours.isPending) return <Loading />;
  if (!hours.data) return <LoadError error={hours.error} retry={() => void hours.refetch()} />;
  const days = hours.data.days;
  return (
    <form
      className="rounded-lg border border-line bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(new FormData(event.currentTarget));
      }}
    >
      <h2 className="text-lg font-semibold">{t("settings.hours")}</h2>
      <p className="mt-1 text-muted">{t("settings.hoursHint")}</p>
      <ul className="my-4 divide-y divide-line">
        {names.map((name, i) => {
          const isClosed = closed[i] ?? days[i] == null;
          return (
            <li key={name} className="flex min-h-14 flex-wrap items-center gap-x-4 gap-y-2 py-1.5">
              <label className="flex w-36 items-center gap-3 font-medium">
                <input
                  type="checkbox"
                  name={`open-${i}`}
                  checked={!isClosed}
                  onChange={(event) => setClosed({ ...closed, [i]: !event.target.checked })}
                  className="size-5 shrink-0 accent-accent"
                />
                {name}
              </label>
              {isClosed ? (
                <span className="text-muted">{t("settings.closed")}</span>
              ) : (
                <span className="flex items-center gap-2">
                  {t("settings.from")}
                  <input
                    type="time"
                    name={`from-${i}`}
                    required
                    aria-label={t("settings.fromOn", { day: name })}
                    defaultValue={days[i]?.open ?? "08:00"}
                    className={`${inputClass} w-32`}
                  />
                  {t("settings.to")}
                  <input
                    type="time"
                    name={`to-${i}`}
                    required
                    aria-label={t("settings.toOn", { day: name })}
                    defaultValue={days[i]?.close ?? "18:00"}
                    className={`${inputClass} w-32`}
                  />
                </span>
              )}
            </li>
          );
        })}
      </ul>
      <Status mutation={save} />
      <Button type="submit" className="mt-2" disabled={save.isPending}>
        {t("app.save")}
      </Button>
    </form>
  );
}

function Rules({ room }: { room: Room }) {
  const { t } = useI18n();
  const path = { params: { path: { id: room.id } } };
  const rules = useQuery({
    queryKey: ["alert-rules", room.id],
    queryFn: () => unwrap(api.GET("/rooms/{id}/alert-rules", path)),
    gcTime: 0,
  });
  const save = useMutation({
    mutationFn: (form: FormData) => {
      const value = (name: string) => (form.has(name) ? Number(form.get(name)) : null);
      return unwrap(
        api.PUT("/rooms/{id}/alert-rules", {
          ...path,
          body: {
            rules: (rules.data?.rules ?? []).map(({ rule }) => ({
              rule,
              enabled: form.has(`${rule}-enabled`),
              openAt: value(`${rule}-openAt`),
              closeAt: value(`${rule}-closeAt`),
              minutes: value(`${rule}-minutes`),
            })),
          },
        }),
      );
    },
  });
  if (rules.isPending) return <Loading />;
  if (!rules.data) return <LoadError error={rules.error} retry={() => void rules.refetch()} />;
  return (
    <form
      className="rounded-lg border border-line bg-surface p-5"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(new FormData(event.currentTarget));
      }}
    >
      <h2 className="text-lg font-semibold">{t("settings.rules")}</h2>
      <ul className="my-4 divide-y divide-line">
        {rules.data.rules.map((r) => {
          const inDays = r.rule === "disk_forecast";
          const labels = {
            openAt: t(inDays ? "settings.openDays" : "settings.openAt"),
            closeAt: t(inDays ? "settings.closeDays" : "settings.closeAt"),
            minutes: t("settings.minutes"),
          };
          return (
            <li key={r.rule}>
              <fieldset className="py-4">
                <legend className="contents">
                  <label className="flex items-center gap-3 font-medium">
                    <input
                      type="checkbox"
                      name={`${r.rule}-enabled`}
                      defaultChecked={r.enabled}
                      className="size-5 shrink-0 accent-accent"
                    />
                    {t(`rule.${r.rule}`)}
                  </label>
                </legend>
                <div className="grid gap-4 ps-8 sm:grid-cols-3">
                  {(["openAt", "closeAt", "minutes"] as const).map(
                    (key) =>
                      r[key] !== null && (
                        <div key={key} className="mt-3 self-end">
                          <Field label={labels[key]}>
                            {(ids) => (
                              <input
                                {...ids}
                                type="number"
                                name={`${r.rule}-${key}`}
                                min={1}
                                max={110}
                                step="any"
                                required
                                defaultValue={r[key] ?? undefined}
                                className={inputClass}
                              />
                            )}
                          </Field>
                        </div>
                      ),
                  )}
                </div>
              </fieldset>
            </li>
          );
        })}
      </ul>
      <Status mutation={save} />
      <Button type="submit" className="mt-2" disabled={save.isPending}>
        {t("app.save")}
      </Button>
    </form>
  );
}
