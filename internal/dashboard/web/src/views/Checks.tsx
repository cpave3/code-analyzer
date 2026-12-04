// Checks: what each check raised in hook runs, what became of it, and how
// agents voted on it (the tally of `codeeval votes`). It changes nothing.
import { Fragment, useMemo, useState, type ReactNode } from "react";
import type { CheckRow, Suggestion, Tally } from "../core/api";
import { EmptyState, ErrorBanner, Skeleton } from "../components/states";
import { useChecks } from "../core/data";
import { useTheme } from "../core/theme";
import { filterRows, OUTCOME_NAMES, OUTCOMES, shares, suggestionsByCheck, thresholdText, type Outcome } from "../lib/checks";
import { fmt } from "../lib/format";

export default function Checks() {
  const q = useChecks();
  const page = (body: ReactNode) => (
    <main className="page">
      <div className="titlebar">
        <h1>Checks</h1>
        <span className="dim">What each check raised in the hooks' runs, what became of it, and how agents voted. Nothing here changes a check: a level changes only in .codeeval.json.</span>
      </div>
      {q.data && !q.data.enabled && (
        <div className="banner" role="status">
          <div style={{ flex: 1, fontSize: 13 }}>
            The tally is off for this repository: the hooks and <span className="mono">codeeval vote</span> record nothing. Turn it on with{" "}
            <span className="mono">"tally": {"{"}"enabled": true{"}"}</span> in .codeeval.json (the hooks read it from the default branch). What was recorded before is shown below.
          </div>
        </div>
      )}
      {body}
    </main>
  );
  if (q.isPending) return page(<Skeleton height={320} />);
  if (q.isError) return page(<ErrorBanner title="The tally could not be read" error={q.error} onRetry={() => q.refetch()} />);
  if (!q.data.checks.length) {
    return page(
      <EmptyState title="Nothing recorded yet">
        <div>
          The hooks record what each check raises (<span className="mono">analyze --tally</span>), and agents vote with <span className="mono">codeeval vote &lt;check&gt; up|down --reason "…"</span>.
        </div>
      </EmptyState>,
    );
  }
  return page(
    <>
      <TallyTable tally={q.data} />
      <Suggestions tally={q.data} />
    </>,
  );
}

