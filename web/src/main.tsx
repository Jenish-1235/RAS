import { createRoot } from "react-dom/client";
import "./app.css";
import { decoded, token } from "./lib/api";
import { App } from "./App";

// A token may be handed over in the address's fragment, which a browser
// never sends anywhere: #t=TOKEN. It is taken out of the address at once.
if (location.hash.startsWith("#t=")) {
  token.set(decoded(location.hash.slice(3)));
  history.replaceState(null, "", location.pathname);
}
// The page's styles must carry this response's nonce; the dialogs' scroll
// lock writes one, and reads the nonce from here.
(window as unknown as { __webpack_nonce__?: string }).__webpack_nonce__ = document.querySelector<HTMLMetaElement>('meta[name="csp-nonce"]')?.content;
createRoot(document.getElementById("app")!).render(<App />);
