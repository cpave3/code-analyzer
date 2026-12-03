import { isDark, latestRequest, rangeChoices, rangeError, summarize, trimForStorage, type AgentContext, type Report } from "./model";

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

describe("latestRequest", () => {
  it("runs from where the branch left its base to its tip", () => {
    expect(latestRequest(context, { tree: false, checks: "all" })).toEqual({ from: sha("a"), to: sha("c"), tree: false, checks: "all" });
  });

  it("takes the working tree instead of the tip when asked", () => {
    expect(latestRequest(context, { tree: true, checks: "quick" })).toEqual({ from: sha("a"), tree: true, checks: "quick" });
  });

  it("says why it cannot run when Legato could not read the base", () => {
    const away: AgentContext = { ...context, base: undefined, changes: { unavailable: { reason: "away", message: "The task is on vm-1." } } };
    expect(latestRequest(away, { tree: false, checks: "all" })).toEqual({ error: "The task is on vm-1." });
  });
});

describe("rangeChoices", () => {
  it("offers the base and every commit but the newest as a start, and every commit as an end, newest first", () => {
    const { from, to } = rangeChoices(context);
    expect(from.map((c) => c.sha)).toEqual([sha("b"), sha("a")]);
    expect(from[1].subject).toMatch(/where legato\/leg-1 left its base/);
    expect(to.map((c) => c.sha)).toEqual([sha("c"), sha("b")]);
  });

  it("refuses a start that is not older than the end", () => {
    expect(rangeError(context, sha("b"), sha("c"))).toBeNull();
    expect(rangeError(context, sha("a"), sha("b"))).toBeNull();
    expect(rangeError(context, sha("c"), sha("b"))).toMatch(/older/);
    expect(rangeError(context, sha("b"), sha("b"))).toMatch(/older/);
  });
});

const report = (over: Partial<Report["debt"]> = {}, defects: Partial<Report["defects"]> = {}): Report =>
  ({
    schema: "codeeval.analysis/v1",
    checks: "all",
    base: { ref: sha("a"), commit: sha("a") },
    target: { ref: sha("c"), commit: sha("c") },
    files: [],
    debt: {
      ledger: { debt: { complexity: 4, parameters: 0, length: 0, duplication: 0, architecture: 0, total: 4 } },
      changedCallables: { modified: 2, modifiedCognitiveBeforeAfter: [10, 14], added: 3, addedCognitive: 20, deleted: 0, deletedCognitive: 0, netCognitive: 24 },
      gates: [
        { name: "no_new_cycles", passed: true, detail: "0 units in cycles" },
        { name: "no_hotspot_excess_growth", passed: true, detail: "+0 cognitive excess" },
      ],
      factors: [],
      actions: [],
      judgement: { items: [], detectors: [{ detector: "moved-code" }] },
      scopeDebtBefore: 100,
      scopeDebtAfter: 104,
      ...over,
    },
    defects: { findings: [], suppressed: [], totals: { gate: 0, advisory: 0 }, rules: [{ id: "x" }], coverage: [{ rule: "x" }], ...defects },
  }) as unknown as Report;

describe("summarize", () => {
  it("passes when no gate failed and no gate defect was introduced", () => {
    expect(summarize(report()).verdict).toEqual({ ok: true, title: "No gate failed", detail: "" });
  });

  it("names each failed gate and the gate defects introduced", () => {
    const failing = report(
      { gates: [{ name: "no_hotspot_excess_growth", passed: false, detail: "+7 cognitive excess" }] },
      { totals: { gate: 1, advisory: 2 } },
    );
    expect(summarize(failing).verdict).toEqual({ ok: false, title: "1 gate failed · 1 gate defect introduced", detail: "+7 cognitive excess" });
  });

  it("leaves out what a quick check does not measure", () => {
    const quick = { ...report(), checks: "quick" } as Report;
    expect(summarize(quick).kpis.map((k) => k.label)).not.toContain("Near-duplicates");
  });
});

describe("trimForStorage", () => {
  it("drops what never changes between runs, and keeps what the page shows", () => {
    const r = report();
    const t = trimForStorage(r);
    expect(t.defects?.rules).toBeUndefined();
    expect(t.defects?.coverage).toBeUndefined();
    expect(t.debt.judgement.detectors).toBeUndefined();
    expect(t.debt.gates).toEqual(r.debt.gates);
    expect(r.defects?.rules).toBeDefined(); // the report itself is left alone
  });
});

describe("isDark", () => {
  it("reads Legato's background in the forms a theme gives it", () => {
    expect(isDark("#1d1c23")).toBe(true);
    expect(isDark("#fff")).toBe(false);
    expect(isDark("rgb(246, 246, 248)")).toBe(false);
    expect(isDark(" rgba(23, 22, 28, 1)")).toBe(true);
    expect(isDark("")).toBeNull();
  });
});
