import { useEffect, useState } from "react";

export type Load<T> =
  | { status: "loading" }
  | { status: "failed"; error: string }
  | { status: "loaded"; data: T };

/**
 * Runs load when the component mounts and tracks its outcome. Pass a stable
 * function (defined at module level or memoized), or it reloads every render.
 */
export function useLoad<T>(load: () => Promise<T>): Load<T> {
  const [state, setState] = useState<Load<T>>({ status: "loading" });

  useEffect(() => {
    let cancelled = false;
    load().then(
      (data) => {
        if (!cancelled) setState({ status: "loaded", data });
      },
      (err: unknown) => {
        if (!cancelled) setState({ status: "failed", error: err instanceof Error ? err.message : String(err) });
      },
    );
    return () => {
      cancelled = true;
    };
  }, [load]);

  return state;
}
