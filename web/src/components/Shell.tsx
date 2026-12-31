import { useQuery } from "@tanstack/react-query";
import { Link, Outlet, useLocation } from "@tanstack/react-router";
import { DropdownMenu } from "radix-ui";
import { useState } from "react";
import { PasswordDialog } from "../features/account/PasswordDialog";
import { alertsQuery } from "../features/alerts/queries";
import { useLogout, UserContext } from "../features/auth/session";
import { unplacedQuery } from "../features/rooms/queries";
import { openTicketsQuery } from "../features/tickets/queries";
import { useI18n } from "../i18n";
import { api, unwrap, type User } from "../lib/api";
import { useFormat } from "../lib/format";
import { useLive } from "../lib/live";
import { Logo } from "./Logo";
import { Preferences } from "./Preferences";

const linkClass =
  "flex min-h-11 shrink-0 items-center gap-1.5 border-b-2 border-transparent px-1 font-medium text-muted hover:text-ink aria-[current=page]:border-accent aria-[current=page]:text-ink";
const itemClass =
  "flex min-h-11 cursor-pointer items-center rounded px-3 outline-none data-highlighted:bg-accent-soft";

function AccountMenu({ user }: { user: User }) {
  const { t } = useI18n();
  const logout = useLogout();
  const [changing, setChanging] = useState(false);
  return (
    <>
      <DropdownMenu.Root>
        <DropdownMenu.Trigger className="min-h-11 rounded-md px-3 text-start text-sm hover:bg-accent-soft">
          <span className="sr-only">{t("nav.account")} : </span>
          <span className="block font-medium">
            <bdi>{user.displayName}</bdi>
          </span>
          <span className="text-muted">{t(`role.${user.role}`)}</span>
        </DropdownMenu.Trigger>
        <DropdownMenu.Portal>
          <DropdownMenu.Content
            align="end"
            sideOffset={4}
            className="z-10 min-w-56 rounded-md border border-line bg-surface p-1"
          >
            <DropdownMenu.Item className={itemClass} onSelect={() => setChanging(true)}>
              {t("account.password")}
            </DropdownMenu.Item>
            <DropdownMenu.Item className={itemClass} onSelect={() => logout.mutate()}>
              {t("nav.logout")}
            </DropdownMenu.Item>
          </DropdownMenu.Content>
        </DropdownMenu.Portal>
      </DropdownMenu.Root>
      {changing && <PasswordDialog onClose={() => setChanging(false)} />}
    </>
  );
}

function Count({ value }: { value: number }) {
  return (
    value > 0 && <span className="rounded-full bg-accent px-2 text-sm text-on-accent">{value}</span>
  );
}

function AlertsLink() {
  const { t } = useI18n();
  const { data } = useQuery(alertsQuery);
  return (
    <Link to="/alertes" className={linkClass}>
      {t("nav.alerts")}
      <Count value={data ? data.alerts.length + data.incidents.length : 0} />
    </Link>
  );
}

function TicketsLink() {
  const { t } = useI18n();
  const { data } = useQuery(openTicketsQuery);
  return (
    <Link to="/tickets" className={linkClass}>
      {t("nav.tickets")}
      <Count value={data?.length ?? 0} />
    </Link>
  );
}

function UnplacedLink() {
  const { t } = useI18n();
  const { data } = useQuery(unplacedQuery);
  return (
    <Link to="/a-placer" className={linkClass}>
      {t("nav.unplaced")}
      <Count value={data?.length ?? 0} />
    </Link>
  );
}

/** A backup that stopped is dangerous: everybody counts on it. */
function BackupWarning() {
  const { t } = useI18n();
  const { data } = useQuery({
    queryKey: ["system"],
    queryFn: () => unwrap(api.GET("/system")),
    refetchInterval: 10 * 60_000,
  });
  if (data?.backup !== "failed" && data?.backup !== "late") return null;
  return (
    <p role="alert" className="bg-alert px-4 py-2 text-center font-medium text-on-alert">
      {t(`backup.${data.backup}`)}
    </p>
  );
}

export function Shell({ user }: { user: User }) {
  const { t } = useI18n();
  const f = useFormat();
  const lostSince = useLive();
  // Rooms and computers belong to the first entry of the menu.
  const inRooms = useLocation({ select: (l) => /^\/(salles|postes)\//.test(l.pathname) });
  return (
    <UserContext value={user}>
      <a
        href="#content"
        className="sr-only focus:not-sr-only focus:absolute focus:start-4 focus:top-4 focus:z-10 focus:bg-surface focus:p-3"
      >
        {t("app.skip")}
      </a>
      <header className="border-b print:hidden border-line bg-surface">
        <div className="mx-auto flex max-w-6xl flex-wrap items-center gap-x-8 gap-y-2 px-4 pt-3 sm:px-6">
          <Logo />
          <div className="ms-auto flex flex-wrap items-center gap-1">
            <Preferences />
            <AccountMenu user={user} />
          </div>
          <nav aria-label={t("nav.label")} className="flex basis-full gap-6 overflow-x-auto">
            <Link to="/" className={linkClass} {...(inRooms ? { "aria-current": "page" } : {})}>
              {t("nav.rooms")}
            </Link>
            <AlertsLink />
            <TicketsLink />
            <Link to="/examens" className={linkClass}>
              {t("nav.exams")}
            </Link>
            {user.role !== "technician" && (
              <Link to="/rapports" className={linkClass}>
                {t("nav.reports")}
              </Link>
            )}
            {user.role === "admin" && (
              <>
                <UnplacedLink />
                <Link to="/comptes" className={linkClass}>
                  {t("nav.users")}
                </Link>
              </>
            )}
          </nav>
        </div>
      </header>
      {lostSince && (
        <p role="alert" className="bg-alert px-4 py-2 text-center font-medium text-on-alert">
          {t("live.lost", { time: f.time(lostSince) })}
        </p>
      )}
      {user.role === "admin" && <BackupWarning />}
      <main
        id="content"
        tabIndex={-1}
        className="mx-auto max-w-6xl px-4 py-8 sm:px-6 print:max-w-none print:p-0"
      >
        <Outlet />
      </main>
    </UserContext>
  );
}
