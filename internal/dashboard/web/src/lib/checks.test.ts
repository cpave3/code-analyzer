import type { CheckRow, Tally } from "../core/api";
import { filterRows, shares, suggestionsByCheck, thresholdText } from "./checks";

const row = (check: string, raised: number, fixed: number, kept: number, suppressed: number, notRechecked = 0): CheckRow => ({ check, raised, fixed, kept, suppressed, notRechecked, up: 0, down: 0, votingSessions: 0, recentReasons: [] });

const tally: Tally = {
  schema: "codeeval.votes/v1",
  enabled: true,
  votesFile: "v",
  raisedFile: "r",
  skippedLines: { votes: 0, raised: 0 },
  thresholds: { offRaisedNeverFixed: 10, offDownVoteSessions: 3, promoteRaisedAlwaysFixed: 5 },
  checks: [row("debt/complexity", 5, 1, 2, 1, 1), row("judgement/thin-wrapper", 0, 0, 0, 0)],
  suggestions: [{ check: "judgement/thin-wrapper", rules: '"rules": {"judgement/thin-wrapper": "off"}', reason: "down votes from 3 sessions" }],
};

describe("checks tally", () => {
  it("splits what a check raised by outcome", () => {
    expect(shares(tally.checks[0])).toEqual({ fixed: 0.2, kept: 0.4, suppressed: 0.2, notRechecked: 0.2 });
    expect(shares(tally.checks[1])).toEqual({ fixed: 0, kept: 0, suppressed: 0, notRechecked: 0 });
  });
  it("finds a check's suggestion and filters by name", () => {
    expect(suggestionsByCheck(tally).get("judgement/thin-wrapper")?.rules).toContain('"off"');
    expect(suggestionsByCheck(tally).get("debt/complexity")).toBeUndefined();
    expect(filterRows(tally.checks, " THIN").map((r) => r.check)).toEqual(["judgement/thin-wrapper"]);
    expect(filterRows(tally.checks, "")).toHaveLength(2);
  });
  it("states the thresholds", () => {
    expect(thresholdText(tally)).toBe("off when raised at least 10 times and never fixed, or down-voted from at least 3 sessions with no up votes; gate when advisory by default and raised at least 5 times, fixed every time; items not rechecked do not count");
  });
});
