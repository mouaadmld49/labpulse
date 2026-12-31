import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link } from "@tanstack/react-router";
import { useState } from "react";
import { Modal } from "../../components/Modal";
import { Button, ErrorMessage, Field, inputClass, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type Exam, type ExamCheck, type Room } from "../../lib/api";
import { useFormat } from "../../lib/format";
import { useUser } from "../auth/session";
import { roomsQuery } from "../rooms/queries";
import { StateIcon } from "../rooms/state";

export function ExamsPage() {
  const { t } = useI18n();
  const user = useUser();
  const rooms = useQuery(roomsQuery);
  const [roomId, setRoomId] = useState("");
  const [planning, setPlanning] = useState(false);
  if (rooms.isPending) return <Loading />;
  if (!rooms.data) return <LoadError error={rooms.error} retry={() => void rooms.refetch()} />;
  const mayPlan = user.role === "admin" || user.role === "manager";
  const room = rooms.data.find((r) => r.id === roomId);
  return (
    <div className="space-y-8">
      <div>
        <h1 className="text-2xl font-semibold">{t("exams.title")}</h1>
        <p className="mt-1 max-w-prose text-muted">{t("exams.intro")}</p>
      </div>
      <section className="rounded-lg border border-line bg-surface p-5">
        <h2 className="text-lg font-semibold">{t("exams.check")}</h2>
        <div className="mt-3 max-w-sm">
          <Field label={t("tickets.room")}>
            {(ids) => (
              <select
                {...ids}
                value={roomId}
                onChange={(event) => setRoomId(event.target.value)}
                className={inputClass}
              >
                <option value="">–</option>
                {rooms.data.map((r) => (
                  <option key={r.id} value={r.id}>
                    {r.name}
                  </option>
                ))}
              </select>
            )}
          </Field>
        </div>
        {room && <RoomCheck key={room.id} room={room} />}
      </section>
      <section>
        <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
          <h2 className="text-lg font-semibold">{t("exams.planned")}</h2>
          {mayPlan && rooms.data.length > 0 && (
            <Button variant="secondary" onClick={() => setPlanning(true)}>
              {t("exams.plan")}
            </Button>
          )}
        </div>
        <PlannedExams rooms={rooms.data} mayPlan={mayPlan} onCheck={setRoomId} />
      </section>
      {planning && <PlanDialog rooms={rooms.data} onClose={() => setPlanning(false)} />}
    </div>
  );
}

