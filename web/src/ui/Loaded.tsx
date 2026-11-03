import type { ReactNode } from "react";
import type { Load } from "../api/useLoad";
import styles from "./Loaded.module.css";

type LoadedProps<T> = {
  state: Load<T>;
  /** What is loading, as a person would say it: "releases". */
  what: string;
  children: (data: T) => ReactNode;
};

/** Shows loading and failure the same way everywhere, and the content once it's there. */
export function Loaded<T>({ state, what, children }: LoadedProps<T>) {
  if (state.status === "loading") {
    return <p className={styles.note}>Loading {what}…</p>;
  }
  if (state.status === "failed") {
    return (
      <p className={styles.error} role="alert">
        Couldn't load {what}: {state.error}. Reload the page to try again.
      </p>
    );
  }
  return <>{children(state.data)}</>;
}
