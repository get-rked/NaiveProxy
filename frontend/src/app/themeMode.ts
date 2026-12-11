export type ThemeMode = "light" | "dark" | "system";
export const THEME_STORAGE_KEY = "naiveproxy.atlas.theme";
export function parseThemeMode(value: unknown): ThemeMode {
 return value === "dark" || value === "system" ? value : "light";
}
export function resolveTheme(mode: ThemeMode, systemDark: boolean): "light" | "dark" {
 return mode === "dark" || (mode === "system" && systemDark) ? "dark" : "light";
}

// Follow the approved sun → combined system symbol → moon cycle.
export function nextThemeMode(mode: ThemeMode): ThemeMode {
 return mode === "light" ? "system" : mode === "system" ? "dark" : "light";
}
