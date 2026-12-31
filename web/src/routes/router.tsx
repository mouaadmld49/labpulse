import { createRootRoute, createRoute, createRouter, Link } from "@tanstack/react-router";
import { RoomsPage } from "../features/home/RoomsPage";
import { UsersPage } from "../features/users/UsersPage";
import { useI18n } from "../i18n";
import { Gate } from "./Gate";

function NotFound() {
  const { t } = useI18n();
  return (
    <div className="py-16 text-center">
      <h1 className="text-xl font-semibold">{t("app.notFound")}</h1>
      <Link to="/" className="mt-3 inline-block text-accent underline">
        {t("app.backHome")}
      </Link>
    </div>
  );
}

const root = createRootRoute({ component: Gate, notFoundComponent: NotFound });
const rooms = createRoute({ getParentRoute: () => root, path: "/", component: RoomsPage });
const users = createRoute({ getParentRoute: () => root, path: "/comptes", component: UsersPage });

export const router = createRouter({ routeTree: root.addChildren([rooms, users]) });

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