function RoomCheck({ room }: { room: Room }) {
  const { t } = useI18n();
  const f = useFormat();
  const user = useUser();
  const client = useQueryClient();
  const path = { params: { path: { id: room.id } } };
  const checks = useQuery({
    queryKey: ["exams", "checks", room.id],
    queryFn: async () => (await unwrap(api.GET("/rooms/{id}/exam-checks", path))).items,
  });
  const run = useMutation({
    mutationFn: () => unwrap(api.POST("/rooms/{id}/exam-checks", path)),
    onSuccess: () => client.invalidateQueries({ queryKey: ["exams"] }),
  });
  if (checks.isPending) return <Loading />;
  if (!checks.data) return <LoadError error={checks.error} retry={() => void checks.refetch()} />;
  if (room.devices.length === 0) return <p className="mt-6 text-muted">{t("exams.noDevices")}</p>;
  const [latest, ...older] = checks.data;
  return (
    <div className="mt-5 space-y-5">
      {user.role !== "direction" && (
        <Button disabled={run.isPending} onClick={() => run.mutate()}>
          {t(latest ? "exams.again" : "exams.run")}
        </Button>
      )}
      {run.isError && <ErrorMessage error={run.error} />}
      {!latest && <p className="text-muted">{t("exams.notChecked")}</p>}
      {latest && <Result check={latest} />}
      {older.length > 0 && (
        <details>
          <summary className="cursor-pointer font-medium text-accent">
            {t("exams.previous")}
          </summary>
          <ul className="mt-2 space-y-1">
            {older.map((c) => (
              <li key={c.id}>
                {f.dateTime(c.at)} ·{" "}
                {t("exams.result", { ready: String(c.ready), total: String(c.total) })}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
}

function Result({ check }: { check: ExamCheck }) {
  const { t } = useI18n();
  const f = useFormat();
  const toFix = check.devices.filter((d) => d.problems.length > 0);
  const ready = check.devices.filter((d) => d.problems.length === 0);
  return (
    <div className="space-y-5">
      <div role="status">
        <p className="text-4xl font-semibold">
          {t("exams.result", { ready: String(check.ready), total: String(check.total) })}
        </p>
        <p className="mt-1 text-muted">
          {t("exams.checkedAt", { time: f.dateTime(check.at), name: check.by })}
        </p>
        {toFix.length === 0 && (
          <p className="mt-3 flex items-center gap-2 text-lg font-medium text-online">
            <StateIcon state="online" className="size-6" />
            {t("exams.allReady")}
          </p>
        )}
      </div>
      {toFix.length > 0 && (
        <div>
          <h3 className="mb-2 font-semibold">{t("exams.toFix")}</h3>
          <ul className="divide-y divide-line rounded-md border border-line">
            {toFix.map((d) => (
              <li key={d.id} className="flex flex-wrap items-center gap-x-6 gap-y-1 px-4 py-3">
                <Link
                  to="/postes/$id"
                  params={{ id: d.id }}
                  className="min-w-28 font-semibold text-accent underline"
                >
                  <bdi>{d.label}</bdi>
                </Link>
                <span>{d.problems.map((p) => t(`problem.${p}`)).join(" · ")}</span>
              </li>
            ))}
          </ul>
        </div>
      )}
      {ready.length > 0 && toFix.length > 0 && (
        <div>
          <h3 className="mb-2 font-semibold">{t("exams.readyList")}</h3>
          <ul className="flex flex-wrap gap-x-4 gap-y-1 text-muted">
            {ready.map((d) => (
              <li key={d.id}>
                <bdi>{d.label}</bdi>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

function PlannedExams({
  rooms,
  mayPlan,
  onCheck,
}: {
  rooms: Room[];
  mayPlan: boolean;
  onCheck: (roomId: string) => void;
}) {
  const { t } = useI18n();
  const f = useFormat();
  const client = useQueryClient();
  const exams = useQuery({
    queryKey: ["exams", "planned"],
    queryFn: async () => (await unwrap(api.GET("/exams"))).items,
  });
  const cancel = useMutation({
    mutationFn: (id: string) => unwrap(api.DELETE("/exams/{id}", { params: { path: { id } } })),
    onSuccess: () =>
      Promise.all(["exams", "tickets"].map((k) => client.invalidateQueries({ queryKey: [k] }))),
  });
  if (exams.isPending) return <Loading />;
  if (!exams.data) return <LoadError error={exams.error} retry={() => void exams.refetch()} />;
  if (exams.data.length === 0)
    return (
      <p className="rounded-lg border border-dashed border-control px-6 py-10 text-center text-muted">
        {t("exams.none")}
      </p>
    );
  const status = (e: Exam) =>
    e.check
      ? t("exams.lastCheck", {
          ready: String(e.check.ready),
          total: String(e.check.total),
          time: f.dateTime(e.check.at),
        })
      : t("exams.notChecked");
  return (
    <>
      {cancel.isError && <ErrorMessage error={cancel.error} />}
      <ul className="divide-y divide-line rounded-lg border border-line bg-surface">
        {exams.data.map((e) => (
          <li key={e.id} className="flex flex-wrap items-center justify-between gap-3 p-4">
            <div className="space-y-1">
              <p className="font-semibold">
                <bdi>{e.name}</bdi> · <bdi>{rooms.find((r) => r.id === e.roomId)?.name}</bdi>
                {e.near && (
                  <span className="ms-3 rounded border border-alert bg-alert px-2 py-0.5 text-sm text-on-alert">
                    {t("exams.near")}
                  </span>
                )}
              </p>
              <p className="text-muted">
                {t("alerts.period", { start: f.dateTime(e.startsAt), end: f.dateTime(e.endsAt) })}
              </p>
              <p className="text-sm">{status(e)}</p>
            </div>
            <div className="flex flex-wrap gap-2">
              <Button
                variant="secondary"
                onClick={() => {
                  onCheck(e.roomId);
                  window.scrollTo({ top: 0 });
                }}
              >
                {t("exams.openCheck")}
              </Button>
              {mayPlan && (
                <Button
                  variant="quiet"
                  aria-label={t("exams.cancelNamed", { name: e.name })}
                  disabled={cancel.isPending}
                  onClick={() => cancel.mutate(e.id)}
                >
                  {t("exams.cancel")}
                </Button>
              )}
            </div>
          </li>
        ))}
      </ul>
    </>
  );
}

function PlanDialog({ rooms, onClose }: { rooms: Room[]; onClose: () => void }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const plan = useMutation({
    mutationFn: (form: FormData) => {
      // The browser gives local times, without a zone.
      const instant = (name: string) => new Date(String(form.get(name))).toISOString();
      return unwrap(
        api.POST("/exams", {
          body: {
            roomId: String(form.get("room")),
            name: String(form.get("name")),
            startsAt: instant("start"),
            endsAt: instant("end"),
          },
        }),
      );
    },
    onSuccess: async () => {
      await Promise.all(
        ["exams", "tickets"].map((k) => client.invalidateQueries({ queryKey: [k] })),
      );
      onClose();
    },
  });
  return (
    <Modal title={t("exams.plan")} onClose={onClose}>
      <form
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          plan.mutate(new FormData(event.currentTarget));
        }}
      >
        <Field label={t("exams.name")}>
          {(ids) => (
            <input
              {...ids}
              name="name"
              dir="auto"
              required
              maxLength={100}
              className={inputClass}
            />
          )}
        </Field>
        <Field label={t("tickets.room")}>
          {(ids) => (
            <select {...ids} name="room" className={inputClass}>
              {rooms.map((r) => (
                <option key={r.id} value={r.id}>
                  {r.name}
                </option>
              ))}
            </select>
          )}
        </Field>
        {(["start", "end"] as const).map((name) => (
          <Field
            key={name}
            label={t(`exams.${name}`)}
            {...(name === "end" ? { hint: t("exams.planHint") } : {})}
          >
            {(ids) => (
              <input {...ids} name={name} type="datetime-local" required className={inputClass} />
            )}
          </Field>
        ))}
        {plan.isError && <ErrorMessage error={plan.error} />}
        <div className="flex justify-end gap-3">
          <Button variant="secondary" onClick={onClose}>
            {t("app.cancel")}
          </Button>
          <Button type="submit" disabled={plan.isPending}>
            {t("app.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
