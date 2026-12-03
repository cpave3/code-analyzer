// The Legato plugin's model: the agent's context Legato gives the page, the
// run the page asks for, and the CodeEval report it gets back
// (`codeeval analyze --format json`, codeeval.analysis/v1).
import type { Debt, DefectFinding, Factor, Location } from "../core/api";
import { fmt, signed } from "../lib/format";

// A commit of the agent's branch, as Legato's agent changes list it.
export interface BranchCommit {
  sha: string;
  subject: string; // untrusted text
  time: string;
}

// What `legato.context()` answers; only the fields the page reads.
export interface AgentContext {
  version: number;
  task?: { id: string; title: string };
  branch?: string;
  head?: string;
  base?: string;
  work_tree?: string;
  changes?: {
    commits?: BranchCommit[] | null; // since the base, newest first
    uncommitted?: { files?: number; changes?: unknown[] | null };
    unavailable?: { reason: string; message: string };
  } | null;
}

export type Checks = "all" | "quick";

// The analyze action's arguments (PLUGIN.yaml): from is left out of the
// report, to is its last commit, or the working tree with tree.
export interface RunRequest {
  from: string;
  to?: string;
  tree: boolean;
  checks: Checks;
}

export interface Gate {
  name: string;
  passed: boolean;
  detail: string;
}

export interface Action {
  kind: string;
  text: string;
  location?: Location;
  debt?: number;
}

export interface JudgementItem {
  id: string;
  file: string;
  symbol?: string;
  startLine: number;
  signals: { detector: string; detail: string; question: string }[];
}

export interface FileRow {
  file: string;
  debt: number;
  factors: number;
  gateDefects: number;
  advisoryDefects: number;
  nearOrFragmentClones: number;
  kinds?: string[] | null;
}

export interface ClonePair {
  kind: string;
  a: Location & { tokens?: number };
  b: Location & { tokens?: number };
  similarity?: number;
}

export interface Report {
  schema: string;
  checks: Checks | "broad";
  // What to do about the change, in order: debt's suggestions and the
  // defects' (debt.actions holds only debt's).
  actions?: Action[] | null;
  base: { ref: string; commit: string };
  target: { ref: string; commit: string };
  files: FileRow[] | null;
  debt: {
    ledger: { debt: Debt };
    changedCallables: {
      modified: number;
      modifiedCognitiveBeforeAfter: [number, number];
      added: number;
      addedCognitive: number;
      deleted: number;
      deletedCognitive: number;
      netCognitive: number;
    };
    gates: Gate[] | null;
    factors: (Factor & { change?: string; debtDelta?: number })[] | null;
    actions: Action[] | null;
    judgement: { items: JudgementItem[] | null; detectors?: unknown };
    scopeDebtBefore: number;
    scopeDebtAfter: number;
  };
  defects?: {
    findings: DefectFinding[] | null;
    suppressed?: DefectFinding[] | null;
    totals: { gate: number; advisory: number };
    rules?: unknown;
    coverage?: unknown;
  };
  clones?: { nearMisses?: ClonePair[] | null; fragments?: ClonePair[] | null };
}

// What the page keeps for the task: the latest run only.
export interface StoredRun {
  version: 1;
  request: RunRequest;
  ranAt: string;
  durationMs: number;
  report: Report;
}

export const STORE_KEY = "latest";

// latestRequest is "Run on latest commit": from where the branch left its
// base to its tip, or to the working tree.
export function latestRequest(ctx: AgentContext, o: { tree: boolean; checks: Checks }): RunRequest | { error: string } {
  if (!ctx.base) return { error: ctx.changes?.unavailable?.message ?? "Legato could not find where this branch left its base." };
  if (o.tree) return { from: ctx.base, tree: true, checks: o.checks };
  if (!ctx.head) return { error: "Legato could not read the branch's tip." };
  return { from: ctx.base, to: ctx.head, tree: false, checks: o.checks };
}

// rangeChoices lists the commits a range may start after (the base, and
// every commit but the newest) and end at, newest first.
export function rangeChoices(ctx: AgentContext): { from: BranchCommit[]; to: BranchCommit[] } {
  const commits = ctx.changes?.commits ?? [];
  const base: BranchCommit[] = ctx.base ? [{ sha: ctx.base, subject: `where ${ctx.branch || "the branch"} left its base`, time: "" }] : [];
  return { from: [...commits.slice(1), ...base], to: commits };
}

// rangeError says what is wrong with a range, or null.
export function rangeError(ctx: AgentContext, from: string, to: string): string | null {
  const order = [...(ctx.changes?.commits ?? []).map((c) => c.sha), ...(ctx.base ? [ctx.base] : [])];
  const f = order.indexOf(from);
  const t = order.indexOf(to);
  if (f < 0 || t < 0) return "Choose both commits from the agent's branch.";
  return f > t ? null : "The start must be older than the end.";
}

export interface Kpi {
  label: string;
  value: string;
  sub: string;
  tone?: "good" | "bad";
}

export interface Summary {
  verdict: { ok: boolean; title: string; detail: string };
  kpis: Kpi[];
}

const plural = (n: number, one: string, many = one + "s") => `${fmt(n)} ${n === 1 ? one : many}`;

// summarize is the report's verdict and headline numbers.
export function summarize(r: Report): Summary {
  return { verdict: verdictOf(r), kpis: kpisOf(r) };
}

