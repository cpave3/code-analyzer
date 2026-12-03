// The Legato plugin's page: the latest CodeEval report on the agent's work,
// and a run on the latest commit or a range of the agent's commits. It runs
// only when asked; opening it reads what was kept.
import { useEffect, useState } from "react";
import { ErrorBanner } from "../components/states";
import type { LegatoApi } from "./legato";
import { latestRequest, rangeChoices, rangeError, readRun, STORE_KEY, trimForStorage, type AgentContext, type Checks, type RunRequest, type StoredRun } from "./model";
import { ReportView } from "./ReportView";
import { short } from "../lib/format";

type Failure = { error: string; detail: string; install?: boolean };

export function PluginApp({ legato }: { legato: LegatoApi }) {
  const loaded = useLoaded(legato);
  const runner = useRunner(legato);
  const latest = runner.latest ?? loaded.latest;
  // The branch moves while the window is open: the latest commit is the one
  // Legato reports when Run is pressed.
  const runLatest = async (o: { tree: boolean; checks: Checks }) => {
    const ctx = await loaded.refresh().catch((e) => runner.fail({ error: "Legato did not give this page the agent's context", detail: message(e) }));
    if (!ctx) return;
    const request = latestRequest(ctx, o);
    if ("error" in request) return runner.fail({ error: "CodeEval cannot run on the latest commit", detail: request.error });
    await runner.start(request);
  };
  if (loaded.error) return <main className="content"><ErrorBanner title="Legato did not give this page the agent's context" error={loaded.error} /></main>;
  if (!loaded.ctx) return <main className="content" aria-busy="true" />;
  return (
    <div className="shell">
      <RunBar ctx={loaded.ctx} latest={latest} running={runner.running} onRunLatest={runLatest} onRun={runner.start} refresh={loaded.refresh} />
      <main className="content">
        {runner.running && <p className="dim" role="status" style={{ margin: 0 }}>Running CodeEval… (a cold run: about 5 s on a small repository, longer on a large one)</p>}
        {runner.failure && <RunFailure f={runner.failure} />}
        {latest ? <ReportView run={latest} /> : !runner.running && <NoReport ctx={loaded.ctx} />}
      </main>
    </div>
  );
}

// useLoaded reads the agent's context and the run kept for the task when
// the page opens; refresh reads the context again.
function useLoaded(legato: LegatoApi) {
  const [state, setState] = useState<{ ctx?: AgentContext; latest: StoredRun | null; error?: unknown }>({ latest: null });
  const refresh = async () => {
    const ctx = await legato.context();
    setState((s) => ({ ...s, ctx }));
    return ctx;
  };
  useEffect(() => {
    Promise.all([legato.context(), legato.values.get(STORE_KEY)]).then(
      ([ctx, kept]) => {
        const run = kept?.value as StoredRun | undefined;
        setState({ ctx, latest: run?.version === 1 ? run : null });
      },
      (error) => setState({ latest: null, error }),
    );
  }, [legato]);
  return { ...state, refresh };
}

const message = (e: unknown) => (e instanceof Error ? e.message : String(e));

// refused says why Legato did not run CodeEval. It runs an action only just
// after a press (a few seconds), which reading the branch first can outlast.
function refused(e: unknown): Failure {
  if (/presses something/.test(message(e))) return { error: "Reading the branch took longer than a press lasts: press Run again", detail: "" };
  return { error: "Legato did not run CodeEval", detail: message(e) };
}

// useRunner runs the analyze action and keeps its report as the task's
// latest.
function useRunner(legato: LegatoApi) {
  const [latest, setLatest] = useState<StoredRun | null>(null);
  const [running, setRunning] = useState(false);
  const [failure, setFailure] = useState<Failure | null>(null);
  const start = async (request: RunRequest) => {
    setRunning(true);
    setFailure(null);
    try {
      const run = await legato.run("analyze", { ...request });
      const outcome = readRun(run);
      if ("error" in outcome) return setFailure(outcome);
      const kept: StoredRun = { version: 1, request, ranAt: new Date().toISOString(), durationMs: run.duration_ms, report: trimForStorage(outcome.report) };
      setLatest(kept);
      await legato.values.set(STORE_KEY, kept).catch((e) => setFailure({ error: "The report could not be kept for this task", detail: message(e) }));
    } catch (e) {
      setFailure(refused(e));
    } finally {
      setRunning(false);
    }
  };
  return { latest, running, failure, start, fail: (f: Failure) => setFailure(f) };
}

interface RunBarProps {
  ctx: AgentContext;
  latest: StoredRun | null;
  running: boolean;
  onRunLatest: (o: { tree: boolean; checks: Checks }) => void;
  onRun: (r: RunRequest) => void;
  refresh: () => Promise<AgentContext>;
}

