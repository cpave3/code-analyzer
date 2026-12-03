// window.legato, the page API Legato gives a plugin's page (version 1): see
// Legato's plugin docs (agent-tools/plugins).
import type { AgentContext } from "./model";

// What an action answers. A failing exit is an answer, not an error.
export interface PluginRun {
  action: string;
  exit_code: number;
  stdout: string;
  stderr: string;
  timed_out: boolean;
  truncated: boolean;
  duration_ms: number;
}

export interface LegatoApi {
  version: number;
  context(o?: { from?: "base" | "start" }): Promise<AgentContext>;
  // Rejected unless the person has just pressed something in the page.
  run(action: string, args: Record<string, unknown>): Promise<PluginRun>;
  values: {
    get(key: string): Promise<{ value: unknown; updated_at: string } | null>;
    set(key: string, value: unknown): Promise<{ updated_at: string }>;
    list(): Promise<{ key: string; updated_at: string }[]>;
    remove(key: string): Promise<null>;
  };
  openLink(url: string): Promise<unknown>;
  close(): Promise<unknown>;
}

declare global {
  interface Window {
    legato?: LegatoApi;
  }
}
