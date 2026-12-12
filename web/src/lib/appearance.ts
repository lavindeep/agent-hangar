import { useSyncExternalStore } from "react";

export type Appearance = {
  theme: "system" | "light" | "dark";
  large: boolean;
};

const key = "hangar.appearance";
const dark = matchMedia("(prefers-color-scheme: dark)");

function read(): Appearance {
  try {
    const saved = JSON.parse(localStorage.getItem(key) ?? "{}") as Partial<Appearance> | null;
    return {
      theme: saved?.theme === "light" || saved?.theme === "dark" ? saved.theme : "system",
      large: saved?.large === true,
    };
  } catch {
    return { theme: "system", large: false };
  }
}

let current = read();
const listeners = new Set<() => void>();
function show() {
  const root = document.documentElement;
  root.dataset.theme = current.theme === "system" ? (dark.matches ? "dark" : "light") : current.theme;
  root.toggleAttribute("data-large", current.large);
  for (const update of listeners) update();
}

// Apply the saved choice before the first report arrives, even on the pairing screen.
show();
dark.addEventListener("change", show);
window.addEventListener("storage", (event) => {
  if (event.key && event.key !== key) return;
  current = read();
  show();
});

export function setAppearance(next: Appearance) {
  current = next;
  show();
  try {
    localStorage.setItem(key, JSON.stringify(next));
    return true;
  } catch {
    return false;
  }
}

function subscribe(update: () => void) {
  listeners.add(update);
  return () => { listeners.delete(update); };
}

export const useAppearance = () => useSyncExternalStore(subscribe, () => current);
