import { defineConfig, type Plugin } from "vite";
import react from "@vitejs/plugin-react";

// The Legato plugin's page (`task web:plugin`): one HTML file with its script
// and styles inside, written to integrations/legato-plugin/index.html, which
// the binary embeds and releases ship. Legato's plugin frame loads nothing
// from the network, and a module script there cannot import another file.
const out = "../../../integrations/legato-plugin";

// inline puts the one script chunk and the one stylesheet into the page and
// names it index.html.
function inline(): Plugin {
  return {
    name: "codeeval-inline",
    enforce: "post",
    generateBundle(_, bundle) {
      const page = bundle["plugin.html"];
      if (!page || page.type !== "asset") throw new Error("no plugin.html in the bundle");
      let html = String(page.source);
      for (const [name, file] of Object.entries(bundle)) {
        if (name === "plugin.html") continue;
        const ref = new RegExp(`<(script|link)[^>]*(src|href)="\\./${name.replace(/[.]/g, "\\.")}"[^>]*>(</script>)?`);
        if (!ref.test(html)) throw new Error(`${name} is not referenced by the page, and cannot be inlined`);
        // A replacement function: the code may hold "$&" and the like.
        const body = file.type === "chunk" ? `<script type="module">${file.code.replace(/<\/script/gi, "<\\/script")}</script>` : `<style>${String(file.source)}</style>`;
        html = html.replace(ref, () => body);
        delete bundle[name];
      }
      delete bundle["plugin.html"];
      this.emitFile({ type: "asset", fileName: "index.html", source: html });
    },
  };
}

export default defineConfig({
  plugins: [react(), inline()],
  base: "./",
  build: {
    outDir: out,
    emptyOutDir: false, // PLUGIN.yaml and run.sh live there too
    assetsInlineLimit: Number.MAX_SAFE_INTEGER,
    modulePreload: false,
    chunkSizeWarningLimit: 2000,
    rollupOptions: { input: "plugin.html", output: { codeSplitting: false } },
  },
});
