import { createBrowserRouter } from "react-router";
import { AppShell } from "./app/AppShell";
import { NotFound } from "./app/NotFound";
import { DesignSystemPage } from "./design-system/DesignSystemPage";

export const router = createBrowserRouter([
  {
    element: <AppShell />,
    children: [
      { path: "/design-system", element: <DesignSystemPage /> },
      { path: "*", element: <NotFound /> },
    ],
  },
]);
