import { useSyncExternalStore, type ReactNode } from "react";
import { currentTheme, onThemeChange, switchTheme } from "./theme";

export const useTheme = () => useSyncExternalStore(onThemeChange, currentTheme);

/** The top of every page. */
export function Bar({ name = "SeatGate", home = "/", children }: { name?: string; home?: string; children?: ReactNode }) {
  const theme = useTheme();
  return (
    <header className="bar">
      <a className="wordmark" href={home}>{name}</a>
      {children}
      {home === "/" && <a className="link" href="/orders">Your orders</a>}
      <button type="button" className="link" onClick={switchTheme}>
        {theme === "dark" ? "Light mode" : "Dark mode"}
      </button>
    </header>
  );
}