function TallyTable({ tally }: { tally: Tally }) {
  const { tokens } = useTheme();
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const rows = useMemo(() => filterRows(tally.checks, query), [tally, query]);
  const suggested = useMemo(() => suggestionsByCheck(tally), [tally]);
  const c: Record<Outcome, string> = { fixed: tokens.good, kept: tokens.components.parameters, suppressed: tokens.dim, notRechecked: tokens.line };
  return (
    <section className="card" aria-labelledby="tally">
      <div className="head">
        <h2 id="tally">Tally per check</h2>
        <span className="note">
          by items raised · fixed: rechecked and gone; kept: still raised at the session's end, or committed; suppressed: ignored or accepted later; not rechecked: gone, but no later run evaluated it
        </span>
        <div className="spacer" />
        <input type="search" aria-label="Filter checks" placeholder="Filter by check" value={query} onChange={(e) => setQuery(e.target.value)} style={{ width: 200 }} />
      </div>
      <div className="scroll-x">
        <table className="data">
          <thead>
            <tr>
              <th scope="col">Check</th>
              <th scope="col" className="r">
                Raised
              </th>
              <th scope="col" style={{ width: "22%" }}>
                <span className="sr-only">Outcomes</span>
                {OUTCOMES.map((o) => (
                  <span key={o} style={{ marginRight: 10, fontWeight: 400 }}>
                    <span className="sw" style={{ background: c[o] }} />
                    {OUTCOME_NAMES[o]}
                  </span>
                ))}
              </th>
              {["Fixed", "Kept", "Suppressed", "Not rechecked", "Up", "Down", "Sessions"].map((h) => (
                <th key={h} scope="col" className="r">
                  {h}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((r) => (
              <Fragment key={r.check}>
                <tr className="click" aria-expanded={open === r.check} onClick={() => setOpen(open === r.check ? null : r.check)}>
                  <td className="mono" style={{ fontSize: 12.5 }}>
                    <button className="mono" aria-label={`Reasons for ${r.check}`} style={{ background: "none", border: 0, padding: 0, color: "inherit", cursor: "pointer", font: "inherit" }}>
                      {open === r.check ? "▾" : "▸"} {r.check}
                    </button>
                    {suggested.has(r.check) && <span className="pill" style={{ marginLeft: 8 }}>suggestion</span>}
                  </td>
                  <td className="r" style={{ fontWeight: 600 }}>
                    {fmt(r.raised)}
                  </td>
                  <td>
                    <OutcomeBar row={r} c={c} />
                  </td>
                  {[r.fixed, r.kept, r.suppressed, r.notRechecked, r.up, r.down, r.votingSessions].map((v, i) => (
                    <td key={i} className="r">
                      {fmt(v)}
                    </td>
                  ))}
                </tr>
                {open === r.check && <Detail row={r} suggestion={suggested.get(r.check)} />}
              </Fragment>
            ))}
          </tbody>
        </table>
      </div>
      <div className="body dim" style={{ fontSize: 12 }}>
        From <span className="mono">{tally.votesFile}</span> and <span className="mono">{tally.raisedFile}</span>
        {tally.skippedLines.votes + tally.skippedLines.raised > 0 && ` · skipped ${tally.skippedLines.votes + tally.skippedLines.raised} lines that are not valid records`}
      </div>
    </section>
  );
}

function OutcomeBar({ row, c }: { row: CheckRow; c: Record<Outcome, string> }) {
  const s = shares(row);
  if (!row.raised) return <span className="dim">not raised</span>;
  return (
    <div className="stack" role="img" aria-label={`${row.fixed} fixed, ${row.kept} kept, ${row.suppressed} suppressed, ${row.notRechecked} not rechecked`}>
      {OUTCOMES.filter((o) => s[o] > 0).map((o) => (
        <div key={o} style={{ width: `${100 * s[o]}%`, background: c[o] }} />
      ))}
    </div>
  );
}

function Detail({ row, suggestion }: { row: CheckRow; suggestion?: Suggestion }) {
  return (
    <tr>
      <td colSpan={10} style={{ background: "var(--track)" }}>
        <div style={{ display: "flex", flexDirection: "column", gap: 6, fontSize: 13 }}>
          {row.recentReasons.length ? (
            <div>
              <div className="dim">Most recent reasons</div>
              <ul style={{ margin: "4px 0 0", paddingLeft: 18 }}>
                {row.recentReasons.map((x, i) => (
                  <li key={i}>{x}</li>
                ))}
              </ul>
            </div>
          ) : (
            <div className="dim">No votes with a reason.</div>
          )}
          {suggestion && (
            <div>
              Consider <span className="mono">{suggestion.rules}</span> in .codeeval.json: {suggestion.reason}.
            </div>
          )}
        </div>
      </td>
    </tr>
  );
}

function Suggestions({ tally }: { tally: Tally }) {
  return (
    <section className="card pad" aria-labelledby="suggest">
      <h2 id="suggest">Suggestions (never applied)</h2>
      <div className="dim" style={{ fontSize: 13 }}>
        Thresholds: {thresholdText(tally)}.
      </div>
      {tally.suggestions.length ? (
        <ul style={{ margin: 0, paddingLeft: 18, fontSize: 13, display: "flex", flexDirection: "column", gap: 4 }}>
          {tally.suggestions.map((s) => (
            <li key={s.check}>
              <span className="mono">{s.check}</span>: consider <span className="mono">{s.rules}</span> in .codeeval.json: {s.reason}.
            </li>
          ))}
        </ul>
      ) : (
        <div style={{ fontSize: 13 }}>None.</div>
      )}
    </section>
  );
}
