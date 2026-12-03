// A debt factor and a list of defect findings, as the folder report shows
// them; the Legato plugin's report shows them the same way.
import { useMemo, useState } from "react";
import type { DefectReport, Factor } from "../core/api";
import { useTheme } from "../core/theme";
import { fmt, pct } from "../lib/format";
import { agentPrompt, componentOf, groupFindings, KIND_NAMES } from "../lib/report";

// aside is the dim figure after the debt: the factor's share of the scope's
// debt, unless the caller says otherwise (a change's "introduced").
export function FactorItem({ f, aside }: { f: Factor; aside?: string }) {
  const { tokens } = useTheme();
  const rem = f.remediation;
  const loc = f.location;
  const [copied, setCopied] = useState(false);
  const prompt = () =>
    navigator.clipboard?.writeText(agentPrompt(f)).then(
      () => setCopied(true),
      () => setCopied(false),
    );
  return (
    <details className="item">
      <summary>
        <span className="tag" style={{ background: tokens.components[componentOf(f.kind)] }}>
          {KIND_NAMES[f.kind] ?? f.kind}
        </span>
        <b className="mono" style={{ fontWeight: 600, fontSize: 12.5 }}>
          {loc.symbol || f.module}
        </b>
        <span className="spacer" />
        <span className="num" style={{ fontWeight: 600 }}>
          {fmt(f.debt, 1)}
        </span>
        <span className="num dim" style={{ fontSize: 12 }}>
          {aside ?? pct(f.shareOfScopeDebt)}
        </span>
      </summary>
      <div className="body">
        <div className="mono dim" style={{ fontSize: 12 }}>
          {loc.file}
          {loc.startLine ? `:${loc.startLine}${loc.endLine ? "–" + loc.endLine : ""}` : ""}
        </div>
        <div>
          <b>Why</b> · {f.explanation}
        </div>
        {rem.strategy && (
          <div>
            <b>Fix</b> · {rem.strategy}
            {rem.target ? <span className="dim"> — {rem.target}</span> : null}
          </div>
        )}
        {rem.steps.length > 0 && (
          <ul>
            {rem.steps.map((s) => (
              <li key={s}>{s}</li>
            ))}
          </ul>
        )}
        {rem.acceptance.length > 0 && (
          <div>
            <b>Done when</b> · {rem.acceptance.join("; ")}
          </div>
        )}
        {rem.caution && <div className="dim">Caution: {rem.caution}</div>}
        {f.related && f.related.length > 0 && (
          <div className="mono dim" style={{ fontSize: 12 }}>
            Related: {f.related.map((x) => `${x.file}:${x.startLine}${x.symbol ? " " + x.symbol : ""}`).join(" · ")}
          </div>
        )}
        <div>
          <button className="btn small" onClick={prompt}>
            {copied ? "Copied" : "Copy as agent prompt"}
          </button>
        </div>
      </div>
    </details>
  );
}

export function DefectFindings({ r }: { r: DefectReport }) {
  const groups = useMemo(() => groupFindings(r.findings ?? []), [r]);
  const suppressed = r.suppressed?.length ? ` · ${fmt(r.suppressed.length)} suppressed` : "";
  return (
    <>
      <p style={{ margin: 0, fontSize: 13 }}>
        <b className={r.totals.gate ? "bad" : ""}>{fmt(r.totals.gate)} gate</b> · {fmt(r.totals.advisory)} advisory
        {suppressed} <span className="dim">(gate = provable from syntax; advisory = needs a human decision)</span>
      </p>
      {!groups.length && <p className="dim">No findings in this folder.</p>}
      {groups.map((xs) => (
        <details key={xs[0].severity + xs[0].rule} className="item">
          <summary>
            <span className={"sev " + xs[0].severity}>{xs[0].severity}</span>
            <b>{xs[0].rule}</b>
            <span className="dim">· {xs.length}</span>
          </summary>
          <div className="body">
            <ul>
              {xs.slice(0, 40).map((f, i) => (
                <li key={i}>
                  <span className="mono">
                    {f.file}:{f.line}
                  </span>
                  {f.symbol ? ` (${f.symbol})` : ""} — {f.message}
                </li>
              ))}
            </ul>
            {xs.length > 40 && <p className="dim">{fmt(xs.length - 40)} more</p>}
          </div>
        </details>
      ))}
    </>
  );
}
