import { Moon, Sun } from "@phosphor-icons/react";
import { useEffect, useLayoutEffect, useState } from "react";

const key = "richmod:theme";
export const DARK_THEME_META = "#000000";
export const LIGHT_THEME_META = "#ebf4ee";
export const PUBLIC_THEME_META = "#0e0d0b";

function storedLight() {
  try {
    return localStorage.getItem(key) === "light";
  } catch {
    return false;
  }
}

function applyTheme(light) {
  document.documentElement.dataset.theme = light ? "light" : "dark";
  if (!document.documentElement.hasAttribute("data-public-theme")) {
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", light ? LIGHT_THEME_META : DARK_THEME_META);
  }
}

export function restoreTheme() {
  applyTheme(storedLight());
}

export function PublicTheme({ children }) {
  useLayoutEffect(() => {
    const root = document.documentElement;
    const wasPublic = root.hasAttribute("data-public-theme");
    if (!wasPublic) root.dataset.publicTheme = "dark";
    root.dataset.theme = "dark";
    document.querySelector('meta[name="theme-color"]')?.setAttribute("content", PUBLIC_THEME_META);
    return () => {
      if (!wasPublic) {
        delete root.dataset.publicTheme;
        applyTheme(storedLight());
      }
    };
  }, []);
  return children;
}

export function ThemeToggle() {
  const [light, setLight] = useState(false);
  useEffect(() => { setLight(document.documentElement.dataset.theme === "light"); }, []);
  const label = light ? "Gunakan tema gelap" : "Gunakan tema terang";
  function toggle() {
    applyTheme(!light);
    setLight(!light);
    try {
      localStorage.setItem(key, document.documentElement.dataset.theme);
    } catch {
      return;
    }
  }
  return <button type="button" className="theme-toggle" aria-label={label} title={label} onClick={toggle}>
    {light ? <Moon aria-hidden="true"/> : <Sun aria-hidden="true"/>}
  </button>;
}
