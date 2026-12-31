import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Button, ErrorMessage, Field, inputClass } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, unwrap } from "../../lib/api";
import { AuthLayout } from "./AuthLayout";
import { sessionQuery } from "./session";

export function LoginPage() {
  const { t } = useI18n();
  const client = useQueryClient();
  const login = useMutation({
    mutationFn: (body: { email: string; password: string }) =>
      unwrap(api.POST("/auth/login", { body })),
    onSuccess: (session) => client.setQueryData(sessionQuery.queryKey, session),
  });
  return (
    <AuthLayout title={t("login.title")}>
      <form
        className="space-y-5"
        onSubmit={(event) => {
          event.preventDefault();
          const form = new FormData(event.currentTarget);
          login.mutate({
            email: String(form.get("email")),
            password: String(form.get("password")),
          });
        }}
      >
        <Field label={t("login.email")}>
          {(ids) => (
            <input
              {...ids}
              name="email"
              type="email"
              dir="ltr"
              required
              autoFocus
              autoComplete="username"
              className={inputClass}
            />
          )}
        </Field>
        <Field label={t("login.password")}>
          {(ids) => (
            <input
              {...ids}
              name="password"
              type="password"
              dir="ltr"
              required
              autoComplete="current-password"
              className={inputClass}
            />
          )}
        </Field>
        {login.isError && <ErrorMessage error={login.error} />}
        <Button type="submit" className="w-full" disabled={login.isPending}>
          {t("login.submit")}
        </Button>
      </form>
      <p className="text-sm text-muted">{t("login.help")}</p>
    </AuthLayout>
  );
}
