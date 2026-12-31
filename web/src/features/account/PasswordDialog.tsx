import { useMutation } from "@tanstack/react-query";
import { Modal } from "../../components/Modal";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";

export function PasswordDialog({ onClose }: { onClose: () => void }) {
  const { t } = useI18n();
  const change = useMutation({
    mutationFn: (body: { current: string; next: string }) =>
      unwrap(api.POST("/auth/password", { body })),
  });
  return (
    <Modal title={t("account.password")} onClose={onClose}>
      {change.isSuccess ? (
        <div className="space-y-5">
          <p role="status">{t("account.done")}</p>
          <Button onClick={onClose}>{t("app.close")}</Button>
        </div>
      ) : (
        <form
          className="space-y-5"
          onSubmit={(event) => {
            event.preventDefault();
            const form = new FormData(event.currentTarget);
            change.mutate({ current: String(form.get("current")), next: String(form.get("next")) });
          }}
        >
          <Field label={t("account.current")}>
            {(ids) => (
              <input
                {...ids}
                name="current"
                type="password"
                dir="ltr"
                required
                autoComplete="current-password"
                className={inputClass}
              />
            )}
          </Field>
          <Field label={t("account.next")} hint={t("account.nextHint")}>
            {(ids) => (
              <input
                {...ids}
                name="next"
                type="password"
                dir="ltr"
                required
                minLength={12}
                maxLength={128}
                autoComplete="new-password"
                className={inputClass}
              />
            )}
          </Field>
          {change.isError && <ErrorMessage error={change.error} />}
          <div className="flex justify-end gap-3">
            <Button variant="secondary" onClick={onClose}>
              {t("app.cancel")}
            </Button>
            <Button type="submit" disabled={change.isPending}>
              {t("app.save")}
            </Button>
          </div>
        </form>
      )}
    </Modal>
  );
}
