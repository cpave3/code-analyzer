// Derivations for the Checks view: the tally `codeeval votes` prints, as
// the serve API returns it (/api/checks).
import type { CheckRow, Suggestion, Tally } from "../core/api";

export const OUTCOMES = ["fixed", "kept", "suppressed", "notRechecked"] as const;
export type Outcome = (typeof OUTCOMES)[number];

export const OUTCOME_NAMES: Record<Outcome, string> = { fixed: "fixed", kept: "kept", suppressed: "suppressed", notRechecked: "not rechecked" };

// shares is each outcome's part of the items a check raised (0–1; all 0
// when it raised none).
export function shares(r: CheckRow): Record<Outcome, number> {
  const n = r.raised || 1;
  const part = (v: number) => (r.raised ? v / n : 0);
  return { fixed: part(r.fixed), kept: part(r.kept), suppressed: part(r.suppressed), notRechecked: part(r.notRechecked) };
}

// suggestionsByCheck indexes the suggestions by check name.
export function suggestionsByCheck(t: Tally): Map<string, Suggestion> {
  return new Map(t.suggestions.map((s) => [s.check, s]));
}

// filterRows keeps the checks whose name contains the query.
export function filterRows(rows: CheckRow[], query: string): CheckRow[] {
  const q = query.trim().toLowerCase();
  return q ? rows.filter((r) => r.check.toLowerCase().includes(q)) : rows;
}

// thresholdText states the suggestion thresholds, as the CLI does.
export function thresholdText(t: Tally): string {
  const x = t.thresholds;
  return `off when raised at least ${x.offRaisedNeverFixed} times and never fixed, or down-voted from at least ${x.offDownVoteSessions} sessions with no up votes; gate when advisory by default and raised at least ${x.promoteRaisedAlwaysFixed} times, fixed every time; items not rechecked do not count`;
}
