import { useSyncExternalStore, type ReactNode } from "react";
import { currentTheme, onThemeChange, switchTheme, themeSwitchName } from "./theme";

export const useTheme = () => useSyncExternalStore(onThemeChange, currentTheme);

/** The top of every page. */
export function Bar({ name = "SeatGate", home = "/", children }: { name?: string; home?: string; children?: ReactNode }) {
  const switchName = useSyncExternalStore(onThemeChange, themeSwitchName);
  return (
    <header className="bar">
      <a className="wordmark" href={home}>{name}</a>
      {children}
      {home === "/" && <a className="link" href="/orders">Your orders</a>}
      <button type="button" className="theme-switch" aria-label={switchName} title={switchName} onClick={switchTheme} />
    </header>
  );
}
