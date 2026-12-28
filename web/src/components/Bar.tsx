import { useSyncExternalStore, type ReactNode } from "react";
import { paths } from "../lib/paths";
import { onThemeChange, switchTheme, themeSwitchName } from "../theme/theme";

/** The top of every page. */
export function Bar({ name = "SeatGate", home = paths.home, children }: { name?: string; home?: string; children?: ReactNode }) {
  const switchName = useSyncExternalStore(onThemeChange, themeSwitchName);
  return (
    <header className="bar">
      <a className="wordmark" href={home}>{name}</a>
      {children}
      {home === paths.home && <a className="link" href={paths.orders}>Your orders</a>}
      <button type="button" className="theme-switch" aria-label={switchName} title={switchName} onClick={switchTheme} />
    </header>
  );
}
