import styles from "./App.module.css";

export function App() {
  return (
    <div className={styles.app}>
      <header className={styles.bar}>
        <span className={styles.wordmark}>RAS</span>
        <span className={styles.sample}>Prototype · sample data</span>
      </header>
      <main className={styles.main} />
    </div>
  );
}
