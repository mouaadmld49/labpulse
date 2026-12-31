import { Link, Outlet } from "@tanstack/react-router";
import { useLogout } from "../features/auth/session";
import { useI18n } from "../i18n";
import type { User } from "../lib/api";
import { Logo } from "./Logo";
import { Preferences } from "./Preferences";
import { Button } from "./ui";

const linkClass =
  "flex min-h-11 items-center border-b-2 border-transparent px-1 font-medium text-muted hover:text-ink aria-[current=page]:border-accent aria-[current=page]:text-ink";

export function Shell({ user }: { user: User }) {
  const { t } = useI18n();
  const logout = useLogout();
  return (
    <>
      <a
        href="#content"
        className="sr-only focus:not-sr-only focus:absolute focus:start-4 focus:top-4 focus:z-10 focus:bg-surface focus:p-3"
      >
        {t("app.skip")}
      </a>
      <header className="border-b border-line bg-surface">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-8 gap-y-2 px-4 pt-3 sm:px-6">
          <Logo />
          <div className="ms-auto flex flex-wrap items-center gap-1">
            <Preferences />
            <span className="px-3 text-sm">
              <span className="block font-medium">
                <bdi>{user.displayName}</bdi>
              </span>
              <span className="text-muted">{t(`role.${user.role}`)}</span>
            </span>
            <Button variant="quiet" disabled={logout.isPending} onClick={() => logout.mutate()}>
              {t("nav.logout")}
            </Button>
          </div>
          <nav aria-label={t("nav.label")} className="flex basis-full gap-6">
            <Link to="/" className={linkClass}>
              {t("nav.rooms")}
            </Link>
            {user.role === "admin" && (
              <Link to="/comptes" className={linkClass}>
                {t("nav.users")}
              </Link>
            )}
          </nav>
        </div>
      </header>
      <main id="content" tabIndex={-1} className="mx-auto max-w-6xl px-4 py-8 sm:px-6">
        <Outlet />
      </main>
    </>
  );
}
