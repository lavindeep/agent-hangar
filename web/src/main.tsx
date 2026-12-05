import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { loadApi } from "./api/client";
import { App } from "./App";
import { ErrorBoundary } from "./components/ErrorBoundary";
import "./index.css";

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
