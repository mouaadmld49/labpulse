import { createRootRoute, createRoute, createRouter } from "@tanstack/react-router";
import { NotFoundMessage } from "../components/ui";
import { AlertsPage } from "../features/alerts/AlertsPage";
import { RoomSettingsPage } from "../features/alerts/RoomSettingsPage";
import { DevicePage } from "../features/devices/DevicePage";
import { UnplacedPage } from "../features/devices/UnplacedPage";
import { ExamsPage } from "../features/exams/ExamsPage";
import { ReportsPage } from "../features/reports/ReportsPage";
import { LabelsPage } from "../features/rooms/LabelsPage";
import { PlanEditorPage } from "../features/rooms/PlanEditor";
import { RoomPage } from "../features/rooms/RoomPage";
import { RoomsPage } from "../features/rooms/RoomsPage";
import { TicketPage } from "../features/tickets/TicketPage";
import { TicketsPage } from "../features/tickets/TicketsPage";
import { UsersPage } from "../features/users/UsersPage";
import { useI18n } from "../i18n";
import { Gate } from "./Gate";

function NotFound() {
  const { t } = useI18n();
  return <NotFoundMessage>{t("app.notFound")}</NotFoundMessage>;
}

const root = createRootRoute({ component: Gate, notFoundComponent: NotFound });
const getParentRoute = () => root;
const rooms = createRoute({ getParentRoute, path: "/", component: RoomsPage });
const room = createRoute({
  getParentRoute,
  path: "/salles/$code",
  component: function Room() {
    return <RoomPage code={room.useParams().code} />;
  },
});
const editor = createRoute({
  getParentRoute,
  path: "/salles/$code/modifier",
  component: function Editor() {
    return <PlanEditorPage code={editor.useParams().code} />;
  },
});
const settings = createRoute({
  getParentRoute,
  path: "/salles/$code/reglages",
  component: function Settings() {
    return <RoomSettingsPage code={settings.useParams().code} />;
  },
});
const labels = createRoute({
  getParentRoute,
  path: "/salles/$code/etiquettes",
  component: function Labels() {
    return <LabelsPage code={labels.useParams().code} />;
  },
});
const tickets = createRoute({ getParentRoute, path: "/tickets", component: TicketsPage });
const ticket = createRoute({
  getParentRoute,
  path: "/tickets/$id",
  component: function Ticket() {
    const { id } = ticket.useParams();
    return <TicketPage key={id} id={id} />;
  },
});
const exams = createRoute({ getParentRoute, path: "/examens", component: ExamsPage });
const reports = createRoute({ getParentRoute, path: "/rapports", component: ReportsPage });
const alerts = createRoute({ getParentRoute, path: "/alertes", component: AlertsPage });
const device = createRoute({
  getParentRoute,
  path: "/postes/$id",
  component: function Device() {
    const { id } = device.useParams();
    return <DevicePage key={id} id={id} />;
  },
});
const unplaced = createRoute({ getParentRoute, path: "/a-placer", component: UnplacedPage });
const users = createRoute({ getParentRoute, path: "/comptes", component: UsersPage });

export const router = createRouter({
  routeTree: root.addChildren([
    exams,
    reports,
    rooms,
    room,
    editor,
    settings,
    labels,
    alerts,
    tickets,
    ticket,
    device,
    unplaced,
    users,
  ]),
});

declare module "@tanstack/react-router" {
  interface Register {
    router: typeof router;
  }
}
