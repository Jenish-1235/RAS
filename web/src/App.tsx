import { useEffect, useState } from "react";

type Health = "checking" | "online" | "unreachable";

export function App() {
  const [health, setHealth] = useState<Health>("checking");

  useEffect(() => {
    fetch("/healthz")
      .then((r) => setHealth(r.ok ? "online" : "unreachable"))
      .catch(() => setHealth("unreachable"));
  }, []);

  return (
    <main className="shell">
      <h1 className="wordmark">RAS</h1>
      <p className="tagline">Release Any System</p>
      <p className={`status status-${health}`}>
        <span className="dot" aria-hidden="true" />
        {health === "checking" && "Checking the control plane…"}
        {health === "online" && "Control plane online"}
        {health === "unreachable" && "Can't reach the control plane. Is `ras server` running?"}
      </p>
    </main>
  );
}
