import { useSyncExternalStore } from "react";
import { currentTheme, onThemeChange } from "./theme";

export const useTheme = () => useSyncExternalStore(onThemeChange, currentTheme);
