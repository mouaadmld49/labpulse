import { Link } from "@tanstack/react-router";
import { useId, type ComponentProps, type ReactNode } from "react";
import { useI18n, errorKey } from "../i18n";
import { errorCode } from "../lib/api";

const variants = {
  primary: "bg-accent text-on-accent hover:bg-accent-hover",
  secondary: "border border-control bg-surface text-ink hover:bg-accent-soft",
  quiet: "text-ink hover:bg-accent-soft",
};

export function Button({
  variant = "primary",
  className = "",
  type = "button",
  ...props
}: ComponentProps<"button"> & { variant?: keyof typeof variants }) {
  return (
    <button
      type={type}
      className={`inline-flex min-h-11 items-center justify-center gap-2 rounded-md px-4 font-medium transition-colors disabled:opacity-60 ${variants[variant]} ${className}`}
      {...props}
    />
  );
}

/** A link that looks like a secondary button. */
export const secondaryLink =
  "inline-flex min-h-11 items-center rounded-md border border-control bg-surface px-4 font-medium text-ink hover:bg-accent-soft";

export const inputClass =
  "min-h-11 w-full rounded-md border border-control bg-surface px-3 text-ink disabled:opacity-60";

export function Field({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: (ids: { id: string; "aria-describedby"?: string }) => ReactNode;
}) {
  const id = useId();
  return (
    <div className="space-y-1.5">
      <label htmlFor={id} className="block font-medium">
        {label}
      </label>
      {children(hint ? { id, "aria-describedby": `${id}-hint` } : { id })}
      {hint && (
        <p id={`${id}-hint`} className="text-sm text-muted">
          {hint}
        </p>
      )}
    </div>
  );
}

export function ErrorMessage({ error }: { error: unknown }) {
  const { t } = useI18n();
  return (
    <p role="alert" className="rounded-md bg-danger-soft px-3 py-2 text-danger">
      {t(errorKey(errorCode(error)))}
    </p>
  );
}

export function Loading() {
  const { t } = useI18n();
  return (
    <p role="status" className="p-8 text-center text-muted">
      {t("app.loading")}
    </p>
  );
}

export function LoadError({ error, retry }: { error: unknown; retry: () => void }) {
  const { t } = useI18n();
  return (
    <div className="mx-auto max-w-md space-y-4 p-8 text-center">
      <ErrorMessage error={error} />
      <Button variant="secondary" onClick={retry}>
        {t("app.retry")}
      </Button>
    </div>
  );
}

export function NotFoundMessage({ children }: { children: ReactNode }) {
  const { t } = useI18n();
  return (
    <div className="py-16 text-center">
      <h1 className="text-xl font-semibold">{children}</h1>
      <Link to="/" className="mt-3 inline-block text-accent underline">
        {t("app.backHome")}
      </Link>
    </div>
  );
}
