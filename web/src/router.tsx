import { createBrowserRouter, Navigate } from "react-router";
import { DesignSystemPage } from "./design-system/DesignSystemPage";

export const router = createBrowserRouter([
  { path: "/design-system", element: <DesignSystemPage /> },
  // Until the app shell lands, everything else opens the design system.
  { path: "*", element: <Navigate to="/design-system" replace /> },
]);
