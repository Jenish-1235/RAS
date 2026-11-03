import { useState } from "react";
import { ReleaseDetail } from "./releases/ReleaseDetail";
import { ReleasesScreen } from "./releases/ReleasesScreen";
import { WorkloadsScreen } from "./workloads/WorkloadsScreen";
import styles from "./App.module.css";

type Screen = "workloads" | "releases";

const screens: { id: Screen; label: string }[] = [
  { id: "workloads", label: "Workloads" },
  { id: "releases", label: "Releases" },
];

export function App() {
  const [screen, setScreen] = useState<Screen>("workloads");
  const [openReleaseId, setOpenReleaseId] = useState<string | null>(null);

  function show(next: Screen) {
    setScreen(next);
    setOpenReleaseId(null);
  }

  return (
    <div className={styles.app}>
      <header className={styles.bar}>
        <span className={styles.wordmark}>RAS</span>
        <nav aria-label="Main">
          <ul className={styles.tabs}>
            {screens.map((s) => (
              <li key={s.id}>
                <button
                  type="button"
                  className={styles.tab}
                  aria-current={screen === s.id ? "page" : undefined}
                  onClick={() => show(s.id)}
                >
                  {s.label}
                </button>
              </li>
            ))}
          </ul>
        </nav>
        <span className={styles.sample}>Prototype · sample data</span>
      </header>
      <main className={styles.main}>
        {screen === "workloads" && <WorkloadsScreen />}
        {screen === "releases" && openReleaseId === null && <ReleasesScreen onOpen={setOpenReleaseId} />}
        {screen === "releases" && openReleaseId !== null && (
          <ReleaseDetail releaseId={openReleaseId} onBack={() => setOpenReleaseId(null)} />
        )}
      </main>
    </div>
  );
}
