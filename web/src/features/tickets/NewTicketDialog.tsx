import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Modal } from "../../components/Modal";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap, type AlertRule, type TicketKind } from "../../lib/api";

const kinds: readonly TicketKind[] = ["screen", "input", "no_boot", "disk", "network", "other"];

const kindOf: Partial<Record<AlertRule, TicketKind>> = {
  disk_full: "disk",
  disk_forecast: "disk",
  smart_failing: "disk",
  unreachable: "network",
};

/** Opens a ticket on a computer, possibly to answer an alert. */
export function NewTicketDialog({
  deviceId,
  name,
  rule,
  comment = "",
  onClose,
}: {
  deviceId: string;
  name: string;
  rule?: AlertRule;
  comment?: string;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const client = useQueryClient();
  const navigate = useNavigate();
  const create = useMutation({
    mutationFn: (form: FormData) =>
      unwrap(
        api.POST("/tickets", {
          body: {
            deviceId,
            kind: String(form.get("kind")) as TicketKind,
            comment: String(form.get("comment")),
            rule: rule ?? "",
          },
        }),
      ),
    onSuccess: async (ticket) => {
      await navigate({ to: "/tickets/$id", params: { id: ticket.id } });
      await client.invalidateQueries({ queryKey: ["tickets"] });
    },
  });
  return (
    <Modal title={t("tickets.createFor", { name })} onClose={onClose}>
      <form
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          create.mutate(new FormData(event.currentTarget));
        }}
      >
        <Field label={t("ticket.kind")}>
          {(ids) => (
            <select
              {...ids}
              name="kind"
              defaultValue={rule ? (kindOf[rule] ?? "other") : "screen"}
              className={inputClass}
            >
              {kinds.map((kind) => (
                <option key={kind} value={kind}>
                  {t(`kind.${kind}`)}
                </option>
              ))}
            </select>
          )}
        </Field>
        <Field label={t("ticket.comment")}>
          {(ids) => (
            <textarea
              {...ids}
              name="comment"
              rows={3}
              maxLength={2000}
              dir="auto"
              defaultValue={comment}
              className={`${inputClass} py-2`}
            />
          )}
        </Field>
        {create.isError && <ErrorMessage error={create.error} />}
        <div className="flex justify-end gap-3">
          <Button variant="secondary" onClick={onClose}>
            {t("app.cancel")}
          </Button>
          <Button type="submit" disabled={create.isPending}>
            {t("tickets.create")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
