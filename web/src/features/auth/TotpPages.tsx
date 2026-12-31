import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toString as toSvg } from "qrcode";
import type { ReactNode } from "react";
import { Button, ErrorMessage, Field, inputClass, LoadError, Loading } from "../../components/ui";
import { useI18n } from "../../i18n";
import { api, ApiError, unwrap } from "../../lib/api";
import { AuthLayout } from "./AuthLayout";
import { sessionQuery, useLogout } from "./session";

function CodeForm({
  submitLabel,
  hint,
  error,
  pending,
  onCode,
}: {
  submitLabel: string;
  hint?: string;
  error: unknown;
  pending: boolean;
  onCode: (code: string) => void;
}) {
  const { t } = useI18n();
  return (
    <form
      className="space-y-5"
      onSubmit={(event) => {
        event.preventDefault();
        onCode(String(new FormData(event.currentTarget).get("code")));
      }}
    >
      <Field label={t("totp.code")} {...(hint ? { hint } : {})}>
        {(ids) => (
          <input
            {...ids}
            name="code"
            dir="ltr"
            required
            autoFocus
            maxLength={24}
            autoComplete="one-time-code"
            className={`${inputClass} text-center text-xl tracking-widest`}
          />
        )}
      </Field>
      {error != null && <ErrorMessage error={error} />}
      <Button type="submit" className="w-full" disabled={pending}>
        {submitLabel}
      </Button>
    </form>
  );
}

function LogoutButton() {
  const { t } = useI18n();
  const logout = useLogout();
  return (
    <Button variant="quiet" disabled={logout.isPending} onClick={() => logout.mutate()}>
      {t("nav.logout")}
    </Button>
  );
}

/** An expired pending session sends the person back to the password page. */
function useSessionLost() {
  const client = useQueryClient();
  return (error: Error) => {
    if (error instanceof ApiError && error.code === "no_session")
      client.setQueryData(sessionQuery.queryKey, null);
  };
}

export function TotpVerifyPage() {
  const { t } = useI18n();
  const client = useQueryClient();
  const verify = useMutation({
    mutationFn: (code: string) => unwrap(api.POST("/auth/totp/verify", { body: { code } })),
    onSuccess: (session) => client.setQueryData(sessionQuery.queryKey, session),
    onError: useSessionLost(),
  });
  return (
    <AuthLayout title={t("totp.title")} intro={t("totp.intro")}>
      <CodeForm
        submitLabel={t("totp.submit")}
        hint={t("totp.recoveryHint")}
        error={verify.error}
        pending={verify.isPending}
        onCode={verify.mutate}
      />
      <LogoutButton />
    </AuthLayout>
  );
}

export function TotpSetupPage({ onEnabled }: { onEnabled: (recoveryCodes: string[]) => void }) {
  const { t } = useI18n();
  const setup = useQuery({
    queryKey: ["totp-setup"],
    queryFn: async () => {
      const data = await unwrap(api.POST("/auth/totp/setup"));
      const svg = await toSvg(data.uri, { type: "svg", margin: 2 });
      return { secret: data.secret, image: `data:image/svg+xml,${encodeURIComponent(svg)}` };
    },
    // Each call creates a new secret, which would cancel the code already scanned.
    staleTime: Infinity,
    gcTime: 0,
    retry: false,
  });
  const enable = useMutation({
    mutationFn: (code: string) => unwrap(api.POST("/auth/totp/enable", { body: { code } })),
    onSuccess: (data) => onEnabled(data.recoveryCodes),
    onError: useSessionLost(),
  });
  let content: ReactNode;
  if (setup.isPending) content = <Loading />;
  else if (setup.isError)
    content = <LoadError error={setup.error} retry={() => void setup.refetch()} />;
  else
    content = (
      <>
        <img
          src={setup.data.image}
          alt={t("setup.qr")}
          className="size-52 self-center rounded-md border border-line bg-white"
        />
        <p className="text-sm text-muted">
          {t("setup.manual")}
          <code dir="ltr" className="mt-1 block text-base break-all text-ink">
            {setup.data.secret.match(/.{1,4}/g)?.join(" ")}
          </code>
        </p>
        <CodeForm
          submitLabel={t("setup.submit")}
          error={enable.error}
          pending={enable.isPending}
          onCode={enable.mutate}
        />
      </>
    );
  return (
    <AuthLayout title={t("setup.title")} intro={t("setup.intro")}>
      {content}
      <LogoutButton />
    </AuthLayout>
  );
}

export function RecoveryCodesPage({ codes, onDone }: { codes: string[]; onDone: () => void }) {
  const { t } = useI18n();
  return (
    <AuthLayout title={t("recovery.title")} intro={t("recovery.intro")}>
      <ul
        dir="ltr"
        className="grid gap-x-6 gap-y-1 rounded-md border border-line bg-surface p-4 text-center tabular-nums sm:grid-cols-2"
      >
        {codes.map((code) => (
          <li key={code}>
            <code className="text-sm">{code}</code>
          </li>
        ))}
      </ul>
      <Button onClick={onDone}>{t("recovery.done")}</Button>
    </AuthLayout>
  );
}
