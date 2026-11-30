export interface Def {
  name: string;
  off: string;
  steps: string[];
}

export function problems(d: Def): string[] {
  const out: string[] = [];
  for (const check of [
    { path: "name", bad: nameProblem(d) },
    { path: "managed_hooks.off", bad: offProblem(d) },
  ]) {
    if (check.bad) {
      out.push(check.path);
    }
  }
  if (d.steps.length === 0) {
    out.push("steps");
  }
  return out;
}

export function firstProblem(d: Def): string {
  const checks = [
    { text: "bad name", test: () => nameProblem(d) },
    { text: "bad off", test: () => offProblem(d) },
  ];
  return checks.find((check) => check.test())?.text ?? "";
}

function nameProblem(d: Def): boolean {
  return d.name === "all";
}

function offProblem(d: Def): boolean {
  return d.off === "?";
}
