import { useSyncExternalStore, type ReactNode } from "react";
import { paths } from "../lib/paths";
import { onThemeChange, switchTheme, themeSwitchName } from "../theme/theme";

/** The top of every page. Its styles are in base.css, because wait.html has one too. */
export function Header({ name = "SeatGate", home = paths.home, children }: { name?: string; home?: string; children?: ReactNode }) {
  const switchName = useSyncExternalStore(onThemeChange, themeSwitchName);
  return (
    <header className="header">
      <a className="logo" href={home}>{name}</a>
      {children}
      {home === paths.home && <a className="link" href={paths.orders}>Your tickets</a>}
      <button type="button" className="theme-switch" aria-label={switchName} title={switchName} onClick={switchTheme} />
    </header>
  );
}
