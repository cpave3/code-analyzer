// One CodeEval change report (codeeval analyze --format json) in the
// dashboard's own parts: the verdict and headline numbers, then its sections.
import { useState, type ReactNode } from "react";
import { DefectFindings, FactorItem } from "../components/findings";
import { fmt } from "../lib/format";
import { actionsOf, summarize, type ClonePair, type Report, type StoredRun } from "./model";

interface Section {
  id: string;
  title: string;
  count: string;
  body: ReactNode;
}

export function ReportView({ run }: { run: StoredRun }) {
  const r = run.report;
  const { verdict, kpis } = summarize(r);
  const sections = reportSections(r);
  return (
    <>
      <div className={"verdict" + (verdict.ok ? " ok" : "")} role="status">
        <span className={"t " + (verdict.ok ? "good" : "bad")}>{verdict.title}</span>
        {verdict.detail && <span>{verdict.detail}</span>}
      </div>
      <div className="kpis compact">
        {kpis.map((k) => (
          <div key={k.label} className="kpi">
            <span className="label">{k.label}</span>
            <span className={"value " + (k.tone ?? "")}>{k.value}</span>
            <span className="sub">{k.sub}</span>
          </div>
        ))}
      </div>
      <Tabs sections={sections} />
      <p className="dim" style={{ margin: 0, fontSize: 12 }}>
        Debt is an uncalibrated structural proxy; defects are syntax-level findings. Neither measures correctness or test quality.
      </p>
    </>
  );
}

function Tabs({ sections }: { sections: Section[] }) {
  const [open, setOpen] = useState(sections[0].id);
  const shown = sections.find((s) => s.id === open) ?? sections[0];
  return (
    <div className="card">
      <div className="subtabs" role="tablist">
        {sections.map((s) => (
          <button key={s.id} role="tab" aria-selected={s.id === shown.id} className={s.id === shown.id ? "on" : ""} onClick={() => setOpen(s.id)}>
            {s.title}
            <span className="count">{s.count}</span>
          </button>
        ))}
      </div>
      <div role="tabpanel" className="body">
        {shown.body}
      </div>
    </div>
  );
}

function reportSections(r: Report): Section[] {
  const actions = actionsOf(r);
  const factors = r.debt.factors ?? [];
  const items = r.debt.judgement.items ?? [];
  const gates = r.debt.gates ?? [];
  const failed = gates.filter((g) => !g.passed).length;
  const files = r.files ?? [];
  const sections: Section[] = [
    { id: "first", title: "Do this first", count: fmt(actions.length), body: <DoThisFirst r={r} /> },
    { id: "debt", title: "Debt", count: fmt(factors.length), body: factors.length ? factors.map((f) => <FactorItem key={f.id} f={f} aside={f.change} />) : <None>No debt added.</None> },
  ];
  if (r.defects) {
    const d = r.defects;
    sections.push({ id: "defects", title: "Defects", count: fmt(d.totals.gate + d.totals.advisory), body: <DefectFindings r={{ findings: d.findings, suppressed: d.suppressed, totals: d.totals }} /> });
  }
  sections.push({ id: "judgement", title: "Judgement", count: fmt(items.length), body: <Judgement r={r} /> });
  if (r.clones && r.checks !== "quick") {
    const pairs = [...(r.clones.nearMisses ?? []), ...(r.clones.fragments ?? [])];
    sections.push({ id: "dups", title: "Duplication", count: fmt(pairs.length), body: <Duplication pairs={pairs} /> });
  }
  sections.push({ id: "files", title: "Files", count: fmt(files.length), body: <Files r={r} /> });
  sections.push({ id: "gates", title: "Gates", count: failed ? `${failed} ✗` : "✓", body: <Gates r={r} /> });
  return sections;
}

const None = ({ children }: { children: ReactNode }) => <p className="dim" style={{ margin: 0 }}>{children}</p>;

// withCode shows `code` in an action's text as code.
function withCode(text: string): ReactNode[] {
  return text.split("`").map((part, i) => (i % 2 ? <code key={i} className="mono">{part}</code> : part));
}

const at = (file: string, line?: number, end?: number) => `${file}${line ? `:${line}${end && end !== line ? "–" + end : ""}` : ""}`;

