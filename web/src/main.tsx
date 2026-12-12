import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { loadApi } from "./api/client";
import { App } from "./App";
import { ErrorBoundary } from "./components/ErrorBoundary";
import { href } from "./lib/hangar";
import "./index.css";

// The bare address shows Changes; naming it keeps Back and same-page links exact.
history.scrollRestoration = "manual";
if (!location.hash) history.replaceState(null, "", href("changes"));

const root = document.getElementById("root");
if (!root) throw new Error("index.html has no #root element");

const api = await loadApi();
createRoot(root).render(
  <StrictMode>
    <ErrorBoundary>
      <App api={api} />
    </ErrorBoundary>
  </StrictMode>,
);
