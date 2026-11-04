import { Boxes, Bot, LayoutGrid, Layers, Palette, Rocket, Server } from "lucide-react";
import { useEffect, useRef } from "react";
import { NavLink, Outlet, useLocation } from "react-router";
import { useWorkspace } from "../api/queries";
import { Badge } from "../ui/Badge";
import { cx } from "../lib/cx";
import styles from "./AppShell.module.css";

const nav = [
  { to: "/", label: "Overview", icon: LayoutGrid, end: true },
  { to: "/releases", label: "Releases", icon: Rocket, end: false },
  { to: "/workloads", label: "Workloads", icon: Boxes, end: false },
  { to: "/environments", label: "Environments", icon: Layers, end: false },
  { to: "/targets", label: "Targets", icon: Server, end: false },
  { to: "/agents", label: "Agents", icon: Bot, end: false },
];

/** The frame around every screen: the sidebar on wide screens, a top bar on phones. */
export function AppShell() {
  const { pathname } = useLocation();
  const navRef = useRef<HTMLElement>(null);
  const mainRef = useRef<HTMLElement>(null);
  const shownPath = useRef(pathname);

  // After a route change, move focus to the new page and keep the current tab in view on phones.
  useEffect(() => {
    navRef.current?.querySelector('[aria-current="page"]')?.scrollIntoView({ inline: "nearest", block: "nearest" });
    if (shownPath.current === pathname) return;
    shownPath.current = pathname;
    mainRef.current?.focus({ preventScroll: true });
  }, [pathname]);

  // On phones the nav scrolls sideways: mark which edges hide tabs, so CSS can fade them.
  useEffect(() => {
    const nav = navRef.current;
    if (!nav) return;
    const update = () => {
      nav.toggleAttribute("data-more-before", nav.scrollLeft > 1);
      nav.toggleAttribute("data-more-after", nav.scrollLeft + nav.clientWidth < nav.scrollWidth - 1);
    };

    const observer = new ResizeObserver(update);
    observer.observe(nav);
    nav.addEventListener("scroll", update, { passive: true });
    return () => {
      observer.disconnect();
      nav.removeEventListener("scroll", update);
    };
  }, []);

  return (
    <div className={styles.shell}>
      <a href="#main" className={styles.skip}>
        Skip to content
      </a>
      <aside className={styles.sidebar}>
        <span className={styles.wordmark}>RAS</span>
        <WorkspaceChip />
        <nav ref={navRef} aria-label="Main" className={styles.nav}>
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
      <main ref={mainRef} id="main" tabIndex={-1} className={styles.main}>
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