function DoThisFirst({ r }: { r: Report }) {
  const actions = actionsOf(r);
  const gateDefects = r.defects?.totals.gate ?? 0;
  if (!actions.length && gateDefects) return <None>No action is listed: see Defects for the {fmt(gateDefects)} gate defect{gateDefects === 1 ? "" : "s"} this change introduced.</None>;
  if (!actions.length) return <None>Nothing to fix first in this change.</None>;
  return (
    <ol className="actions">
      {actions.map((a, i) => (
        <li key={i}>
          <div>{withCode(a.text)}</div>
          {a.location && (
            <div className="loc mono">
              {at(a.location.file, a.location.startLine, a.location.endLine)}
              {a.debt ? ` · ${fmt(a.debt, Number.isInteger(a.debt) ? 0 : 1)} debt` : ""}
            </div>
          )}
        </li>
      ))}
    </ol>
  );
}

function Judgement({ r }: { r: Report }) {
  const items = r.debt.judgement.items ?? [];
  if (!items.length) return <None>Nothing in this change asks for a decision.</None>;
  return (
    <>
      <None>Questions, not failures: code that may only lower a score, an edit that left copies behind, new code nothing refers to.</None>
      {items.map((j) => (
        <details key={j.id} className="item" open={items.length <= 3}>
          <summary>
            <b className="mono" style={{ fontSize: 12.5 }}>{j.symbol || j.file}</b>
            <span className="dim mono" style={{ fontSize: 12 }}>{at(j.file, j.startLine)}</span>
          </summary>
          <div className="body">
            {j.signals.map((s, i) => (
              <div key={i}>
                <b>{s.question}</b> <span className="dim">· {s.detector}: {s.detail}</span>
              </div>
            ))}
          </div>
        </details>
      ))}
    </>
  );
}

function Duplication({ pairs }: { pairs: ClonePair[] }) {
  if (!pairs.length) return <None>No similar code in this change.</None>;
  return (
    <table className="data">
      <thead>
        <tr>
          <th>Changed code</th>
          <th>Similar to</th>
          <th className="r">Similarity</th>
        </tr>
      </thead>
      <tbody>
        {pairs.map((p, i) => (
          <tr key={i}>
            <td className="mono">{p.a.symbol ? `${p.a.symbol} ` : ""}<span className="dim">{at(p.a.file, p.a.startLine, p.a.endLine)}</span></td>
            <td className="mono">{p.b.symbol ? `${p.b.symbol} ` : ""}<span className="dim">{at(p.b.file, p.b.startLine, p.b.endLine)}</span></td>
            <td className="r">{p.similarity != null ? `${fmt(100 * p.similarity)}%` : p.kind}</td>
          </tr>
        ))}
      </tbody>
    </table>
  );
}

function Files({ r }: { r: Report }) {
  const files = r.files ?? [];
  if (!files.length) return <None>No source file changed.</None>;
  return (
    <div className="scroll-x">
      <table className="data">
        <thead>
          <tr>
            <th>File</th>
            <th className="r">Debt</th>
            <th className="r">Gate</th>
            <th className="r">Advisory</th>
            <th className="r">Similar</th>
            <th>Kinds</th>
          </tr>
        </thead>
        <tbody>
          {files.map((f) => (
            <tr key={f.file}>
              <td className="mono">{f.file}</td>
              <td className="r">{fmt(f.debt, Number.isInteger(f.debt) ? 0 : 1)}</td>
              <td className={"r" + (f.gateDefects ? " bad" : "")}>{fmt(f.gateDefects)}</td>
              <td className="r">{fmt(f.advisoryDefects)}</td>
              <td className="r">{fmt(f.nearOrFragmentClones)}</td>
              <td className="dim">{(f.kinds ?? []).join(", ")}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Gates({ r }: { r: Report }) {
  return (
    <div className="gates">
      {(r.debt.gates ?? []).map((g) => (
        <div key={g.name} className={g.passed ? "pass" : "fail"}>
          {g.passed ? "✓" : "✗"} {g.name.replaceAll("_", " ")} <span className="dim">{g.detail}</span>
        </div>
      ))}
    </div>
  );
}
