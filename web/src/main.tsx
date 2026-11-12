import { createRoot } from "react-dom/client";
import "./app.css";
import { token } from "./lib/api";
import { App } from "./App";

// A token may be handed over in the address's fragment, which a browser
// never sends anywhere: #t=TOKEN. It is taken out of the address at once.
if (location.hash.startsWith("#t=")) {
  token.set(decodeURIComponent(location.hash.slice(3)));
  history.replaceState(null, "", location.pathname);
}
createRoot(document.getElementById("app")!).render(<App />);
