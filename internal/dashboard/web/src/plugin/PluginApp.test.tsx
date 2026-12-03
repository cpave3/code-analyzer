import "@testing-library/jest-dom/vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { PluginApp } from "./PluginApp";
import type { LegatoApi, PluginRun } from "./legato";
import type { AgentContext, Report, StoredRun } from "./model";

const sha = (c: string) => c.repeat(40);

const context: AgentContext = {
  version: 1,
  branch: "legato/leg-1",
  head: sha("c"),
  base: sha("a"),
  changes: {
    commits: [
      { sha: sha("c"), subject: "third", time: "2026-12-03T03:00:00Z" },
      { sha: sha("b"), subject: "second", time: "2026-12-03T02:00:00Z" },
    ],
  },
};

function report(gatePassed: boolean, symbol = "parseArgs"): Report {
  return {
    schema: "codeeval.analysis/v1",
    checks: "all",
    base: { ref: sha("a"), commit: sha("a") },
    target: { ref: sha("c"), commit: sha("c") },
    files: [{ file: "x.go", debt: 4, factors: 1, gateDefects: 0, advisoryDefects: 0, nearOrFragmentClones: 0, kinds: ["complexity"] }],
    debt: {
      ledger: { debt: { complexity: 4, parameters: 0, length: 0, duplication: 0, architecture: 0, total: 4 } },
      changedCallables: { modified: 1, modifiedCognitiveBeforeAfter: [10, 19], added: 0, addedCognitive: 0, deleted: 0, deletedCognitive: 0, netCognitive: 9 },
      gates: [{ name: "no_hotspot_excess_growth", passed: gatePassed, detail: "+4 cognitive excess" }],
      factors: [],
      actions: [{ kind: "simplify", text: `Simplify \`${symbol}\` (x.go:3): cognitive complexity 19, above 15.`, location: { file: "x.go", startLine: 3, symbol }, debt: 4 }],
      judgement: { items: [] },
      scopeDebtBefore: 10,
      scopeDebtAfter: 14,
    },
    defects: { findings: [], suppressed: [], totals: { gate: 0, advisory: 0 } },
  };
}

// fakeLegato is Legato's page API; now is the agent's context Legato
// answers at each call, which a test may move on.
function fakeLegato(stored: StoredRun | null, run?: PluginRun, now = { context }) {
  const values = new Map<string, unknown>(stored ? [["latest", stored]] : []);
  const api: LegatoApi = {
    version: 1,
    context: vi.fn(async () => now.context),
    run: vi.fn(async () => run ?? { action: "analyze", exit_code: 0, stdout: JSON.stringify(report(false)), stderr: "", timed_out: false, truncated: false, duration_ms: 4200 }),
    values: {
      get: vi.fn(async (key: string) => (values.has(key) ? { value: values.get(key), updated_at: "2026-12-03T03:10:00Z" } : null)),
      set: vi.fn(async (key: string, value: unknown) => {
        values.set(key, value);
        return { updated_at: "2026-12-03T03:20:00Z" };
      }),
      list: vi.fn(async () => []),
      remove: vi.fn(async () => null),
    },
    openLink: vi.fn(async () => undefined),
    close: vi.fn(async () => undefined),
  };
  return api;
}

const storedRun = (r: Report): StoredRun => ({
  version: 1,
  request: { from: sha("a"), to: sha("c"), tree: false, checks: "all" },
  ranAt: "2026-12-03T03:00:00Z",
  durationMs: 5100,
  report: r,
});

