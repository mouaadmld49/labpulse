import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import { Modal } from "../../components/Modal";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";

export function RoomDialog({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const client = useQueryClient();
  const navigate = useNavigate();
  const create = useMutation({
    mutationFn: (form: FormData) =>
      unwrap(
        api.POST("/rooms", {
          body: {
            code: String(form.get("code")),
            name: String(form.get("name")),
            columns: Number(form.get("columns")),
            rows: Number(form.get("rows")),
          },
        }),
      ),
    onSuccess: async (room) => {
      await client.invalidateQueries({ queryKey: ["rooms"] });
      void client.invalidateQueries({ queryKey: ["unplaced"] });
      await navigate({ to: "/salles/$code", params: { code: room.code } });
    },
  });
  return (
    <Modal title={t("rooms.add")} onClose={onClose}>
      <form
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          create.mutate(new FormData(event.currentTarget));
        }}
      >
        <Field label={t("rooms.code")} hint={t("rooms.codeHint")}>
          {(ids) => (
            <input {...ids} name="code" dir="ltr" required maxLength={10} className={inputClass} />
          )}
        </Field>
        <Field label={t("rooms.name")}>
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
        <div className="grid grid-cols-2 gap-4">
          {(["columns", "rows"] as const).map((name) => (
            <Field key={name} label={t(`rooms.${name}`)}>
              {(ids) => (
                <input
                  {...ids}
                  name={name}
                  type="number"
                  min={1}
                  max={20}
                  required
                  defaultValue={name === "columns" ? 6 : 5}
                  className={inputClass}
                />
              )}
            </Field>
          ))}
        </div>
        {create.isError && <ErrorMessage error={create.error} />}
        <div className="flex justify-end gap-3">
          <Button variant="secondary" onClick={onClose}>
            {t("app.cancel")}
          </Button>
          <Button type="submit" disabled={create.isPending}>
            {t("app.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