// verdictOf: gates and introduced gate defects decide, as they decide the
// hooks'.
function verdictOf(r: Report): Summary["verdict"] {
  const failed = (r.debt.gates ?? []).filter((g) => !g.passed);
  const gateDefects = r.defects?.totals.gate ?? 0;
  const parts: string[] = [];
  if (failed.length) parts.push(`${plural(failed.length, "gate")} failed`);
  if (gateDefects) parts.push(`${plural(gateDefects, "gate defect")} introduced`);
  if (!parts.length) return { ok: true, title: "No gate failed", detail: "" };
  return { ok: false, title: parts.join(" · "), detail: failed.map((g) => g.detail).join(" · ") };
}

const toneOf = (v: number): Kpi["tone"] => (v > 0 ? "bad" : v < 0 ? "good" : undefined);

function kpisOf(r: Report): Kpi[] {
  const d = r.debt;
  const total = d.ledger.debt.total;
  const cc = d.changedCallables;
  const kpis: Kpi[] = [
    { label: "Debt added", value: signed(total, Number.isInteger(total) ? 0 : 1), sub: `${plural((d.factors ?? []).length, "item")} · ${fmt(d.scopeDebtBefore)} → ${fmt(d.scopeDebtAfter)} in scope`, tone: toneOf(total) },
    { label: "Functions", value: `${fmt(cc.added)} new`, sub: `${fmt(cc.modified)} changed · ${fmt(cc.deleted)} deleted` },
    { label: "Cognitive complexity", value: signed(cc.netCognitive), sub: `changed functions ${fmt(cc.modifiedCognitiveBeforeAfter[0])} → ${fmt(cc.modifiedCognitiveBeforeAfter[1])}` },
  ];
  if (r.defects) kpis.push(defectsKpi(r.defects));
  kpis.push({ label: "Asks for judgement", value: fmt((d.judgement.items ?? []).length), sub: "questions, not failures" });
  // A quick check does not look for near-duplicates.
  if (r.checks !== "quick" && r.clones) {
    kpis.push({ label: "Near-duplicates", value: fmt((r.clones.nearMisses ?? []).length + (r.clones.fragments ?? []).length), sub: "similar code to share, or keep apart" });
  }
  return kpis;
}

function defectsKpi(defects: NonNullable<Report["defects"]>): Kpi {
  const t = defects.totals;
  return { label: "Defects introduced", value: fmt(t.gate + t.advisory), sub: `${fmt(t.gate)} gate · ${fmt(t.advisory)} advisory · ${fmt(defects.suppressed?.length ?? 0)} suppressed`, tone: t.gate ? "bad" : undefined };
}

// actionsOf is the report's "Do this first": every action, a defect's too.
export function actionsOf(r: Report): Action[] {
  return r.actions ?? r.debt.actions ?? [];
}

// trimForStorage drops the parts of a report that describe CodeEval rather
// than the change (rule lists, coverage, detectors), so the latest run fits
// well within what Legato keeps for a plugin (2 MiB a value).
export function trimForStorage(r: Report): Report {
  const debt = { ...r.debt, judgement: { items: r.debt.judgement.items } };
  const defects = r.defects && { findings: r.defects.findings, suppressed: r.defects.suppressed, totals: r.defects.totals };
  return { ...r, debt, defects };
}

// An action's answer, read: the report, or what went wrong. install is set
// when the action found no codeeval binary (run.sh exits 127).
export type RunOutcome = { report: Report } | { error: string; detail: string; install?: boolean };

export function readRun(run: { exit_code: number; stdout: string; stderr: string; timed_out: boolean; truncated: boolean }): RunOutcome {
  const detail = run.stderr.trim().split("\n").slice(-6).join("\n");
  if (run.timed_out) return { error: "CodeEval took longer than Legato allows (10 minutes)", detail: "Try the quick checks, or a shorter range." };
  if (run.exit_code === 127) return { error: "codeeval is not installed where this plugin looks", detail, install: true };
  if (run.exit_code !== 0) return { error: `CodeEval failed (exit ${run.exit_code})`, detail };
  if (run.truncated) return { error: "The report is larger than Legato passes back (4 MiB)", detail: "Try a shorter range." };
  try {
    const report = JSON.parse(run.stdout) as Report;
    if (report.schema !== "codeeval.analysis/v1") return { error: "CodeEval answered with a report this page cannot read", detail: `schema ${report.schema}` };
    return { report };
  } catch (e) {
    return { error: "CodeEval's answer is not a report", detail: e instanceof Error ? e.message : String(e) };
  }
}

// isDark reads whether a CSS colour (Legato's background, "#1d1c23" or
// "rgb(29, 28, 35)") is dark; null when it cannot tell.
export function isDark(colour: string): boolean | null {
  const c = colour.trim();
  let rgb: number[] | null = null;
  const hex = /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.exec(c);
  if (hex) {
    const h = hex[1].length === 3 ? [...hex[1]].map((x) => x + x).join("") : hex[1];
    rgb = [0, 2, 4].map((i) => parseInt(h.slice(i, i + 2), 16));
  } else {
    const m = /^rgba?\(\s*(\d+)[\s,]+(\d+)[\s,]+(\d+)/i.exec(c);
    if (m) rgb = [m[1], m[2], m[3]].map(Number);
  }
  if (!rgb) return null;
  return 0.2126 * rgb[0] + 0.7152 * rgb[1] + 0.0722 * rgb[2] < 128;
}
