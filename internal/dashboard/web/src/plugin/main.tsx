// The Legato plugin's page. Legato puts its theme's variables and
// window.legato in the page's head before this runs.
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import "../styles.css";
import "./plugin.css";
import { ThemeProvider } from "../core/theme";
import { isDark } from "./model";
import { PluginApp } from "./PluginApp";

// The dashboard's light or dark colours follow Legato's theme, read from its
// background (the dashboard's own styles set color-scheme over Legato's);
// its neutrals are Legato's (plugin.css).
const background = getComputedStyle(document.documentElement).getPropertyValue("--color-background-primary");
const dark = isDark(background) ?? matchMedia("(prefers-color-scheme: dark)").matches;
const root = createRoot(document.getElementById("root")!);

if (window.legato) {
  root.render(
    <StrictMode>
      <ThemeProvider fixed={dark ? "dark" : "light"}>
        <PluginApp legato={window.legato} />
      </ThemeProvider>
    </StrictMode>,
  );
} else {
  root.render(<p style={{ padding: 20 }}>This is CodeEval's Legato plugin: open it from the CodeEval button on an agent's view in Legato.</p>);
}
