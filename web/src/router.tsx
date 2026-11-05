import { createBrowserRouter } from "react-router";
import { AgentsScreen } from "./agents/AgentsScreen";
import { AppShell } from "./app/AppShell";
import { NotFound } from "./app/NotFound";
import { DesignSystemPage } from "./design-system/DesignSystemPage";
import { EditEnvironmentScreen } from "./environments/EditEnvironmentScreen";
import { EnvironmentScreen } from "./environments/EnvironmentScreen";
import { EnvironmentsScreen } from "./environments/EnvironmentsScreen";
import { NewEnvironmentScreen } from "./environments/NewEnvironmentScreen";
import { OverviewScreen } from "./overview/OverviewScreen";
import { ReleaseScreen } from "./releases/ReleaseScreen";
import { ReleasesScreen } from "./releases/ReleasesScreen";
import { AddServiceScreen } from "./services/AddServiceScreen";
import { ServiceScreen } from "./services/ServiceScreen";
import { ServicesScreen } from "./services/ServicesScreen";
import { VersionScreen } from "./services/VersionScreen";
import { ConnectTargetScreen } from "./targets/ConnectTargetScreen";
import { TargetScreen } from "./targets/TargetScreen";
import { TargetsScreen } from "./targets/TargetsScreen";
import { WorkloadsScreen } from "./workloads/WorkloadsScreen";

export const router = createBrowserRouter([
  {
    element: <AppShell />,
    children: [
      { index: true, element: <OverviewScreen /> },
      { path: "/releases", element: <ReleasesScreen /> },
      { path: "/releases/:releaseId", element: <ReleaseScreen /> },
      { path: "/workloads", element: <WorkloadsScreen /> },
      { path: "/services", element: <ServicesScreen /> },
      { path: "/services/new", element: <AddServiceScreen /> },
      { path: "/services/:id", element: <ServiceScreen /> },
      { path: "/services/:id/versions/:tag", element: <VersionScreen /> },
      { path: "/environments", element: <EnvironmentsScreen /> },
      { path: "/environments/new", element: <NewEnvironmentScreen /> },
      { path: "/environments/:name", element: <EnvironmentScreen /> },
      { path: "/environments/:name/edit", element: <EditEnvironmentScreen /> },
      { path: "/targets", element: <TargetsScreen /> },
      { path: "/targets/connect", element: <ConnectTargetScreen /> },
      { path: "/targets/:kind/:name", element: <TargetScreen /> },
      { path: "/agents", element: <AgentsScreen /> },
      { path: "/design-system", element: <DesignSystemPage /> },
      { path: "*", element: <NotFound /> },
    ],
  },
]);
