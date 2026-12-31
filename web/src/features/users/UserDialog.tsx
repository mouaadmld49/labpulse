import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Dialog } from "radix-ui";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, roles, unwrap, type Role, type User } from "../../lib/api";

/** Creates an account, or changes `user` when it is given. */
export function UserDialog({
  user,
  isSelf,
  onClose,
}: {
  user?: User;
  isSelf: boolean;
  onClose: () => void;
}) {
  const { t } = useI18n();
  const client = useQueryClient();
  const save = useMutation({
    mutationFn: (form: FormData) => {
      const text = (name: string) => String(form.get(name) ?? "");
      const displayName = text("displayName");
      const role = text("role") as Role;
      if (!user)
        return unwrap(
          api.POST("/users", {
            body: { displayName, role, email: text("email"), password: text("password") },
          }),
        );
      const rights = isSelf ? {} : { role, disabled: form.has("disabled") };
      return unwrap(
        api.PATCH("/users/{id}", {
          params: { path: { id: user.id } },
          body: { displayName, ...rights },
        }),
      );
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["users"] });
      if (isSelf) await client.invalidateQueries({ queryKey: ["session"] });
      onClose();
    },
  });
  return (
    <Dialog.Root open onOpenChange={(open) => !open && onClose()}>
      <Dialog.Portal>
        <Dialog.Overlay className="fixed inset-0 bg-black/50" />
        <Dialog.Content
          aria-describedby={undefined}
          className="fixed inset-x-4 top-1/2 mx-auto max-h-[92dvh] max-w-md -translate-y-1/2 overflow-y-auto rounded-lg border border-line bg-surface p-6"
        >
          <Dialog.Title className="text-xl font-semibold">
            {user ? t("users.editNamed", { name: user.displayName }) : t("users.add")}
          </Dialog.Title>
          <form
            className="mt-5 space-y-5"
            onSubmit={(event) => {
              event.preventDefault();
              save.mutate(new FormData(event.currentTarget));
            }}
          >
            <Field label={t("users.name")}>
              {(ids) => (
                <input
                  {...ids}
                  name="displayName"
                  dir="auto"
                  required
                  maxLength={100}
                  defaultValue={user?.displayName}
                  autoComplete="off"
                  className={inputClass}
                />
              )}
            </Field>
            {!user && (
              <Field label={t("users.email")}>
                {(ids) => (
                  <input
                    {...ids}
                    name="email"
                    type="email"
                    dir="ltr"
                    required
                    autoComplete="off"
                    className={inputClass}
                  />
                )}
              </Field>
            )}
            {!isSelf && (
              <Field label={t("users.role")}>
                {(ids) => (
                  <select
                    {...ids}
                    name="role"
                    defaultValue={user?.role ?? "technician"}
                    className={inputClass}
                  >
                    {roles.map((role) => (
                      <option key={role} value={role}>
                        {t(`role.${role}`)}
                      </option>
                    ))}
                  </select>
                )}
              </Field>
            )}
            {!user && (
              <Field label={t("users.password")} hint={t("users.passwordHint")}>
                {(ids) => (
                  <input
                    {...ids}
                    name="password"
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
            )}
            {user && !isSelf && (
              <label className="flex gap-3">
                <input
                  type="checkbox"
                  name="disabled"
                  defaultChecked={user.disabled}
                  className="mt-1 size-5 shrink-0 accent-accent"
                />
                <span>
                  <span className="block font-medium">{t("users.disable")}</span>
                  <span className="text-sm text-muted">{t("users.disableHint")}</span>
                </span>
              </label>
            )}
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
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  );
}
