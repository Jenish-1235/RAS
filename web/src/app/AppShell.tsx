import { Boxes, Bot, LayoutGrid, Palette, Rocket, Server } from "lucide-react";
import { NavLink, Outlet } from "react-router";
import { useWorkspace } from "../api/queries";
import { Badge } from "../ui/Badge";
import { cx } from "../lib/cx";
import styles from "./AppShell.module.css";

const nav = [
  { to: "/", label: "Overview", icon: LayoutGrid, end: true },
  { to: "/releases", label: "Releases", icon: Rocket, end: false },
  { to: "/workloads", label: "Workloads", icon: Boxes, end: false },
  { to: "/targets", label: "Targets", icon: Server, end: false },
  { to: "/agents", label: "Agents", icon: Bot, end: false },
];

/** The frame around every screen: the sidebar on wide screens, a top bar on phones. */
export function AppShell() {
  return (
    <div className={styles.shell}>
      <aside className={styles.sidebar}>
        <span className={styles.wordmark}>RAS</span>
        <WorkspaceChip />
        <nav aria-label="Main" className={styles.nav}>
          {nav.map(({ to, label, icon: Icon, end }) => (
            <NavLink key={to} to={to} end={end} className={({ isActive }) => cx(styles.link, isActive && styles.active)}>
              <Icon aria-hidden="true" />
              {label}
            </NavLink>
          ))}
        </nav>
        <div className={styles.footer}>
          <NavLink to="/design-system" className={({ isActive }) => cx(styles.link, isActive && styles.active)}>
            <Palette aria-hidden="true" />
            Design system
          </NavLink>
        </div>
      </aside>
      <main className={styles.main}>
        <Outlet />
      </main>
    </div>
  );
}

function WorkspaceChip() {
  const { data: workspace } = useWorkspace();
  if (!workspace) return <div className={styles.workspace} aria-hidden="true" />;

  return (
    <div className={styles.workspace}>
      <span className={styles.initial} aria-hidden="true">
        {workspace.name.charAt(0).toUpperCase()}
      </span>
      <span className={styles.workspaceText}>
        <span className={styles.workspaceName}>{workspace.name}</span>
        <span className={styles.environment}>{workspace.environment}</span>
      </span>
      {workspace.agentsFrozen && <Badge tone="accent">Agents frozen</Badge>}
    </div>
  );
}
