export interface Def {
  name: string;
  off: string;
  steps: string[];
}

export function problems(d: Def): string[] {
  const out: string[] = [];
  if (nameProblem(d)) {
    out.push("name");
  }
  if (offProblem(d)) {
    out.push("managed_hooks.off");
  }
  // new checks: no branch was replaced
  for (const limit of [
    { path: "owner", max: 12 },
    { path: "title", max: 40 },
  ]) {
    if (d.steps.length > limit.max) {
      out.push(limit.path);
    }
  }
  if (d.steps.length === 0) {
    out.push("steps");
  }
  return out;
}

export function firstProblem(d: Def): string {
  if (nameProblem(d)) {
    return "bad name";
  }
  if (offProblem(d)) {
    return "bad off";
  }
  return "";
}

function nameProblem(d: Def): boolean {
  return d.name === "all";
}

function offProblem(d: Def): boolean {
  return d.off === "?";
}