describe("the CodeEval plugin page", () => {
  it("shows the latest report when it opens, and runs nothing", async () => {
    const legato = fakeLegato(storedRun(report(true, "storedFn")));
    render(<PluginApp legato={legato} />);
    expect(await screen.findByText("No gate failed")).toBeInTheDocument();
    expect(screen.getByText(/storedFn/)).toBeInTheDocument();
    expect(screen.getByText(/aaaaaaa/)).toBeInTheDocument(); // the range it was run on
    expect(legato.run).not.toHaveBeenCalled();
  });

  it("runs on the latest commit when asked, and keeps that report as the latest", async () => {
    const legato = fakeLegato(null);
    render(<PluginApp legato={legato} />);
    expect(await screen.findByText("No CodeEval report yet")).toBeInTheDocument();
    expect(legato.run).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "Run on latest commit" }));
    expect(await screen.findByText("1 gate failed")).toBeInTheDocument();
    expect(legato.run).toHaveBeenCalledWith("analyze", { from: sha("a"), to: sha("c"), tree: false, checks: "all" });
    const [key, kept] = (legato.values.set as ReturnType<typeof vi.fn>).mock.calls[0];
    expect(key).toBe("latest");
    expect(kept).toMatchObject({ version: 1, request: { from: sha("a"), to: sha("c") }, durationMs: 4200 });
  });

  it("takes the uncommitted changes and the quick checks when chosen", async () => {
    const legato = fakeLegato(null);
    render(<PluginApp legato={legato} />);
    await screen.findByText("No CodeEval report yet");
    fireEvent.click(screen.getByLabelText("Include uncommitted changes"));
    fireEvent.click(screen.getByRole("radio", { name: "Quick" }));
    fireEvent.click(screen.getByRole("button", { name: "Run on latest commit" }));
    await waitFor(() => expect(legato.run).toHaveBeenCalledWith("analyze", { from: sha("a"), tree: true, checks: "quick" }));
  });

  it("runs on a range of the agent's commits", async () => {
    const legato = fakeLegato(null);
    render(<PluginApp legato={legato} />);
    await screen.findByText("No CodeEval report yet");
    fireEvent.click(screen.getByRole("button", { name: /Choose range/ }));
    fireEvent.change(await screen.findByLabelText(/^From/), { target: { value: sha("a") } });
    fireEvent.change(screen.getByLabelText(/^To/), { target: { value: sha("b") } });
    fireEvent.click(screen.getByRole("button", { name: "Run on this range" }));
    await waitFor(() => expect(legato.run).toHaveBeenCalledWith("analyze", { from: sha("a"), to: sha("b"), tree: false, checks: "all" }));
  });

  it("says how to install codeeval when the action finds no binary, and keeps the latest report", async () => {
    const legato = fakeLegato(storedRun(report(true)), { action: "analyze", exit_code: 127, stdout: "", stderr: "codeeval: no binary", timed_out: false, truncated: false, duration_ms: 3 });
    render(<PluginApp legato={legato} />);
    await screen.findByText("No gate failed");
    fireEvent.click(screen.getByRole("button", { name: "Run on latest commit" }));
    expect(await screen.findByText(/codeeval plugin install --tool legato/)).toBeInTheDocument();
    expect(screen.getByText("No gate failed")).toBeInTheDocument();
    expect(legato.values.set).not.toHaveBeenCalled();
  });

  it("shows codeeval's error when a run fails", async () => {
    const legato = fakeLegato(null, { action: "analyze", exit_code: 1, stdout: "", stderr: 'error: cannot resolve revision "x"', timed_out: false, truncated: false, duration_ms: 3 });
    render(<PluginApp legato={legato} />);
    await screen.findByText("No CodeEval report yet");
    fireEvent.click(screen.getByRole("button", { name: "Run on latest commit" }));
    expect(await screen.findByText(/cannot resolve revision/)).toBeInTheDocument();
  });

  it("runs on the branch's tip when Run is pressed, not the one it had when it opened", async () => {
    const now = { context };
    const legato = fakeLegato(null, undefined, now);
    render(<PluginApp legato={legato} />);
    await screen.findByText("No CodeEval report yet");
    now.context = { ...context, head: sha("d"), changes: { commits: [{ sha: sha("d"), subject: "fourth", time: "" }, ...context.changes!.commits!] } };
    fireEvent.click(screen.getByRole("button", { name: "Run on latest commit" }));
    await waitFor(() => expect(legato.run).toHaveBeenCalledWith("analyze", { from: sha("a"), to: sha("d"), tree: false, checks: "all" }));
  });

  it("offers the commits the agent made since the page opened", async () => {
    const now = { context };
    const legato = fakeLegato(null, undefined, now);
    render(<PluginApp legato={legato} />);
    await screen.findByText("No CodeEval report yet");
    now.context = { ...context, head: sha("d"), changes: { commits: [{ sha: sha("d"), subject: "fourth", time: "" }, ...context.changes!.commits!] } };
    fireEvent.click(screen.getByRole("button", { name: /Choose range/ }));
    expect(await screen.findByRole("option", { name: /fourth/ })).toBeInTheDocument();
  });

  it("asks for a second press when refreshing the branch took longer than Legato allows a press to last", async () => {
    const legato = fakeLegato(null);
    legato.run = vi.fn(async () => Promise.reject(new Error("an action runs only when the person presses something")));
    render(<PluginApp legato={legato} />);
    await screen.findByText("No CodeEval report yet");
    fireEvent.click(screen.getByRole("button", { name: "Run on latest commit" }));
    expect(await screen.findByText(/press Run again/)).toBeInTheDocument();
  });

  it("lists every action of the report first, a defect's too, and never says there is no gate defect when there is", async () => {
    const r = report(true);
    r.debt.actions = [];
    r.actions = [{ kind: "delete", text: "Delete the unreachable code after `return` (x.go:4).", location: { file: "x.go", startLine: 4 } }];
    r.defects = { findings: [{ rule: "dead-code/unreachable", severity: "gate", file: "x.go", line: 4, message: "unreachable" }], suppressed: [], totals: { gate: 1, advisory: 0 } };
    const { unmount } = render(<PluginApp legato={fakeLegato(storedRun(r))} />);
    expect(await screen.findByText(/unreachable code after/)).toBeInTheDocument();
    unmount();

    r.actions = [];
    render(<PluginApp legato={fakeLegato(storedRun(r))} />);
    await screen.findByText(/1 gate defect introduced/);
    expect(screen.queryByText(/no debt factor, gate defect/)).not.toBeInTheDocument();
  });
});
