import { createBrowserRouter } from "react-router";
import { AppShell } from "./app/AppShell";
import { NotFound } from "./app/NotFound";
import { DesignSystemPage } from "./design-system/DesignSystemPage";
import { ReleaseScreen } from "./releases/ReleaseScreen";
import { ReleasesScreen } from "./releases/ReleasesScreen";

export const router = createBrowserRouter([
  {
    element: <AppShell />,
    children: [
      { path: "/releases", element: <ReleasesScreen /> },
      { path: "/releases/:releaseId", element: <ReleaseScreen /> },
      { path: "/design-system", element: <DesignSystemPage /> },
      { path: "*", element: <NotFound /> },
    ],
  },
]);
