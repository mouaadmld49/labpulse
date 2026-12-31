import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useRef, useState, type ReactNode } from "react";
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
import { useI18n, type MessageKey } from "../../i18n";
import { api, ApiError, unwrap, type AlertRule, type TicketDetail } from "../../lib/api";
import { useFormat } from "../../lib/format";
import { useUser } from "../auth/session";
import { roomsQuery } from "../rooms/queries";
import { peopleQuery } from "./queries";
import { PriorityBadge, priorityKey, statusKey } from "./TicketList";

export function TicketPage({ id }: { id: string }) {
  const { t } = useI18n();
  const ticket = useQuery({
    queryKey: ["tickets", "one", id],
    queryFn: () => unwrap(api.GET("/tickets/{id}", { params: { path: { id } } })),
  });
  if (ticket.isPending) return <Loading />;
  if (ticket.error instanceof ApiError && ticket.error.code === "not_found")
    return <NotFoundMessage>{t("ticket.notFound")}</NotFoundMessage>;
  if (!ticket.data) return <LoadError error={ticket.error} retry={() => void ticket.refetch()} />;
  return <TicketView ticket={ticket.data} />;
}

function Card({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="rounded-lg border border-line bg-surface p-5">
      <h2 className="mb-4 text-lg font-semibold">{title}</h2>
      {children}
    </section>
  );
}