function RunBar({ ctx, latest, running, onRunLatest, onRun, refresh }: RunBarProps) {
  const [tree, setTree] = useState(false);
  const [checks, setChecks] = useState<Checks>("all");
  const [ranging, setRanging] = useState(false);
  const latestRun = latestRequest(ctx, { tree, checks });
  return (
    <>
      <div className="runbar">
        <button className="btn primary" disabled={running || "error" in latestRun} title={"error" in latestRun ? latestRun.error : undefined} onClick={() => onRunLatest({ tree, checks })}>
          Run on latest commit
        </button>
        <label className="inline">
          <input type="checkbox" checked={tree} onChange={(e) => setTree(e.target.checked)} /> Include uncommitted changes
        </label>
        <div className="seg" role="radiogroup" aria-label="Checks">
          {(["all", "quick"] as const).map((c) => (
            <button key={c} role="radio" aria-checked={checks === c} className={checks === c ? "on" : ""} onClick={() => setChecks(c)} title={c === "all" ? "Debt, every defect rule and near-duplication" : "What the stop hook runs: debt and the single-file defect rules"}>
              {c === "all" ? "All checks" : "Quick"}
            </button>
          ))}
        </div>
        {/* The picker lists the commits Legato reports when it opens. */}
        <button className="btn" aria-expanded={ranging} onClick={() => (ranging ? setRanging(false) : refresh().finally(() => setRanging(true)))}>
          Choose range… {ranging ? "▴" : "▾"}
        </button>
        <span className="spacer" />
        <span className="range dim">{latest ? <LatestLine run={latest} /> : "No report yet for this task"}</span>
      </div>
      {"error" in latestRun && <div className="runbar note dim">{latestRun.error}</div>}
      {ranging && <RangePicker ctx={ctx} checks={checks} running={running} onRun={onRun} />}
    </>
  );
}

function RangePicker({ ctx, checks, running, onRun }: { ctx: AgentContext; checks: Checks; running: boolean; onRun: (r: RunRequest) => void }) {
  const { from: froms, to: tos } = rangeChoices(ctx);
  const [from, setFrom] = useState(froms[froms.length - 1]?.sha ?? "");
  const [to, setTo] = useState(tos[0]?.sha ?? "");
  if (!tos.length) return <div className="runbar note dim">The agent has no commits on {ctx.branch || "its branch"} yet: run on the latest commit with the uncommitted changes instead.</div>;
  const error = rangeError(ctx, from, to);
  const option = (c: { sha: string; subject: string }) => (
    <option key={c.sha} value={c.sha}>
      {short(c.sha)} · {c.subject.length > 70 ? c.subject.slice(0, 69) + "…" : c.subject}
    </option>
  );
  return (
    <div className="runbar note">
      <label className="inline">
        From (not included)
        <select value={from} onChange={(e) => setFrom(e.target.value)}>
          {froms.map(option)}
        </select>
      </label>
      <label className="inline">
        To
        <select value={to} onChange={(e) => setTo(e.target.value)}>
          {tos.map(option)}
        </select>
      </label>
      <button className="btn primary" disabled={running || error !== null} onClick={() => onRun({ from, to, tree: false, checks })}>
        Run on this range
      </button>
      <span className={error ? "bad" : "dim"} style={{ fontSize: 12 }}>
        {error ?? `From the agent's ${ctx.changes?.commits?.length ?? 0} commits on ${ctx.branch || "its branch"}`}
      </span>
    </div>
  );
}

export function LatestLine({ run }: { run: StoredRun }) {
  const r = run.request;
  return (
    <>
      Latest report: <span className="mono">{short(r.from)}</span> → {r.tree ? "working tree" : <span className="mono">{short(r.to ?? "")}</span>} · {r.checks === "all" ? "all checks" : "quick"} ·{" "}
      <time dateTime={run.ranAt} title={new Date(run.ranAt).toLocaleString()}>
        {ago(run.ranAt)}
      </time>{" "}
      · {(run.durationMs / 1000).toFixed(1)} s
    </>
  );
}

function ago(iso: string): string {
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return new Date(iso).toLocaleDateString();
}

function NoReport({ ctx }: { ctx: AgentContext }) {
  return (
    <div className="empty">
      <div>
        <h2>No CodeEval report yet</h2>
        <p className="dim" style={{ margin: 0 }}>
          Nothing runs until you ask. Run on the latest commit to measure everything this agent changed since {ctx.branch || "its branch"} left its base, or choose a range of its commits.
        </p>
        <p className="dim" style={{ margin: 0, fontSize: 12 }}>
          The agent's stop hook checks each turn on its own; those results stay with the agent and are not shown here.
        </p>
      </div>
    </div>
  );
}

function RunFailure({ f }: { f: Failure }) {
  return (
    <ErrorBanner title={f.error}>
      {f.install ? (
        <div style={{ fontSize: 13 }}>
          Install a CodeEval release in <span className="mono">~/.local/share/codeeval</span> and point its <span className="mono">current</span> link at it (<span className="mono">task release</span> in the code-analyzer repository), then run <span className="mono">codeeval plugin install --tool legato</span>.
        </div>
      ) : null}
      {f.detail && <pre className="mono" style={{ margin: 0, whiteSpace: "pre-wrap", fontSize: 12 }}>{f.detail}</pre>}
    </ErrorBanner>
  );
}
