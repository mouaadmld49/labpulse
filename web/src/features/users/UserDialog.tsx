import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";
import { Modal } from "../../components/Modal";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, roles, unwrap, type Role, type User } from "../../lib/api";
import { roomsQuery } from "../rooms/queries";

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
  const [role, setRole] = useState<Role>(user?.role ?? "technician");
  const rooms = useQuery(roomsQuery);
  const given = useQuery({
    queryKey: ["user-rooms", user?.id],
    queryFn: async () => {
      if (!user) return [];
      return (await unwrap(api.GET("/users/{id}/rooms", { params: { path: { id: user.id } } })))
        .roomIds;
    },
    gcTime: 0,
  });
  const ready = role !== "technician" || (rooms.data !== undefined && given.data !== undefined);
  const save = useMutation({
    mutationFn: async (form: FormData) => {
      const saved = await saveAccount(form);
      if (role === "technician")
        await unwrap(
          api.PUT("/users/{id}/rooms", {
            params: { path: { id: saved.id } },
            body: { roomIds: form.getAll("room").map(String) },
          }),
        );
    },
    onSuccess: async () => {
      await client.invalidateQueries({ queryKey: ["users"] });
      if (isSelf) await client.invalidateQueries({ queryKey: ["session"] });
      onClose();
    },
  });
  const saveAccount = (form: FormData) => {
    const text = (name: string) => String(form.get(name) ?? "");
    const displayName = text("displayName");
    if (!user)
      return unwrap(
        api.POST("/users", {
          body: { displayName, role, email: text("email"), password: text("password") },
        }),
      );
    const rights = isSelf
      ? {}
      : {
          role,
          disabled: form.has("disabled"),
          ...(text("password") ? { password: text("password") } : {}),
        };
    return unwrap(
      api.PATCH("/users/{id}", {
        params: { path: { id: user.id } },
        body: { displayName, ...rights },
      }),
    );
  };
  return (
    <Modal
      title={user ? t("users.editNamed", { name: user.displayName }) : t("users.add")}
      onClose={onClose}
    >
      <form
        className="space-y-5"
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
                value={role}
                onChange={(event) => setRole(event.target.value as Role)}
                className={inputClass}
              >
                {roles.map((r) => (
                  <option key={r} value={r}>
                    {t(`role.${r}`)}
                  </option>
                ))}
              </select>
            )}
          </Field>
        )}
        {role === "technician" && rooms.data && given.data && (
          <fieldset className="space-y-2">
            <legend className="font-medium">{t("users.rooms")}</legend>
            <p className="text-sm text-muted">{t("users.roomsHint")}</p>
            {rooms.data.length === 0 && <p>{t("rooms.empty.title")}</p>}
            {rooms.data.map((room) => (
              <label key={room.id} className="flex items-center gap-3">
                <input
                  type="checkbox"
                  name="room"
                  value={room.id}
                  defaultChecked={given.data.includes(room.id)}
                  className="size-5 shrink-0 accent-accent"
                />
                <bdi>{room.name}</bdi>
              </label>
            ))}
          </fieldset>
        )}
        {!isSelf && (
          <Field
            label={t(user ? "users.newPassword" : "users.password")}
            hint={t(user ? "users.newPasswordHint" : "users.passwordHint")}
          >
            {(ids) => (
              <input
                {...ids}
                name="password"
                type="password"
                dir="ltr"
                required={!user}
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
          <Button type="submit" disabled={save.isPending || !ready}>
            {t("app.save")}
          </Button>
        </div>
      </form>
    </Modal>
  );
}