function TicketView({ ticket }: { ticket: TicketDetail }) {
  const { t } = useI18n();
  const f = useFormat();
  const user = useUser();
  const client = useQueryClient();
  const rooms = useQuery(roomsQuery);
  const people = useQuery(peopleQuery);
  const [dialog, setDialog] = useState<"close" | "priority" | null>(null);
  const file = useRef<HTMLInputElement>(null);
  const comment = useRef<HTMLTextAreaElement>(null);

  const path = { params: { path: { id: ticket.id } } };
  // Every action does the same thing afterwards: read the ticket again.
  const act = useMutation({
    mutationFn: (action: () => Promise<unknown>) => action(),
    onSuccess: () => setDialog(null),
    onSettled: () => client.invalidateQueries({ queryKey: ["tickets"] }),
  });
  const run = (action: () => Promise<unknown>) => act.mutate(action);

  const closed = ticket.status === "closed";
  const works = user.role !== "direction";
  const manages = user.role === "admin" || user.role === "manager";
  const room = rooms.data?.find((r) => r.id === ticket.roomId);
  const assignee = people.data?.find((p) => p.id === ticket.assigneeId);
  const assign = (userId: string | null) =>
    run(() => unwrap(api.PUT("/tickets/{id}/assignee", { ...path, body: { userId } })));

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div className="space-y-2">
          <p className="text-muted">{t("ticket.number", { number: String(ticket.number) })}</p>
          <h1 className="text-2xl font-semibold">
            <Link
              to="/postes/$id"
              params={{ id: ticket.deviceId }}
              className="text-accent underline"
            >
              <bdi>{ticket.label}</bdi>
            </Link>{" "}
            · {t(`kind.${ticket.kind}`)}
          </h1>
          <p className="flex flex-wrap items-center gap-3">
            <PriorityBadge priority={ticket.priority} />
            {ticket.examSoon && <span className="font-medium">{t("ticket.examSoon")}</span>}
            <span className="font-medium">{t(statusKey[ticket.status])}</span>
            {room && (
              <Link
                to="/salles/$code"
                params={{ code: room.code }}
                className="text-accent underline"
              >
                <bdi>{room.name}</bdi>
              </Link>
            )}
          </p>
        </div>
        {works && (
          <div className="flex flex-wrap gap-2">
            {ticket.status === "open" && (
              <Button
                disabled={act.isPending}
                onClick={() => run(() => unwrap(api.POST("/tickets/{id}/start", path)))}
              >
                {t("ticket.start")}
              </Button>
            )}
            {!closed && (
              <Button
                variant={ticket.status === "open" ? "secondary" : "primary"}
                onClick={() => setDialog("close")}
              >
                {t("ticket.close")}
              </Button>
            )}
            {closed && (
              <Button
                variant="secondary"
                disabled={act.isPending}
                onClick={() => run(() => unwrap(api.POST("/tickets/{id}/reopen", path)))}
              >
                {t("ticket.reopen")}
              </Button>
            )}
            {!closed && manages && (
              <Button variant="quiet" onClick={() => setDialog("priority")}>
                {t("ticket.changePriority")}
              </Button>
            )}
          </div>
        )}
      </header>
      {act.isError && !dialog && <ErrorMessage error={act.error} />}

      <div className="grid items-start gap-6 lg:grid-cols-[2fr_1fr]">
        <Card title={t("ticket.timeline")}>
          <ol className="space-y-4 border-s-2 border-line ps-5">
            {ticket.events.map((e, i) => (
              <li key={i}>
                <p className="font-medium">
                  {t(`event.${e.kind}`, {
                    person: e.details.person ?? "",
                    level: e.details.priority ? t(priorityKey(e.details.priority)) : "",
                    outcome: t(e.details.outcome === "fixed" ? "ticket.fixed" : "ticket.noFault"),
                  })}
                </p>
                {e.details.rule && (
                  <p>
                    {t("event.rule", {
                      rule: t(`rule.${e.details.rule as AlertRule}`).replace(/ \([^)]*\)$/, ""),
                    })}
                  </p>
                )}
                {e.details.text && (
                  <p dir="auto" className="whitespace-pre-line">
                    {e.details.text}
                  </p>
                )}
                <p className="text-sm text-muted">
                  <bdi>{e.actor || t("event.visitor")}</bdi> · {f.dateTime(e.at)}
                </p>
              </li>
            ))}
          </ol>
          {works && (
            <form
              className="mt-6 space-y-3 border-t border-line pt-5"
              onSubmit={(event) => {
                event.preventDefault();
                const box = comment.current;
                if (!box) return;
                run(async () => {
                  await unwrap(
                    api.POST("/tickets/{id}/comments", { ...path, body: { text: box.value } }),
                  );
                  box.value = "";
                });
              }}
            >
              <Field label={t("ticket.addComment")}>
                {(ids) => (
                  <textarea
                    {...ids}
                    ref={comment}
                    rows={2}
                    required
                    maxLength={2000}
                    dir="auto"
                    className={`${inputClass} py-2`}
                  />
                )}
              </Field>
              <div className="flex flex-wrap gap-2">
                <Button type="submit" variant="secondary" disabled={act.isPending}>
                  {t("ticket.send")}
                </Button>
                {!closed && (
                  <>
                    <input
                      ref={file}
                      type="file"
                      accept="image/jpeg,image/png"
                      className="hidden"
                      aria-label={t("ticket.addPhoto")}
                      onChange={(event) => {
                        const photo = event.target.files?.[0];
                        event.target.value = "";
                        if (photo)
                          run(() =>
                            unwrap(
                              api.POST("/tickets/{id}/photos", {
                                ...path,
                                body: photo as unknown as string,
                                bodySerializer: () => photo,
                                headers: { "Content-Type": photo.type },
                              }),
                            ),
                          );
                      }}
                    />
                    <Button
                      variant="quiet"
                      disabled={act.isPending}
                      onClick={() => file.current?.click()}
                    >
                      {t("ticket.addPhoto")}
                    </Button>
                  </>
                )}
              </div>
            </form>
          )}
        </Card>

        <div className="space-y-6">
          <Card title={t("ticket.assignee")}>
            {manages && !closed ? (
              <select
                aria-label={t("ticket.assignee")}
                value={ticket.assigneeId ?? ""}
                disabled={act.isPending || !people.data}
                onChange={(event) => assign(event.target.value || null)}
                className={inputClass}
              >
                <option value="">{t("ticket.nobody")}</option>
                {people.data?.map((p) => (
                  <option key={p.id} value={p.id}>
                    {p.name}
                  </option>
                ))}
              </select>
            ) : (
              <p>
                <bdi>{assignee?.name ?? t("ticket.nobody")}</bdi>
              </p>
            )}
            {works && !closed && !ticket.assigneeId && (
              <Button
                variant="secondary"
                className="mt-3"
                disabled={act.isPending}
                onClick={() => assign(user.id)}
              >
                {t("ticket.take")}
              </Button>
            )}
            {!manages && !closed && ticket.assigneeId === user.id && (
              <Button
                variant="quiet"
                className="mt-3"
                disabled={act.isPending}
                onClick={() => assign(null)}
              >
                {t("ticket.leave")}
              </Button>
            )}
          </Card>
          {ticket.reports.length > 0 && (
            <Card title={t("ticket.reports")}>
              <ul className="space-y-4">
                {ticket.reports.map((r, i) => (
                  <li key={i}>
                    {r.comment && (
                      <p dir="auto" className="break-words whitespace-pre-line">
                        {r.comment}
                      </p>
                    )}
                    <p className="text-sm text-muted">
                      <bdi>{r.name || t("ticket.anonymous")}</bdi> · {f.dateTime(r.at)}
                    </p>
                  </li>
                ))}
              </ul>
            </Card>
          )}
          {ticket.photos.length > 0 && (
            <Card title={t("ticket.photos")}>
              <ul className="grid grid-cols-2 gap-3">
                {ticket.photos.map((photo, i) => {
                  const url = `/api/v1/tickets/${ticket.id}/photos/${photo}`;
                  return (
                    <li key={photo}>
                      <a href={url} target="_blank" rel="noreferrer">
                        <img
                          src={url}
                          loading="lazy"
                          alt={t("ticket.photoAlt", { n: String(i + 1) })}
                          className="aspect-square w-full rounded-md border border-line object-cover"
                        />
                      </a>
                    </li>
                  );
                })}
              </ul>
            </Card>
          )}
        </div>
      </div>

      {dialog === "close" && (
        <Modal title={t("ticket.close")} onClose={() => setDialog(null)}>
          <form
            className="space-y-5"
            onSubmit={(event) => {
              event.preventDefault();
              const form = new FormData(event.currentTarget);
              run(() =>
                unwrap(
                  api.POST("/tickets/{id}/close", {
                    ...path,
                    body: {
                      outcome: form.get("outcome") === "fixed" ? "fixed" : "no_fault",
                      text: String(form.get("text")),
                    },
                  }),
                ),
              );
            }}
          >
            <fieldset className="space-y-2">
              <legend className="font-medium">{t("ticket.outcome")}</legend>
              {(
                [
                  ["fixed", "ticket.fixed"],
                  ["no_fault", "ticket.noFault"],
                ] as const
              ).map(([value, key]) => (
                <label key={value} className="flex min-h-11 items-center gap-3">
                  <input
                    type="radio"
                    name="outcome"
                    value={value}
                    required
                    className="size-5 accent-accent"
                  />
                  {t(key)}
                </label>
              ))}
              <p className="text-sm text-muted">{t("ticket.closeHint")}</p>
            </fieldset>
            <Field label={t("ticket.closeText")}>
              {(ids) => (
                <textarea
                  {...ids}
                  name="text"
                  rows={3}
                  maxLength={2000}
                  dir="auto"
                  className={`${inputClass} py-2`}
                />
              )}
            </Field>
            {act.isError && <ErrorMessage error={act.error} />}
            <div className="flex justify-end gap-3">
              <Button variant="secondary" onClick={() => setDialog(null)}>
                {t("app.cancel")}
              </Button>
              <Button type="submit" disabled={act.isPending}>
                {t("ticket.close")}
              </Button>
            </div>
          </form>
        </Modal>
      )}
      {dialog === "priority" && (
        <Modal title={t("ticket.changePriority")} onClose={() => setDialog(null)}>
          <form
            className="space-y-5"
            onSubmit={(event) => {
              event.preventDefault();
              const form = new FormData(event.currentTarget);
              run(() =>
                unwrap(
                  api.PUT("/tickets/{id}/priority", {
                    ...path,
                    body: {
                      impact: Number(form.get("impact")),
                      urgency: Number(form.get("urgency")),
                    },
                  }),
                ),
              );
            }}
          >
            {(["impact", "urgency"] as const).map((name) => (
              <Field key={name} label={t(`ticket.${name}`)}>
                {(ids) => (
                  <select {...ids} name={name} defaultValue={ticket[name]} className={inputClass}>
                    {[1, 2, 3].map((n) => (
                      <option key={n} value={n}>
                        {t(`ticket.level${n}` as MessageKey)}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
            ))}
            {act.isError && <ErrorMessage error={act.error} />}
            <div className="flex justify-end gap-3">
              <Button variant="secondary" onClick={() => setDialog(null)}>
                {t("app.cancel")}
              </Button>
              <Button type="submit" disabled={act.isPending}>
                {t("app.save")}
              </Button>
            </div>
          </form>
        </Modal>
      )}
    </div>
  );
}
